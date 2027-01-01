package inventory

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/lfposadac/galeno/internal/platform/httpx"
)

// Allocation es la parte de una salida que sale de un lote.
type Allocation struct {
	LotID      string
	LotNumber  string
	ExpiresOn  string
	ItemID     string
	Quantity   float64
	Controlled bool
}

// Available dice cuánto hay sin vencer de un medicamento en la bodega, y si
// alguno de sus productos es de control especial.
func Available(ctx context.Context, tx pgx.Tx, today, warehouseID, medicationCode string) (qty float64, controlled bool, err error) {
	err = tx.QueryRow(ctx, `SELECT coalesce(sum(b.quantity) FILTER (WHERE l.expires_on > $3::date), 0),
			coalesce(bool_or(i.controlled), false)
		FROM inventory.items i
		LEFT JOIN inventory.lots l ON l.item_id = i.id
		LEFT JOIN inventory.balances b ON b.lot_id = l.id AND b.warehouse_id = $1
		WHERE i.medication_code = $2 AND i.active`, warehouseID, medicationCode, today).Scan(&qty, &controlled)
	return qty, controlled, err
}

// Allocate reparte una salida de un medicamento entre los lotes de la bodega:
// primero el que vence antes (FEFO) y nunca uno vencido. Si lotID no está
// vacío (el número de lote leído del empaque), sale todo de ese lote. No mueve nada:
// Issue lo hace lote por lote.
func Allocate(ctx context.Context, tx pgx.Tx, today, warehouseID, medicationCode string, qty float64, lotNumber string) ([]Allocation, error) {
	if !validQty(qty) {
		return nil, bad("Cantidad inválida", "")
	}
	rows, err := tx.Query(ctx, `SELECT l.id, l.lot_number, to_char(l.expires_on, 'YYYY-MM-DD'), i.id, b.quantity, i.controlled
		FROM inventory.balances b
		JOIN inventory.lots l ON l.id = b.lot_id
		JOIN inventory.items i ON i.id = l.item_id
		WHERE b.warehouse_id = $1 AND i.medication_code = $2 AND i.active AND b.quantity > 0 AND l.expires_on > $3::date
			AND ($4 = '' OR l.lot_number = $4)
		ORDER BY l.expires_on, l.lot_number
		FOR UPDATE OF b`, warehouseID, medicationCode, today, lotNumber)
	if err != nil {
		return nil, err
	}
	lots, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Allocation, error) {
		var a Allocation
		err := r.Scan(&a.LotID, &a.LotNumber, &a.ExpiresOn, &a.ItemID, &a.Quantity, &a.Controlled)
		return a, err
	})
	if err != nil {
		return nil, err
	}
	if lotNumber != "" && len(lots) == 0 {
		return nil, conflict("Ese lote no sirve para esta línea",
			"No es de este medicamento, está vencido o no tiene existencias en esta bodega")
	}
	var out []Allocation
	left := qty
	for _, l := range lots {
		if left <= 1e-9 {
			break
		}
		take := min(l.Quantity, left)
		l.Quantity = take
		out = append(out, l)
		left -= take
	}
	if left > 1e-9 {
		return nil, conflict("No hay existencias suficientes sin vencer", fmt.Sprintf("Faltan %g", left))
	}
	return out, nil
}

// Return devuelve a la bodega, al costo con que salió, lo que un paciente no
// usó. Un lote vencido no vuelve al inventario.
func Return(ctx context.Context, tx pgx.Tx, now time.Time, today, warehouseID, lotID string, qty, unitCost float64,
	refType, refID string) error {
	if !validQty(qty) {
		return bad("Cantidad inválida", "")
	}
	var itemID string
	var expired bool
	err := tx.QueryRow(ctx, `SELECT item_id, expires_on <= $2::date FROM inventory.lots WHERE id = $1`, lotID, today).Scan(&itemID, &expired)
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.Errf(http.StatusNotFound, "Lote no encontrado", "")
	}
	if err != nil {
		return err
	}
	if expired {
		return conflict("El lote está vencido", "Lo vencido no vuelve al inventario: sepáralo para su destrucción")
	}
	_, err = move(ctx, tx, now, warehouseID, itemID, lotID, "return", qty, unitCost, refType, refID, nil)
	return err
}

// ControlledMovement es una línea del libro de control.
type ControlledMovement struct {
	ItemCode string `json:"item_code"`
	ItemName string `json:"item_name"`
	Movement
}

// Controlled es el libro de control de una bodega: todos los movimientos de
// medicamentos de control especial en un periodo, con el saldo después de
// cada uno (Resolución 1478 de 2006, artículo 48).
func (s *Service) Controlled(ctx context.Context, warehouseID, from, to string) ([]ControlledMovement, error) {
	if !httpx.ValidUUID(warehouseID) {
		return nil, errNotFound
	}
	f, err := time.Parse(time.DateOnly, from)
	if err != nil {
		return nil, bad("Fecha inicial inválida", "")
	}
	t, err := time.Parse(time.DateOnly, to)
	if err != nil || t.Before(f) || t.Sub(f) > 366*24*time.Hour {
		return nil, bad("Fecha final inválida", "El periodo va de la fecha inicial a la final, máximo un año")
	}
	rows, err := s.db.Query(ctx, `SELECT i.code, i.name, m.id, m.kind, l.lot_number, m.quantity, m.unit_cost, m.total_cost, m.balance_after,
			m.average_after, m.reference_type, m.reference_id, m.reason, u.full_name, m.created_at
		FROM inventory.movements m JOIN inventory.items i ON i.id = m.item_id JOIN inventory.lots l ON l.id = m.lot_id
		JOIN identity.users u ON u.id = m.created_by JOIN inventory.warehouses w ON w.id = m.warehouse_id
		WHERE m.warehouse_id = $1 AND w.site_id = $2 AND i.controlled
			AND m.created_at >= ($3::date::timestamp AT TIME ZONE 'America/Bogota')
			AND m.created_at < (($4::date + 1)::timestamp AT TIME ZONE 'America/Bogota')
		ORDER BY i.code, m.id LIMIT 2000`, warehouseID, principal(ctx).SiteID, from, to)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (ControlledMovement, error) {
		var c ControlledMovement
		m := &c.Movement
		err := r.Scan(&c.ItemCode, &c.ItemName, &m.ID, &m.Kind, &m.LotNumber, &m.Quantity, &m.UnitCost, &m.TotalCost, &m.BalanceAfter,
			&m.AverageAfter, &m.ReferenceType, &m.ReferenceID, &m.Reason, &m.CreatedBy, &m.CreatedAt)
		return c, err
	})
}

// DispensingWarehouse revisa que la bodega sea una farmacia activa de la sede.
func DispensingWarehouse(ctx context.Context, tx pgx.Tx, warehouseID, siteID string) error {
	if !httpx.ValidUUID(warehouseID) {
		return bad("Elige la farmacia", "")
	}
	var kind string
	var active bool
	err := tx.QueryRow(ctx, `SELECT kind, active FROM inventory.warehouses WHERE id = $1 AND site_id = $2`, warehouseID, siteID).Scan(&kind, &active)
	if errors.Is(err, pgx.ErrNoRows) {
		return bad("Bodega inválida", "No es una bodega de esta sede")
	}
	if err != nil {
		return err
	}
	if kind != "pharmacy" || !active {
		return bad("Bodega inválida", "Se dispensa desde una farmacia activa")
	}
	return nil
}

// Querier es lo que Labels necesita: un pool o una transacción.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// LotLabel es el número y el vencimiento de un lote.
type LotLabel struct {
	Number    string
	ExpiresOn string
}

// Labels da el número y vencimiento de unos lotes y el nombre de unas bodegas.
func Labels(ctx context.Context, q Querier, lotIDs, warehouseIDs []string) (map[string]LotLabel, map[string]string, error) {
	lots := map[string]LotLabel{}
	names := map[string]string{}
	rows, err := q.Query(ctx, `SELECT id, lot_number, to_char(expires_on, 'YYYY-MM-DD') FROM inventory.lots WHERE id = ANY($1::uuid[])`, lotIDs)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var id string
		var l LotLabel
		if err := rows.Scan(&id, &l.Number, &l.ExpiresOn); err != nil {
			rows.Close()
			return nil, nil, err
		}
		lots[id] = l
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	rows, err = q.Query(ctx, `SELECT id, code || ' · ' || name FROM inventory.warehouses WHERE id = ANY($1::uuid[])`, warehouseIDs)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, nil, err
		}
		names[id] = name
	}
	return lots, names, rows.Err()
}

// Pharmacies devuelve las farmacias activas de una sede.
func Pharmacies(ctx context.Context, q Querier, siteID string) ([]Warehouse, error) {
	rows, err := q.Query(ctx, `SELECT id, code, name, kind, active FROM inventory.warehouses
		WHERE site_id = $1 AND kind = 'pharmacy' AND active ORDER BY code`, siteID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Warehouse])
}
