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
// primero el que vence antes (FEFO) y nunca uno vencido. Si lotNumber no está
// vacío (el número de lote leído del empaque), sale todo de ese lote. No mueve
// nada: Issue lo hace lote por lote.
func Allocate(ctx context.Context, tx pgx.Tx, today, warehouseID, medicationCode string, qty float64, lotNumber string) ([]Allocation, error) {
	return allocate(ctx, tx, today, warehouseID, "i.medication_code = $2", medicationCode, qty, lotNumber)
}

// AllocateItem es Allocate para un producto (insumos, dispositivos o un
// medicamento de una marca).
func AllocateItem(ctx context.Context, tx pgx.Tx, today, warehouseID, itemID string, qty float64, lotNumber string) ([]Allocation, error) {
	if !httpx.ValidUUID(itemID) {
		return nil, bad("Producto inválido", "")
	}
	return allocate(ctx, tx, today, warehouseID, "i.id = $2::uuid", itemID, qty, lotNumber)
}

func allocate(ctx context.Context, tx pgx.Tx, today, warehouseID, filter, arg string, qty float64, lotNumber string) ([]Allocation, error) {
	if !validQty(qty) {
		return nil, bad("Cantidad inválida", "")
	}
	// filter es una de las dos condiciones fijas de arriba, nunca texto del cliente.
	rows, err := tx.Query(ctx, `SELECT l.id, l.lot_number, to_char(l.expires_on, 'YYYY-MM-DD'), i.id, b.quantity, i.controlled
		FROM inventory.balances b
		JOIN inventory.lots l ON l.id = b.lot_id
		JOIN inventory.items i ON i.id = l.item_id
		WHERE b.warehouse_id = $1 AND `+filter+` AND i.active AND b.quantity > 0 AND l.expires_on > $3::date
			AND ($4 = '' OR l.lot_number = $4)
		ORDER BY l.expires_on, l.lot_number
		FOR UPDATE OF b`, warehouseID, arg, today, lotNumber)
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
			"No es de este producto, está vencido o no tiene existencias en esta bodega")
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
	return WarehouseOfKind(ctx, tx, warehouseID, siteID, "pharmacy")
}

// WarehouseOfKind revisa que la bodega sea de la sede, esté activa y sea del
// tipo pedido (pharmacy, surgery…).
func WarehouseOfKind(ctx context.Context, tx pgx.Tx, warehouseID, siteID, want string) error {
	if !httpx.ValidUUID(warehouseID) {
		return bad("Elige la bodega", "")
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
	if kind != want || !active {
		label := map[string]string{"pharmacy": "una farmacia activa", "surgery": "una bodega de cirugía activa"}[want]
		return bad("Bodega inválida", "Se usa "+label)
	}
	return nil
}

// ItemLabel es el código, nombre y unidad de un producto.
type ItemLabel struct {
	Code   string `json:"code"`
	Name   string `json:"name"`
	Unit   string `json:"unit"`
	Active bool   `json:"-"`
}

// ItemLabels da código, nombre y unidad de unos productos.
func ItemLabels(ctx context.Context, q Querier, ids []string) (map[string]ItemLabel, error) {
	rows, err := q.Query(ctx, `SELECT id, code, name, unit, active FROM inventory.items WHERE id = ANY($1::uuid[])`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]ItemLabel{}
	for rows.Next() {
		var id string
		var l ItemLabel
		if err := rows.Scan(&id, &l.Code, &l.Name, &l.Unit, &l.Active); err != nil {
			return nil, err
		}
		out[id] = l
	}
	return out, rows.Err()
}

// WarehousesOfKind devuelve las bodegas activas de un tipo en una sede.
func WarehousesOfKind(ctx context.Context, q Querier, siteID, kind string) ([]Warehouse, error) {
	rows, err := q.Query(ctx, `SELECT id, code, name, kind, active FROM inventory.warehouses
		WHERE site_id = $1 AND kind = $2 AND active ORDER BY code`, siteID, kind)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Warehouse])
}

// OnHand da cuánto hay sin vencer de unos productos en una bodega.
func OnHand(ctx context.Context, q Querier, today, warehouseID string, itemIDs []string) (map[string]float64, error) {
	rows, err := q.Query(ctx, `SELECT l.item_id, sum(b.quantity) FROM inventory.balances b JOIN inventory.lots l ON l.id = b.lot_id
		WHERE b.warehouse_id = $1 AND l.item_id = ANY($2::uuid[]) AND l.expires_on > $3::date GROUP BY l.item_id`, warehouseID, itemIDs, today)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]float64{}
	for rows.Next() {
		var id string
		var q float64
		if err := rows.Scan(&id, &q); err != nil {
			return nil, err
		}
		out[id] = q
	}
	return out, rows.Err()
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
	return WarehousesOfKind(ctx, q, siteID, "pharmacy")
}

// TraceMovement es un movimiento de un lote en el rastreo.
type TraceMovement struct {
	Warehouse string    `json:"warehouse"`
	Kind      string    `json:"kind"`
	Quantity  float64   `json:"quantity"`
	UnitCost  float64   `json:"unit_cost"`
	Reference *string   `json:"reference_type"`
	At        time.Time `json:"at"`
}

// LotInfo es un lote con su producto, para el rastreo.
type LotInfo struct {
	LotID     string  `json:"lot_id"`
	LotNumber string  `json:"lot_number"`
	ExpiresOn string  `json:"expires_on"`
	ItemID    string  `json:"item_id"`
	Code      string  `json:"code"`
	Name      string  `json:"name"`
	CUM       *string `json:"cum"`
	INVIMA    *string `json:"invima"`
	// Lo que queda del lote en las bodegas de la sede.
	OnHand float64 `json:"on_hand"`
}

// FindLot busca un lote por producto y número, con sus movimientos en las
// bodegas de la sede.
func FindLot(ctx context.Context, q Querier, siteID, itemID, lotNumber string) (LotInfo, []TraceMovement, error) {
	var info LotInfo
	rows, err := q.Query(ctx, `SELECT l.id, l.lot_number, to_char(l.expires_on, 'YYYY-MM-DD'), i.id, i.code, i.name, i.cum, i.invima,
			coalesce((SELECT sum(b.quantity) FROM inventory.balances b JOIN inventory.warehouses w ON w.id = b.warehouse_id
				WHERE b.lot_id = l.id AND w.site_id = $3), 0)
		FROM inventory.lots l JOIN inventory.items i ON i.id = l.item_id WHERE l.item_id = $1 AND l.lot_number = $2`, itemID, lotNumber, siteID)
	if err != nil {
		return info, nil, err
	}
	found, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (LotInfo, error) {
		var x LotInfo
		err := r.Scan(&x.LotID, &x.LotNumber, &x.ExpiresOn, &x.ItemID, &x.Code, &x.Name, &x.CUM, &x.INVIMA, &x.OnHand)
		return x, err
	})
	if err != nil {
		return info, nil, err
	}
	if len(found) == 0 {
		return info, nil, errNoLot
	}
	info = found[0]
	rows, err = q.Query(ctx, `SELECT w.code || ' · ' || w.name, m.kind, m.quantity, m.unit_cost, m.reference_type, m.created_at
		FROM inventory.movements m JOIN inventory.warehouses w ON w.id = m.warehouse_id
		WHERE m.lot_id = $1 AND w.site_id = $2 ORDER BY m.id`, info.LotID, siteID)
	if err != nil {
		return info, nil, err
	}
	moves, err := pgx.CollectRows(rows, pgx.RowToStructByPos[TraceMovement])
	return info, moves, err
}

var errNoLot = httpx.Errf(http.StatusNotFound, "No hay un lote con ese número para ese producto", "")

// SismedRow es lo que entró y salió de un producto con CUM en un mes.
type SismedRow struct {
	Month  string  `json:"month"`
	ItemID string  `json:"item_id"`
	Code   string  `json:"code"`
	Name   string  `json:"name"`
	Unit   string  `json:"unit"`
	CUM    string  `json:"cum"`
	INVIMA *string `json:"invima"`
	// Compras: entradas por compra o recepción, al costo de adquisición.
	PurchasedUnits float64  `json:"purchased_units"`
	PurchaseValue  float64  `json:"purchase_value"`
	MinUnitCost    *float64 `json:"min_unit_cost"`
	MaxUnitCost    *float64 `json:"max_unit_cost"`
	// Salidas a pacientes (farmacia y cirugía), menos devoluciones, al costo.
	DispensedUnits float64 `json:"dispensed_units"`
	DispensedValue float64 `json:"dispensed_value"`
}

// Sismed consolida por mes y por CUM lo comprado y lo entregado a pacientes
// en las bodegas de la sede, entre from (incluido) y to (excluido).
func Sismed(ctx context.Context, q Querier, siteID string, from, to time.Time) ([]SismedRow, error) {
	rows, err := q.Query(ctx, `SELECT to_char(m.created_at AT TIME ZONE 'America/Bogota', 'YYYY-MM'), i.id, i.code, i.name, i.unit, i.cum, i.invima,
			coalesce(sum(m.quantity) FILTER (WHERE m.kind = 'receipt'), 0),
			coalesce(sum(m.total_cost) FILTER (WHERE m.kind = 'receipt'), 0),
			min(m.unit_cost) FILTER (WHERE m.kind = 'receipt'),
			max(m.unit_cost) FILTER (WHERE m.kind = 'receipt'),
			coalesce(-sum(m.quantity) FILTER (WHERE m.reference_type IN ('dispensation', 'surgery')), 0),
			coalesce(-sum(m.total_cost) FILTER (WHERE m.reference_type IN ('dispensation', 'surgery')), 0)
		FROM inventory.movements m
		JOIN inventory.items i ON i.id = m.item_id
		JOIN inventory.warehouses w ON w.id = m.warehouse_id
		WHERE w.site_id = $1 AND i.cum IS NOT NULL AND m.created_at >= $2 AND m.created_at < $3
		GROUP BY 1, i.id
		HAVING sum(m.quantity) FILTER (WHERE m.kind = 'receipt') IS NOT NULL
			OR sum(m.quantity) FILTER (WHERE m.reference_type IN ('dispensation', 'surgery')) IS NOT NULL
		ORDER BY 1, i.name`, siteID, from, to)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[SismedRow])
}
