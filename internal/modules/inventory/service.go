// Package inventory maneja las existencias: bodegas por sede, productos
// (medicamentos e insumos), lotes con vencimiento, entradas, traslados,
// ajustes y salidas, con el kárdex y el costo promedio ponderado por bodega.
// Las existencias solo cambian por movimientos, dentro de transacciones que
// bloquean el saldo del lote y el costo del producto.
package inventory

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"strings"
	"time"
	_ "time/tzdata" // la fecha de Colombia, aunque el sistema no tenga la base de zonas
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lfposadac/galeno/internal/platform/audit"
	"github.com/lfposadac/galeno/internal/platform/httpx"
)

// Bogota da la fecha de hoy para los vencimientos.
var Bogota = func() *time.Location {
	l, err := time.LoadLocation("America/Bogota")
	if err != nil {
		panic(err)
	}
	return l
}()

// ExpiryWarning: un lote que vence antes de este plazo se señala.
const ExpiryWarning = 90 * 24 * time.Hour

type Service struct {
	db  *pgxpool.Pool
	now func() time.Time
}

func NewService(db *pgxpool.Pool, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{db: db, now: now}
}

var (
	errNotFound = httpx.Errf(http.StatusNotFound, "No encontrado", "")
	codeRe      = regexp.MustCompile(`^[A-Z0-9-]{1,20}$`)
	itemCodeRe  = regexp.MustCompile(`^[A-Z0-9-]{2,30}$`)
	lotRe       = regexp.MustCompile(`^[A-Z0-9/.-]{1,30}$`)
	cumRe       = regexp.MustCompile(`^[0-9]{1,12}-[0-9]{1,3}$`)
	kinds       = map[string]bool{"central": true, "pharmacy": true, "surgery": true, "ward": true}
	itemKinds   = map[string]bool{"medication": true, "supply": true, "device": true}
)

const maxQty = 1_000_000

// decimals dice si v tiene a lo sumo n decimales.
func decimals(v float64, n int) bool {
	f := math.Pow10(n)
	return math.Abs(v*f-math.Round(v*f)) < 1e-6
}

// validQty: positiva, hasta un millón y con a lo sumo tres decimales.
func validQty(v float64) bool { return v > 0 && v <= maxQty && decimals(v, 3) }

func newID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func bad(title, detail string) error { return httpx.Errf(http.StatusBadRequest, title, detail) }

func conflict(title, detail string) error { return httpx.Errf(http.StatusConflict, title, detail) }

func principal(ctx context.Context) httpx.Principal {
	pr, _ := httpx.PrincipalFrom(ctx)
	return pr
}

func record(ctx context.Context, tx pgx.Tx, action, resourceType, resourceID string) error {
	pr := principal(ctx)
	return audit.Record(ctx, tx, audit.Event{ActorID: pr.UserID, Action: action, ResourceType: resourceType,
		ResourceID: resourceID, SiteID: pr.SiteID, RequestID: httpx.RequestID(ctx)})
}

func textBetween(s string, lo, hi int) bool {
	n := utf8.RuneCountInString(strings.TrimSpace(s))
	return n >= lo && n <= hi
}

// ---------- bodegas ----------

type Warehouse struct {
	ID     string `json:"id"`
	Code   string `json:"code"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Active bool   `json:"active"`
}

type WarehouseInput struct {
	Code string `json:"code"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

func (s *Service) Warehouses(ctx context.Context) ([]Warehouse, error) {
	rows, err := s.db.Query(ctx, `SELECT id, code, name, kind, active FROM inventory.warehouses WHERE site_id = $1 ORDER BY active DESC, code`,
		principal(ctx).SiteID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Warehouse])
}

func (s *Service) CreateWarehouse(ctx context.Context, in WarehouseInput) (Warehouse, error) {
	in.Code, in.Name = strings.ToUpper(strings.TrimSpace(in.Code)), strings.TrimSpace(in.Name)
	switch {
	case !codeRe.MatchString(in.Code):
		return Warehouse{}, bad("Código inválido", "Mayúsculas, números y guiones, hasta 20")
	case !textBetween(in.Name, 2, 120):
		return Warehouse{}, bad("Escribe el nombre de la bodega", "")
	case !kinds[in.Kind]:
		return Warehouse{}, bad("Tipo de bodega inválido", "central, pharmacy, surgery o ward")
	}
	w := Warehouse{Code: in.Code, Name: in.Name, Kind: in.Kind, Active: true}
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `INSERT INTO inventory.warehouses (site_id, code, name, kind, created_at) VALUES ($1, $2, $3, $4, $5) RETURNING id`,
			principal(ctx).SiteID, in.Code, in.Name, in.Kind, s.now()).Scan(&w.ID)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return conflict("Ya hay una bodega con ese código", "")
		}
		if err != nil {
			return err
		}
		return record(ctx, tx, "inventory.warehouse_create", "warehouse", w.ID)
	})
	return w, err
}

// warehouse verifica que la bodega sea de la sede y esté activa.
func warehouse(ctx context.Context, tx pgx.Tx, id string) error {
	if !httpx.ValidUUID(id) {
		return bad("Bodega inválida", "")
	}
	var active bool
	err := tx.QueryRow(ctx, `SELECT active FROM inventory.warehouses WHERE id = $1 AND site_id = $2`, id, principal(ctx).SiteID).Scan(&active)
	if errors.Is(err, pgx.ErrNoRows) {
		return bad("Bodega inválida", "")
	}
	if err != nil {
		return err
	}
	if !active {
		return conflict("La bodega está inactiva", "")
	}
	return nil
}

// ---------- productos ----------

type Item struct {
	ID             string  `json:"id"`
	Code           string  `json:"code"`
	Name           string  `json:"name"`
	Kind           string  `json:"kind"`
	Unit           string  `json:"unit"`
	MedicationCode *string `json:"medication_code"`
	CUM            *string `json:"cum"`
	INVIMA         *string `json:"invima"`
	Controlled     bool    `json:"controlled"`
	Active         bool    `json:"active"`
}

type ItemInput struct {
	Code           string  `json:"code"`
	Name           string  `json:"name"`
	Kind           string  `json:"kind"`
	Unit           string  `json:"unit"`
	MedicationCode *string `json:"medication_code"`
	CUM            *string `json:"cum"`
	INVIMA         *string `json:"invima"`
	Controlled     bool    `json:"controlled"`
}

const itemCols = `id, code, name, kind, unit, medication_code, cum, invima, controlled, active`

func (s *Service) Items(ctx context.Context, q string) ([]Item, error) {
	q = strings.TrimSpace(q)
	rows, err := s.db.Query(ctx, `SELECT `+itemCols+` FROM inventory.items
		WHERE $1 = '' OR code ILIKE '%' || $1 || '%' OR unaccent(name) ILIKE '%' || unaccent($1) || '%' ORDER BY name LIMIT 200`, q)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Item])
}

func (s *Service) CreateItem(ctx context.Context, in ItemInput) (Item, error) {
	in.Code, in.Name, in.Unit = strings.ToUpper(strings.TrimSpace(in.Code)), strings.TrimSpace(in.Name), strings.TrimSpace(in.Unit)
	for _, p := range []**string{&in.MedicationCode, &in.CUM, &in.INVIMA} {
		if *p != nil {
			v := strings.ToUpper(strings.TrimSpace(**p))
			if v == "" {
				*p = nil
			} else {
				*p = &v
			}
		}
	}
	switch {
	case !itemCodeRe.MatchString(in.Code):
		return Item{}, bad("Código inválido", "Mayúsculas, números y guiones, de 2 a 30")
	case !textBetween(in.Name, 2, 200):
		return Item{}, bad("Escribe el nombre del producto", "")
	case !itemKinds[in.Kind]:
		return Item{}, bad("Tipo de producto inválido", "medication, supply o device")
	case !textBetween(in.Unit, 1, 30):
		return Item{}, bad("Escribe la unidad de dispensación", "Tableta, ampolla, unidad…")
	case (in.Kind == "medication") != (in.MedicationCode != nil):
		return Item{}, bad("Un medicamento se asocia a la tabla de medicamentos", "medication_code, solo en medicamentos")
	case in.CUM != nil && !cumRe.MatchString(*in.CUM):
		return Item{}, bad("CUM inválido", "Expediente y consecutivo, como 19951234-01")
	case in.INVIMA != nil && !textBetween(*in.INVIMA, 4, 40):
		return Item{}, bad("Registro INVIMA inválido", "")
	case in.Controlled && in.Kind != "medication":
		return Item{}, bad("Solo un medicamento es de control especial", "")
	}
	it := Item{Code: in.Code, Name: in.Name, Kind: in.Kind, Unit: in.Unit, MedicationCode: in.MedicationCode, CUM: in.CUM,
		INVIMA: in.INVIMA, Controlled: in.Controlled, Active: true}
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `INSERT INTO inventory.items (code, name, kind, unit, medication_code, cum, invima, controlled, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING id`, in.Code, in.Name, in.Kind, in.Unit, in.MedicationCode, in.CUM,
			in.INVIMA, in.Controlled, s.now()).Scan(&it.ID)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) {
			switch pgErr.Code {
			case "23505":
				return conflict("Ya hay un producto con ese código", "")
			case "23503":
				return bad("Medicamento desconocido", "Búscalo en /v1/reference/medications")
			}
		}
		if err != nil {
			return err
		}
		return record(ctx, tx, "inventory.item_create", "item", it.ID)
	})
	return it, err
}

// LevelInput fija los mínimos y máximos de un producto en una bodega.
type LevelInput struct {
	ItemID string  `json:"item_id"`
	Min    float64 `json:"min_qty"`
	Max    float64 `json:"max_qty"`
}

func (s *Service) SetLevel(ctx context.Context, warehouseID string, in LevelInput) error {
	if in.Min < 0 || in.Max < in.Min || in.Max > maxQty || !decimals(in.Min, 3) || !decimals(in.Max, 3) {
		return bad("Mínimo y máximo inválidos", "0 ≤ mínimo ≤ máximo")
	}
	if !httpx.ValidUUID(in.ItemID) {
		return bad("Producto inválido", "")
	}
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := warehouse(ctx, tx, warehouseID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO inventory.levels (warehouse_id, item_id, min_qty, max_qty) VALUES ($1, $2, $3, $4)
			ON CONFLICT (warehouse_id, item_id) DO UPDATE SET min_qty = $3, max_qty = $4`, warehouseID, in.ItemID, in.Min, in.Max)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			return bad("Producto inválido", "")
		}
		if err != nil {
			return err
		}
		return record(ctx, tx, "inventory.level_set", "warehouse", warehouseID)
	})
}

// ---------- movimientos ----------

// move aplica un movimiento: bloquea el saldo del lote y el costo del
// producto en la bodega, calcula en la base el nuevo costo promedio y
// escribe el kárdex. qty es positiva para entradas y negativa para salidas;
// unitCost solo cuenta en entradas (las salidas salen al costo promedio).
// Devuelve el costo unitario con que se registró.
func move(ctx context.Context, tx pgx.Tx, now time.Time, warehouseID, itemID, lotID, kind string, qty, unitCost float64,
	refType, refID string, reason *string) (float64, error) {
	if _, err := tx.Exec(ctx, `INSERT INTO inventory.costs (warehouse_id, item_id, quantity, average_cost) VALUES ($1, $2, 0, 0)
		ON CONFLICT DO NOTHING`, warehouseID, itemID); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO inventory.balances (warehouse_id, lot_id, quantity) VALUES ($1, $2, 0) ON CONFLICT DO NOTHING`,
		warehouseID, lotID); err != nil {
		return 0, err
	}
	var lotQty float64
	if err := tx.QueryRow(ctx, `SELECT quantity FROM inventory.balances WHERE warehouse_id = $1 AND lot_id = $2 FOR UPDATE`,
		warehouseID, lotID).Scan(&lotQty); err != nil {
		return 0, err
	}
	var stock, avg float64
	if err := tx.QueryRow(ctx, `SELECT quantity, average_cost FROM inventory.costs WHERE warehouse_id = $1 AND item_id = $2 FOR UPDATE`,
		warehouseID, itemID).Scan(&stock, &avg); err != nil {
		return 0, err
	}
	if qty < 0 && lotQty+qty < -1e-9 {
		return 0, conflict("No hay existencias suficientes de ese lote", fmt.Sprintf("Hay %g", lotQty))
	}
	cost := avg
	if qty > 0 {
		cost = unitCost
	}
	// El promedio ponderado lo calcula la base en numeric.
	var balance, average float64
	err := tx.QueryRow(ctx, `UPDATE inventory.costs SET
			average_cost = CASE WHEN $3::numeric > 0 AND quantity + $3::numeric > 0
				THEN round((quantity * average_cost + $3::numeric * $4::numeric) / (quantity + $3::numeric), 4) ELSE average_cost END,
			quantity = quantity + $3::numeric
		WHERE warehouse_id = $1 AND item_id = $2 RETURNING quantity, average_cost`, warehouseID, itemID, qty, cost).Scan(&balance, &average)
	if err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `UPDATE inventory.balances SET quantity = quantity + $3::numeric WHERE warehouse_id = $1 AND lot_id = $2`,
		warehouseID, lotID, qty); err != nil {
		return 0, err
	}
	var ref *string
	if refID != "" {
		ref = &refID
	}
	_, err = tx.Exec(ctx, `INSERT INTO inventory.movements (warehouse_id, item_id, lot_id, kind, quantity, unit_cost, balance_after, average_after,
			reference_type, reference_id, reason, created_by, created_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
		warehouseID, itemID, lotID, kind, qty, cost, balance, average, refType, ref, reason, principal(ctx).UserID, now)
	return cost, err
}

// ReceiptLine es una línea de una entrada: producto, lote, vencimiento,
// cantidad y costo unitario.
type ReceiptLine struct {
	ItemID    string  `json:"item_id"`
	LotNumber string  `json:"lot_number"`
	ExpiresOn string  `json:"expires_on"`
	Quantity  float64 `json:"quantity"`
	UnitCost  float64 `json:"unit_cost"`
}

type ReceiptInput struct {
	WarehouseID string        `json:"warehouse_id"`
	Document    string        `json:"document"`
	Lines       []ReceiptLine `json:"lines"`
}

// Receipt es el resultado de una entrada.
type Receipt struct {
	ID    string  `json:"id"`
	Lines int     `json:"lines"`
	Total float64 `json:"total"`
}

// Receive registra una entrada de mercancía (compra o donación) con sus lotes.
// Un lote vencido no entra.
func (s *Service) Receive(ctx context.Context, in ReceiptInput) (Receipt, error) {
	var out Receipt
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var err error
		out, err = ReceiveIn(ctx, tx, s.now(), in, "receipt", "")
		if err != nil {
			return err
		}
		return record(ctx, tx, "inventory.receive", "receipt", out.ID)
	})
	return out, err
}

// ReceiveIn registra una entrada dentro de la transacción de otro módulo
// (la recepción de una orden de compra). refID vacío usa el id de la entrada.
func ReceiveIn(ctx context.Context, tx pgx.Tx, now time.Time, in ReceiptInput, refType, refID string) (Receipt, error) {
	in.Document = strings.TrimSpace(in.Document)
	if !textBetween(in.Document, 3, 60) {
		return Receipt{}, bad("Escribe el documento de la entrada", "Factura o remisión del proveedor, de 3 a 60 caracteres")
	}
	if len(in.Lines) == 0 || len(in.Lines) > 100 {
		return Receipt{}, bad("La entrada lleva entre 1 y 100 líneas", "")
	}
	today := now.In(Bogota).Format(time.DateOnly)
	for i := range in.Lines {
		l := &in.Lines[i]
		l.LotNumber = strings.ToUpper(strings.TrimSpace(l.LotNumber))
		switch {
		case !httpx.ValidUUID(l.ItemID):
			return Receipt{}, bad("Producto inválido", "")
		case !lotRe.MatchString(l.LotNumber):
			return Receipt{}, bad("Lote inválido", "Letras, números y - / ., hasta 30")
		case !validQty(l.Quantity):
			return Receipt{}, bad("Cantidad inválida", "Mayor que cero, hasta tres decimales")
		case l.UnitCost < 0 || l.UnitCost > 1e10 || !decimals(l.UnitCost, 4):
			return Receipt{}, bad("Costo unitario inválido", "")
		}
		if _, err := time.Parse(time.DateOnly, l.ExpiresOn); err != nil {
			return Receipt{}, bad("Vencimiento inválido", "AAAA-MM-DD")
		}
		if l.ExpiresOn <= today {
			return Receipt{}, bad("Ese lote ya está vencido: "+l.LotNumber, "")
		}
	}
	id := newID()
	if refID == "" {
		refID = id
	}
	out := Receipt{ID: id, Lines: len(in.Lines)}
	reason := "Entrada " + in.Document
	if err := warehouse(ctx, tx, in.WarehouseID); err != nil {
		return out, err
	}
	for _, l := range in.Lines {
		var active bool
		err := tx.QueryRow(ctx, `SELECT active FROM inventory.items WHERE id = $1`, l.ItemID).Scan(&active)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !active) {
			return out, bad("Producto inválido o inactivo", "")
		}
		if err != nil {
			return out, err
		}
		lotID, err := lotFor(ctx, tx, l.ItemID, l.LotNumber, l.ExpiresOn)
		if err != nil {
			return out, err
		}
		cost, err := move(ctx, tx, now, in.WarehouseID, l.ItemID, lotID, "receipt", l.Quantity, l.UnitCost, refType, refID, &reason)
		if err != nil {
			return out, err
		}
		out.Total += math.Round(l.Quantity*cost*100) / 100
	}
	out.Total = math.Round(out.Total*100) / 100
	return out, nil
}

// lotFor devuelve el lote del producto, o lo crea; si ya existe, el
// vencimiento tiene que coincidir.
func lotFor(ctx context.Context, tx pgx.Tx, itemID, number, expires string) (string, error) {
	var id, exp string
	err := tx.QueryRow(ctx, `SELECT id, expires_on::text FROM inventory.lots WHERE item_id = $1 AND lot_number = $2`, itemID, number).Scan(&id, &exp)
	if err == nil {
		if exp != expires {
			return "", conflict("El lote "+number+" ya existe con otro vencimiento", exp)
		}
		return id, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	err = tx.QueryRow(ctx, `INSERT INTO inventory.lots (item_id, lot_number, expires_on) VALUES ($1, $2, $3) RETURNING id`,
		itemID, number, expires).Scan(&id)
	return id, err
}

// lotInfo lee el producto de un lote.
func lotInfo(ctx context.Context, tx pgx.Tx, lotID string) (itemID string, err error) {
	if !httpx.ValidUUID(lotID) {
		return "", bad("Lote inválido", "")
	}
	err = tx.QueryRow(ctx, `SELECT item_id FROM inventory.lots WHERE id = $1`, lotID).Scan(&itemID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", bad("Lote inválido", "")
	}
	return itemID, err
}

// TransferLine es un lote y una cantidad a trasladar.
type TransferLine struct {
	LotID    string  `json:"lot_id"`
	Quantity float64 `json:"quantity"`
}

type TransferInput struct {
	From  string         `json:"from_warehouse_id"`
	To    string         `json:"to_warehouse_id"`
	Lines []TransferLine `json:"lines"`
}

// Transfer lleva existencias entre bodegas de la sede al costo promedio de origen.
func (s *Service) Transfer(ctx context.Context, in TransferInput) (string, error) {
	if in.From == in.To {
		return "", bad("La bodega de origen y la de destino son la misma", "")
	}
	if len(in.Lines) == 0 || len(in.Lines) > 100 {
		return "", bad("El traslado lleva entre 1 y 100 líneas", "")
	}
	for _, l := range in.Lines {
		if !validQty(l.Quantity) {
			return "", bad("Cantidad inválida", "")
		}
	}
	id := newID()
	now := s.now()
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := warehouse(ctx, tx, in.From); err != nil {
			return err
		}
		if err := warehouse(ctx, tx, in.To); err != nil {
			return err
		}
		for _, l := range in.Lines {
			itemID, err := lotInfo(ctx, tx, l.LotID)
			if err != nil {
				return err
			}
			cost, err := move(ctx, tx, now, in.From, itemID, l.LotID, "transfer_out", -l.Quantity, 0, "transfer", id, nil)
			if err != nil {
				return err
			}
			if _, err := move(ctx, tx, now, in.To, itemID, l.LotID, "transfer_in", l.Quantity, cost, "transfer", id, nil); err != nil {
				return err
			}
		}
		return record(ctx, tx, "inventory.transfer", "transfer", id)
	})
	return id, err
}

type AdjustmentInput struct {
	WarehouseID string  `json:"warehouse_id"`
	LotID       string  `json:"lot_id"`
	Quantity    float64 `json:"quantity"`
	Reason      string  `json:"reason"`
}

// Adjust corrige una existencia (conteo, avería, vencimiento) con su motivo.
// Un ajuste positivo entra al costo promedio vigente.
func (s *Service) Adjust(ctx context.Context, in AdjustmentInput) error {
	in.Reason = strings.TrimSpace(in.Reason)
	switch {
	case !validQty(math.Abs(in.Quantity)):
		return bad("Cantidad inválida", "Positiva para sumar, negativa para restar")
	case !textBetween(in.Reason, 10, 500):
		return bad("Escribe el motivo del ajuste", "Entre 10 y 500 caracteres")
	}
	now := s.now()
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := warehouse(ctx, tx, in.WarehouseID); err != nil {
			return err
		}
		itemID, err := lotInfo(ctx, tx, in.LotID)
		if err != nil {
			return err
		}
		kind := "adjustment_out"
		var avg float64
		if in.Quantity > 0 {
			kind = "adjustment_in"
			err := tx.QueryRow(ctx, `SELECT average_cost FROM inventory.costs WHERE warehouse_id = $1 AND item_id = $2`, in.WarehouseID, itemID).Scan(&avg)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		id := newID()
		if _, err := move(ctx, tx, now, in.WarehouseID, itemID, in.LotID, kind, in.Quantity, avg, "adjustment", id, &in.Reason); err != nil {
			return err
		}
		return record(ctx, tx, "inventory.adjust", "adjustment", id)
	})
}

// Issue saca existencias en una transacción de otro módulo (dispensación,
// hoja de gastos de cirugía) y devuelve el costo unitario de la salida.
func Issue(ctx context.Context, tx pgx.Tx, now time.Time, warehouseID, lotID string, qty float64, refType, refID string) (float64, error) {
	if !validQty(qty) {
		return 0, bad("Cantidad inválida", "")
	}
	itemID, err := lotInfo(ctx, tx, lotID)
	if err != nil {
		return 0, err
	}
	return move(ctx, tx, now, warehouseID, itemID, lotID, "issue", -qty, 0, refType, refID, nil)
}

// ---------- consultas ----------

// LotStock es la existencia de un lote.
type LotStock struct {
	LotID       string  `json:"lot_id"`
	LotNumber   string  `json:"lot_number"`
	ExpiresOn   string  `json:"expires_on"`
	Quantity    float64 `json:"quantity"`
	Expired     bool    `json:"expired"`
	ExpiresSoon bool    `json:"expires_soon"`
}

// StockRow es la existencia de un producto en la bodega.
type StockRow struct {
	Item        Item       `json:"item"`
	Quantity    float64    `json:"quantity"`
	AverageCost float64    `json:"average_cost"`
	Value       float64    `json:"value"`
	MinQty      *float64   `json:"min_qty"`
	MaxQty      *float64   `json:"max_qty"`
	BelowMin    bool       `json:"below_min"`
	Lots        []LotStock `json:"lots"`
}

// Stock devuelve las existencias de una bodega: por producto, con costo,
// valor, mínimos y lotes en orden de vencimiento (primero el que vence antes).
func (s *Service) Stock(ctx context.Context, warehouseID string) ([]StockRow, error) {
	if err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var x string
		err := tx.QueryRow(ctx, `SELECT id FROM inventory.warehouses WHERE id = $1 AND site_id = $2`, warehouseID, principal(ctx).SiteID).Scan(&x)
		if errors.Is(err, pgx.ErrNoRows) || !httpx.ValidUUID(warehouseID) {
			return errNotFound
		}
		return err
	}); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT i.id, i.code, i.name, i.kind, i.unit, i.medication_code, i.cum, i.invima, i.controlled, i.active,
			coalesce(c.quantity, 0), coalesce(c.average_cost, 0), l.min_qty, l.max_qty
		FROM inventory.items i LEFT JOIN inventory.costs c ON c.item_id = i.id AND c.warehouse_id = $1
		LEFT JOIN inventory.levels l ON l.item_id = i.id AND l.warehouse_id = $1
		WHERE c.item_id IS NOT NULL OR l.item_id IS NOT NULL ORDER BY i.name`, warehouseID)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (StockRow, error) {
		var x StockRow
		err := r.Scan(&x.Item.ID, &x.Item.Code, &x.Item.Name, &x.Item.Kind, &x.Item.Unit, &x.Item.MedicationCode, &x.Item.CUM, &x.Item.INVIMA,
			&x.Item.Controlled, &x.Item.Active, &x.Quantity, &x.AverageCost, &x.MinQty, &x.MaxQty)
		x.Value = math.Round(x.Quantity*x.AverageCost*100) / 100
		x.BelowMin = x.MinQty != nil && x.Quantity < *x.MinQty
		x.Lots = []LotStock{}
		return x, err
	})
	if err != nil {
		return nil, err
	}
	now := s.now().In(Bogota)
	today, soon := now.Format(time.DateOnly), now.Add(ExpiryWarning).Format(time.DateOnly)
	lots, err := s.db.Query(ctx, `SELECT l.item_id, l.id, l.lot_number, l.expires_on::text, b.quantity FROM inventory.balances b
		JOIN inventory.lots l ON l.id = b.lot_id WHERE b.warehouse_id = $1 AND b.quantity > 0 ORDER BY l.expires_on, l.lot_number`, warehouseID)
	if err != nil {
		return nil, err
	}
	defer lots.Close()
	index := map[string]int{}
	for i, x := range out {
		index[x.Item.ID] = i
	}
	for lots.Next() {
		var itemID string
		var l LotStock
		if err := lots.Scan(&itemID, &l.LotID, &l.LotNumber, &l.ExpiresOn, &l.Quantity); err != nil {
			return nil, err
		}
		l.Expired, l.ExpiresSoon = l.ExpiresOn <= today, l.ExpiresOn > today && l.ExpiresOn <= soon
		if i, ok := index[itemID]; ok {
			out[i].Lots = append(out[i].Lots, l)
		}
	}
	return out, lots.Err()
}

// Movement es una línea del kárdex.
type Movement struct {
	ID            int64     `json:"id"`
	Kind          string    `json:"kind"`
	LotNumber     string    `json:"lot_number"`
	Quantity      float64   `json:"quantity"`
	UnitCost      float64   `json:"unit_cost"`
	TotalCost     float64   `json:"total_cost"`
	BalanceAfter  float64   `json:"balance_after"`
	AverageAfter  float64   `json:"average_after"`
	ReferenceType *string   `json:"reference_type"`
	ReferenceID   *string   `json:"reference_id"`
	Reason        *string   `json:"reason"`
	CreatedBy     string    `json:"created_by"`
	CreatedAt     time.Time `json:"created_at"`
}

// Kardex devuelve los movimientos de un producto en una bodega, del más reciente al más antiguo.
func (s *Service) Kardex(ctx context.Context, warehouseID, itemID string) ([]Movement, error) {
	if !httpx.ValidUUID(warehouseID) || !httpx.ValidUUID(itemID) {
		return nil, errNotFound
	}
	rows, err := s.db.Query(ctx, `SELECT m.id, m.kind, l.lot_number, m.quantity, m.unit_cost, m.total_cost, m.balance_after, m.average_after,
			m.reference_type, m.reference_id, m.reason, u.full_name, m.created_at
		FROM inventory.movements m JOIN inventory.lots l ON l.id = m.lot_id JOIN identity.users u ON u.id = m.created_by
		JOIN inventory.warehouses w ON w.id = m.warehouse_id
		WHERE m.warehouse_id = $1 AND m.item_id = $2 AND w.site_id = $3 ORDER BY m.id DESC LIMIT 500`, warehouseID, itemID, principal(ctx).SiteID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Movement])
}
