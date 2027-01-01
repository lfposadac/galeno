// Package purchasing son las compras: proveedores con NIT y dígito de
// verificación, órdenes de compra que aprueba alguien distinto de quien las
// elabora, recepción total o parcial en inventario con lotes, legalización
// con la factura del proveedor (que debe cuadrar con lo recibido) y cuentas
// por pagar con sus pagos y edades.
package purchasing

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
	_ "time/tzdata" // la hora de Colombia, aunque el sistema no tenga la base de zonas
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lfposadac/galeno/internal/modules/inventory"
	"github.com/lfposadac/galeno/internal/platform/audit"
	"github.com/lfposadac/galeno/internal/platform/httpx"
)

var bogota = func() *time.Location {
	l, err := time.LoadLocation("America/Bogota")
	if err != nil {
		panic(err)
	}
	return l
}()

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
	nitRe       = regexp.MustCompile(`^[0-9]{5,15}$`)
	numberRe    = regexp.MustCompile(`^[A-Z0-9-]{1,30}$`)
	cufeRe      = regexp.MustCompile(`^[0-9a-f]{96}$`)
	emailRe     = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
	lotRe       = regexp.MustCompile(`^[A-Z0-9/.-]{1,30}$`)
	taxRates    = map[float64]bool{0: true, 5: true, 19: true}
)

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

func newID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// VerificationDigit calcula el dígito de verificación de un NIT con los
// pesos de la DIAN.
func VerificationDigit(nit string) int {
	weights := []int{3, 7, 13, 17, 19, 23, 29, 37, 41, 43, 47, 53, 59, 67, 71}
	sum := 0
	for i := 0; i < len(nit) && i < len(weights); i++ {
		sum += int(nit[len(nit)-1-i]-'0') * weights[i]
	}
	r := sum % 11
	if r > 1 {
		return 11 - r
	}
	return r
}

// ---------- proveedores ----------

type Supplier struct {
	ID        string  `json:"id"`
	NIT       string  `json:"nit"`
	DV        int     `json:"dv"`
	Name      string  `json:"name"`
	Email     *string `json:"email"`
	TermsDays int     `json:"terms_days"`
	Active    bool    `json:"active"`
}

type SupplierInput struct {
	NIT       string  `json:"nit"`
	DV        int     `json:"dv"`
	Name      string  `json:"name"`
	Email     *string `json:"email"`
	TermsDays int     `json:"terms_days"`
}

func (s *Service) Suppliers(ctx context.Context) ([]Supplier, error) {
	rows, err := s.db.Query(ctx, `SELECT id, nit, dv, name, email, terms_days, active FROM purchasing.suppliers ORDER BY active DESC, name`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Supplier])
}

func (s *Service) CreateSupplier(ctx context.Context, in SupplierInput) (Supplier, error) {
	in.NIT = strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(in.NIT), ".", ""), " ", "")
	in.Name = strings.Join(strings.Fields(in.Name), " ")
	switch {
	case !nitRe.MatchString(in.NIT):
		return Supplier{}, bad("NIT inválido", "De 5 a 15 dígitos, sin el dígito de verificación")
	case in.DV != VerificationDigit(in.NIT):
		return Supplier{}, bad("El dígito de verificación no corresponde al NIT", "Revisa el RUT del proveedor")
	case !textBetween(in.Name, 3, 200):
		return Supplier{}, bad("Escribe la razón social", "De 3 a 200 caracteres")
	case in.TermsDays < 0 || in.TermsDays > 180:
		return Supplier{}, bad("Plazo de pago inválido", "De 0 a 180 días")
	}
	if in.Email != nil {
		v := strings.TrimSpace(*in.Email)
		if v == "" {
			in.Email = nil
		} else if !emailRe.MatchString(v) || len(v) > 200 {
			return Supplier{}, bad("Correo inválido", "")
		} else {
			in.Email = &v
		}
	}
	out := Supplier{NIT: in.NIT, DV: in.DV, Name: in.Name, Email: in.Email, TermsDays: in.TermsDays, Active: true}
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `INSERT INTO purchasing.suppliers (nit, dv, name, email, terms_days, created_at)
			VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`, in.NIT, in.DV, in.Name, in.Email, in.TermsDays, s.now()).Scan(&out.ID)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return conflict("Ya hay un proveedor con ese NIT", "")
		}
		if err != nil {
			return err
		}
		return record(ctx, tx, "purchasing.supplier_create", "supplier", out.ID)
	})
	return out, err
}

// ---------- órdenes de compra ----------

type LineInput struct {
	ItemID    string  `json:"item_id"`
	Quantity  float64 `json:"quantity"`
	UnitPrice float64 `json:"unit_price"`
	TaxRate   float64 `json:"tax_rate"`
}

type OrderInput struct {
	SupplierID string      `json:"supplier_id"`
	Notes      *string     `json:"notes"`
	Lines      []LineInput `json:"lines"`
}

type Line struct {
	Line      int     `json:"line"`
	ItemID    string  `json:"item_id"`
	Code      string  `json:"code"`
	Name      string  `json:"name"`
	Unit      string  `json:"unit"`
	Quantity  float64 `json:"quantity"`
	UnitPrice float64 `json:"unit_price"`
	TaxRate   float64 `json:"tax_rate"`
	Subtotal  float64 `json:"subtotal"`
	Tax       float64 `json:"tax"`
	Received  float64 `json:"received"`
}

type ReceiptRef struct {
	ID         string    `json:"id"`
	Warehouse  string    `json:"warehouse"`
	Document   string    `json:"document"`
	ReceivedBy string    `json:"received_by"`
	ReceivedAt time.Time `json:"received_at"`
	InvoiceID  *string   `json:"invoice_id"`
	Subtotal   float64   `json:"subtotal"`
	Tax        float64   `json:"tax"`
}

type Order struct {
	ID           string       `json:"id"`
	Number       string       `json:"number"`
	Supplier     Supplier     `json:"supplier"`
	Status       string       `json:"status"`
	Notes        *string      `json:"notes"`
	CreatedBy    string       `json:"created_by"`
	CreatedAt    time.Time    `json:"created_at"`
	ApprovedBy   *string      `json:"approved_by"`
	ApprovedAt   *time.Time   `json:"approved_at"`
	CancelReason *string      `json:"cancel_reason"`
	Subtotal     float64      `json:"subtotal"`
	Tax          float64      `json:"tax"`
	Total        float64      `json:"total"`
	Lines        []Line       `json:"lines"`
	Receipts     []ReceiptRef `json:"receipts"`
}

func (s *Service) orders(ctx context.Context, q inventory.Querier, where string, args ...any) ([]Order, error) {
	rows, err := q.Query(ctx, `SELECT o.id, o.number, p.id, p.nit, p.dv, p.name, p.email, p.terms_days, p.active, o.status, o.notes,
			c.full_name, o.created_at, a.full_name, o.approved_at, o.cancel_reason,
			coalesce((SELECT sum(subtotal) FROM purchasing.order_lines l WHERE l.order_id = o.id), 0),
			coalesce((SELECT sum(tax) FROM purchasing.order_lines l WHERE l.order_id = o.id), 0)
		FROM purchasing.orders o JOIN purchasing.suppliers p ON p.id = o.supplier_id JOIN identity.users c ON c.id = o.created_by
		LEFT JOIN identity.users a ON a.id = o.approved_by
		WHERE `+where+` ORDER BY o.created_at DESC LIMIT 200`, args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Order, error) {
		var o Order
		p := &o.Supplier
		err := r.Scan(&o.ID, &o.Number, &p.ID, &p.NIT, &p.DV, &p.Name, &p.Email, &p.TermsDays, &p.Active, &o.Status, &o.Notes,
			&o.CreatedBy, &o.CreatedAt, &o.ApprovedBy, &o.ApprovedAt, &o.CancelReason, &o.Subtotal, &o.Tax)
		o.Total = round2(o.Subtotal + o.Tax)
		o.Lines, o.Receipts = []Line{}, []ReceiptRef{}
		return o, err
	})
	return list, err
}

func (s *Service) detail(ctx context.Context, q inventory.Querier, id string) (Order, error) {
	list, err := s.orders(ctx, q, `o.id = $1 AND o.site_id = $2`, id, principal(ctx).SiteID)
	if err != nil {
		return Order{}, err
	}
	if len(list) == 0 {
		return Order{}, errNotFound
	}
	o := list[0]
	rows, err := q.Query(ctx, `SELECT l.line, l.item_id, l.quantity, l.unit_price, l.tax_rate, l.subtotal, l.tax,
			coalesce((SELECT sum(r.quantity) FROM purchasing.receipt_lines r WHERE r.order_id = l.order_id AND r.line = l.line), 0)
		FROM purchasing.order_lines l WHERE l.order_id = $1 ORDER BY l.line`, id)
	if err != nil {
		return o, err
	}
	o.Lines, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Line, error) {
		var l Line
		err := r.Scan(&l.Line, &l.ItemID, &l.Quantity, &l.UnitPrice, &l.TaxRate, &l.Subtotal, &l.Tax, &l.Received)
		return l, err
	})
	if err != nil {
		return o, err
	}
	ids := make([]string, len(o.Lines))
	for i, l := range o.Lines {
		ids[i] = l.ItemID
	}
	labels, err := inventory.ItemLabels(ctx, q, ids)
	if err != nil {
		return o, err
	}
	for i := range o.Lines {
		l := labels[o.Lines[i].ItemID]
		o.Lines[i].Code, o.Lines[i].Name, o.Lines[i].Unit = l.Code, l.Name, l.Unit
	}
	rows, err = q.Query(ctx, `SELECT r.id, r.warehouse_id, r.document, u.full_name, r.received_at, r.invoice_id,
			coalesce(sum(round(rl.quantity * l.unit_price, 2)), 0), coalesce(sum(round(rl.quantity * l.unit_price * l.tax_rate / 100, 2)), 0)
		FROM purchasing.receipts r JOIN identity.users u ON u.id = r.received_by
		LEFT JOIN purchasing.receipt_lines rl ON rl.receipt_id = r.id
		LEFT JOIN purchasing.order_lines l ON l.order_id = rl.order_id AND l.line = rl.line
		WHERE r.order_id = $1 GROUP BY r.id, u.full_name ORDER BY r.received_at`, id)
	if err != nil {
		return o, err
	}
	var whs []string
	wh := map[int]string{}
	o.Receipts, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (ReceiptRef, error) {
		var x ReceiptRef
		var w string
		err := r.Scan(&x.ID, &w, &x.Document, &x.ReceivedBy, &x.ReceivedAt, &x.InvoiceID, &x.Subtotal, &x.Tax)
		wh[len(whs)] = w
		whs = append(whs, w)
		return x, err
	})
	if err != nil {
		return o, err
	}
	_, names, err := inventory.Labels(ctx, q, nil, whs)
	if err != nil {
		return o, err
	}
	for i := range o.Receipts {
		o.Receipts[i].Warehouse = names[wh[i]]
	}
	return o, nil
}

// Orders devuelve las órdenes de compra de la sede.
func (s *Service) Orders(ctx context.Context) ([]Order, error) {
	return s.orders(ctx, s.db, `o.site_id = $1`, principal(ctx).SiteID)
}

// Order devuelve una orden de compra de la sede con sus líneas y recepciones.
func (s *Service) Order(ctx context.Context, id string) (Order, error) {
	if !httpx.ValidUUID(id) {
		return Order{}, errNotFound
	}
	return s.detail(ctx, s.db, id)
}

// CreateOrder elabora una orden de compra en borrador.
func (s *Service) CreateOrder(ctx context.Context, in OrderInput) (Order, error) {
	if !httpx.ValidUUID(in.SupplierID) {
		return Order{}, bad("Elige el proveedor", "")
	}
	if in.Notes != nil {
		v := strings.TrimSpace(*in.Notes)
		if v == "" {
			in.Notes = nil
		} else if !textBetween(v, 1, 1000) {
			return Order{}, bad("Observaciones muy largas", "")
		} else {
			in.Notes = &v
		}
	}
	if len(in.Lines) == 0 || len(in.Lines) > 100 {
		return Order{}, bad("La orden lleva de 1 a 100 líneas", "")
	}
	seen := map[string]bool{}
	for _, l := range in.Lines {
		switch {
		case !httpx.ValidUUID(l.ItemID) || seen[l.ItemID]:
			return Order{}, bad("Producto inválido o repetido", "")
		case l.Quantity <= 0 || l.Quantity > 1e7 || l.Quantity*1000 != math.Trunc(l.Quantity*1000):
			return Order{}, bad("Cantidad inválida", "")
		case l.UnitPrice < 0 || l.UnitPrice > 1e10 || l.UnitPrice*10000 != math.Trunc(l.UnitPrice*10000):
			return Order{}, bad("Precio unitario inválido", "")
		case !taxRates[l.TaxRate]:
			return Order{}, bad("IVA inválido", "0, 5 o 19 %")
		}
		seen[l.ItemID] = true
	}
	pr := principal(ctx)
	now := s.now()
	id := newID()
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var active bool
		if err := tx.QueryRow(ctx, `SELECT active FROM purchasing.suppliers WHERE id = $1`, in.SupplierID).Scan(&active); errors.Is(err, pgx.ErrNoRows) || (err == nil && !active) {
			return bad("Proveedor inválido o inactivo", "")
		} else if err != nil {
			return err
		}
		ids := make([]string, 0, len(in.Lines))
		for _, l := range in.Lines {
			ids = append(ids, l.ItemID)
		}
		labels, err := inventory.ItemLabels(ctx, tx, ids)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if l, ok := labels[id]; !ok || !l.Active {
				return bad("Producto inválido o inactivo", "")
			}
		}
		year := now.In(bogota).Format("2006")
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('purchasing:number:' || $1, 0))`, year); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM purchasing.orders WHERE number LIKE 'OC-' || $1 || '-%'`, year).Scan(&n); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO purchasing.orders (id, site_id, number, supplier_id, notes, created_by, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`, id, pr.SiteID, fmt.Sprintf("OC-%s-%05d", year, n+1), in.SupplierID, in.Notes, pr.UserID, now); err != nil {
			return err
		}
		for i, l := range in.Lines {
			if _, err := tx.Exec(ctx, `INSERT INTO purchasing.order_lines (order_id, line, item_id, quantity, unit_price, tax_rate)
				VALUES ($1, $2, $3, $4, $5, $6)`, id, i+1, l.ItemID, l.Quantity, l.UnitPrice, l.TaxRate); err != nil {
				return err
			}
		}
		return record(ctx, tx, "purchasing.order_create", "purchase_order", id)
	})
	if err != nil {
		return Order{}, err
	}
	return s.Order(ctx, id)
}

// lockOrder bloquea una orden de la sede y devuelve su estado y autor.
func lockOrder(ctx context.Context, tx pgx.Tx, id string) (status, createdBy string, err error) {
	if !httpx.ValidUUID(id) {
		return "", "", errNotFound
	}
	err = tx.QueryRow(ctx, `SELECT status, created_by FROM purchasing.orders WHERE id = $1 AND site_id = $2 FOR UPDATE`,
		id, principal(ctx).SiteID).Scan(&status, &createdBy)
	if errors.Is(err, pgx.ErrNoRows) {
		err = errNotFound
	}
	return
}

// Approve aprueba una orden en borrador. La aprueba alguien distinto de quien
// la elaboró (segregación de funciones).
func (s *Service) Approve(ctx context.Context, id string) (Order, error) {
	pr := principal(ctx)
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		status, createdBy, err := lockOrder(ctx, tx, id)
		if err != nil {
			return err
		}
		if status != "draft" {
			return conflict("La orden no está en borrador", "")
		}
		if createdBy == pr.UserID {
			return httpx.Errf(http.StatusForbidden, "No apruebas una orden que elaboraste", "La aprueba otra persona de compras")
		}
		if _, err := tx.Exec(ctx, `UPDATE purchasing.orders SET status = 'approved', approved_by = $2, approved_at = $3 WHERE id = $1`,
			id, pr.UserID, s.now()); err != nil {
			return err
		}
		return record(ctx, tx, "purchasing.order_approve", "purchase_order", id)
	})
	if err != nil {
		return Order{}, err
	}
	return s.Order(ctx, id)
}

// Cancel anula una orden sin recepciones, con el motivo.
func (s *Service) Cancel(ctx context.Context, id, reason string) (Order, error) {
	reason = strings.TrimSpace(reason)
	if !textBetween(reason, 10, 500) {
		return Order{}, bad("Escribe por qué se anula", "De 10 a 500 caracteres")
	}
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		status, _, err := lockOrder(ctx, tx, id)
		if err != nil {
			return err
		}
		if status != "draft" && status != "approved" {
			return conflict("La orden ya tiene recepciones o está anulada", "")
		}
		if _, err := tx.Exec(ctx, `UPDATE purchasing.orders SET status = 'cancelled', cancel_reason = $2 WHERE id = $1`, id, reason); err != nil {
			return err
		}
		return record(ctx, tx, "purchasing.order_cancel", "purchase_order", id)
	})
	if err != nil {
		return Order{}, err
	}
	return s.Order(ctx, id)
}

type ReceiveLine struct {
	Line      int     `json:"line"`
	Quantity  float64 `json:"quantity"`
	LotNumber string  `json:"lot_number"`
	ExpiresOn string  `json:"expires_on"`
}

type ReceiveInput struct {
	WarehouseID string        `json:"warehouse_id"`
	Document    string        `json:"document"`
	Lines       []ReceiveLine `json:"lines"`
}

// Receive recibe una orden aprobada, total o parcialmente, en una bodega de la
// sede. Entra al inventario a su precio con IVA: la IPS no lo descuenta, así
// que es mayor valor del costo.
func (s *Service) Receive(ctx context.Context, id string, in ReceiveInput) (Order, error) {
	in.Document = strings.TrimSpace(in.Document)
	if !textBetween(in.Document, 3, 60) {
		return Order{}, bad("Escribe la remisión o factura que llega con la mercancía", "De 3 a 60 caracteres")
	}
	if len(in.Lines) == 0 || len(in.Lines) > 100 {
		return Order{}, bad("Registra de 1 a 100 líneas", "")
	}
	for i := range in.Lines {
		in.Lines[i].LotNumber = strings.ToUpper(strings.TrimSpace(in.Lines[i].LotNumber))
		if !lotRe.MatchString(in.Lines[i].LotNumber) {
			return Order{}, bad("Lote inválido", "")
		}
	}
	pr := principal(ctx)
	now := s.now()
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		status, _, err := lockOrder(ctx, tx, id)
		if err != nil {
			return err
		}
		if status != "approved" && status != "partial" {
			return conflict("La orden no está aprobada o ya se recibió completa", "")
		}
		o, err := s.detail(ctx, tx, id)
		if err != nil {
			return err
		}
		lines := map[int]Line{}
		for _, l := range o.Lines {
			lines[l.Line] = l
		}
		taken := map[int]float64{}
		receipt := inventory.ReceiptInput{WarehouseID: in.WarehouseID, Document: in.Document}
		for _, l := range in.Lines {
			ol, ok := lines[l.Line]
			if !ok {
				return bad("Línea inválida", fmt.Sprintf("La orden no tiene línea %d", l.Line))
			}
			taken[l.Line] += l.Quantity
			if pending := ol.Quantity - ol.Received; taken[l.Line] > pending+1e-9 {
				return conflict("Es más de lo pendiente", fmt.Sprintf("%s: quedan %g", ol.Name, pending))
			}
			cost := math.Round(ol.UnitPrice*(1+ol.TaxRate/100)*10000) / 10000
			receipt.Lines = append(receipt.Lines, inventory.ReceiptLine{ItemID: ol.ItemID, LotNumber: l.LotNumber, ExpiresOn: l.ExpiresOn,
				Quantity: l.Quantity, UnitCost: cost})
		}
		if _, err := inventory.ReceiveIn(ctx, tx, now, receipt, "purchase", id); err != nil {
			return err
		}
		receiptID := newID()
		if _, err := tx.Exec(ctx, `INSERT INTO purchasing.receipts (id, order_id, warehouse_id, document, received_by, received_at)
			VALUES ($1, $2, $3, $4, $5, $6)`, receiptID, id, in.WarehouseID, in.Document, pr.UserID, now); err != nil {
			return err
		}
		for _, l := range in.Lines {
			if _, err := tx.Exec(ctx, `INSERT INTO purchasing.receipt_lines (receipt_id, order_id, line, lot_number, expires_on, quantity)
				VALUES ($1, $2, $3, $4, $5, $6)`, receiptID, id, l.Line, l.LotNumber, l.ExpiresOn, l.Quantity); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE purchasing.orders o SET status = CASE WHEN NOT EXISTS (
				SELECT 1 FROM purchasing.order_lines l WHERE l.order_id = o.id AND l.quantity >
					coalesce((SELECT sum(r.quantity) FROM purchasing.receipt_lines r WHERE r.order_id = l.order_id AND r.line = l.line), 0))
			THEN 'received' ELSE 'partial' END WHERE o.id = $1`, id); err != nil {
			return err
		}
		return record(ctx, tx, "purchasing.receive", "purchase_order", id)
	})
	if err != nil {
		return Order{}, err
	}
	return s.Order(ctx, id)
}

// ---------- facturas y cuentas por pagar ----------

type InvoiceInput struct {
	SupplierID string   `json:"supplier_id"`
	ReceiptIDs []string `json:"receipt_ids"`
	Number     string   `json:"number"`
	CUFE       *string  `json:"cufe"`
	IssuedOn   string   `json:"issued_on"`
	// Total de la factura del proveedor: tiene que cuadrar con lo recibido.
	Total float64 `json:"total"`
}

type Payment struct {
	ID        string  `json:"id"`
	Amount    float64 `json:"amount"`
	PaidOn    string  `json:"paid_on"`
	Reference string  `json:"reference"`
}

type Invoice struct {
	ID         string    `json:"id"`
	Supplier   Supplier  `json:"supplier"`
	Number     string    `json:"number"`
	CUFE       *string   `json:"cufe"`
	IssuedOn   string    `json:"issued_on"`
	DueOn      string    `json:"due_on"`
	Subtotal   float64   `json:"subtotal"`
	Tax        float64   `json:"tax"`
	Total      float64   `json:"total"`
	Paid       float64   `json:"paid"`
	Balance    float64   `json:"balance"`
	DaysLate   int       `json:"days_late"`
	RecordedAt time.Time `json:"recorded_at"`
	Payments   []Payment `json:"payments"`
}

func (s *Service) invoices(ctx context.Context, q inventory.Querier, where string, args ...any) ([]Invoice, error) {
	today := s.now().In(bogota).Format(time.DateOnly)
	args = append([]any{today}, args...)
	rows, err := q.Query(ctx, `SELECT i.id, p.id, p.nit, p.dv, p.name, p.email, p.terms_days, p.active, i.number, i.cufe,
			to_char(i.issued_on, 'YYYY-MM-DD'), to_char(i.due_on, 'YYYY-MM-DD'), i.subtotal, i.tax, i.total,
			coalesce((SELECT sum(amount) FROM purchasing.payments x WHERE x.invoice_id = i.id), 0), greatest($1::date - i.due_on, 0), i.recorded_at
		FROM purchasing.invoices i JOIN purchasing.suppliers p ON p.id = i.supplier_id
		WHERE `+where+` ORDER BY i.due_on, i.number LIMIT 500`, args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Invoice, error) {
		var x Invoice
		p := &x.Supplier
		err := r.Scan(&x.ID, &p.ID, &p.NIT, &p.DV, &p.Name, &p.Email, &p.TermsDays, &p.Active, &x.Number, &x.CUFE, &x.IssuedOn, &x.DueOn,
			&x.Subtotal, &x.Tax, &x.Total, &x.Paid, &x.DaysLate, &x.RecordedAt)
		x.Balance = round2(x.Total - x.Paid)
		if x.Balance <= 0 {
			x.DaysLate = 0
		}
		x.Payments = []Payment{}
		return x, err
	})
	if err != nil || len(list) == 0 {
		return list, err
	}
	ids := make([]string, len(list))
	index := map[string]int{}
	for i, x := range list {
		ids[i], index[x.ID] = x.ID, i
	}
	rows, err = q.Query(ctx, `SELECT invoice_id, id, amount, to_char(paid_on, 'YYYY-MM-DD'), reference FROM purchasing.payments
		WHERE invoice_id = ANY($1::uuid[]) ORDER BY paid_on, recorded_at`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var inv string
		var p Payment
		if err := rows.Scan(&inv, &p.ID, &p.Amount, &p.PaidOn, &p.Reference); err != nil {
			return nil, err
		}
		list[index[inv]].Payments = append(list[index[inv]].Payments, p)
	}
	return list, rows.Err()
}

// Invoices devuelve las facturas de proveedores de la sede.
func (s *Service) Invoices(ctx context.Context) ([]Invoice, error) {
	return s.invoices(ctx, s.db, `i.site_id = $2`, principal(ctx).SiteID)
}

// RecordInvoice legaliza recepciones con la factura del proveedor y crea la
// cuenta por pagar. El subtotal y el IVA los calcula la base con lo recibido a
// los precios de la orden; la factura tiene que cuadrar.
func (s *Service) RecordInvoice(ctx context.Context, in InvoiceInput) (Invoice, error) {
	in.Number = strings.ToUpper(strings.TrimSpace(in.Number))
	switch {
	case !httpx.ValidUUID(in.SupplierID):
		return Invoice{}, bad("Elige el proveedor", "")
	case !numberRe.MatchString(in.Number):
		return Invoice{}, bad("Número de factura inválido", "Letras, números y guiones, hasta 30")
	case len(in.ReceiptIDs) == 0 || len(in.ReceiptIDs) > 50:
		return Invoice{}, bad("Elige las recepciones que legaliza", "De 1 a 50")
	case in.Total <= 0:
		return Invoice{}, bad("Total inválido", "")
	}
	for _, r := range in.ReceiptIDs {
		if !httpx.ValidUUID(r) {
			return Invoice{}, bad("Recepción inválida", "")
		}
	}
	if in.CUFE != nil {
		v := strings.ToLower(strings.TrimSpace(*in.CUFE))
		if v == "" {
			in.CUFE = nil
		} else if !cufeRe.MatchString(v) {
			return Invoice{}, bad("CUFE inválido", "96 caracteres hexadecimales")
		} else {
			in.CUFE = &v
		}
	}
	issued, err := time.ParseInLocation(time.DateOnly, in.IssuedOn, bogota)
	if err != nil {
		return Invoice{}, bad("Fecha de la factura inválida", "AAAA-MM-DD")
	}
	if in.IssuedOn > s.now().In(bogota).Format(time.DateOnly) {
		return Invoice{}, bad("La fecha de la factura es futura", "")
	}
	pr := principal(ctx)
	id := newID()
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var terms int
		if err := tx.QueryRow(ctx, `SELECT terms_days FROM purchasing.suppliers WHERE id = $1`, in.SupplierID).Scan(&terms); errors.Is(err, pgx.ErrNoRows) {
			return bad("Proveedor inválido", "")
		} else if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT 1 FROM purchasing.receipts WHERE id = ANY($1::uuid[]) FOR UPDATE`, in.ReceiptIDs); err != nil {
			return err
		}
		var found, foreign, invoiced int
		var subtotal, tax float64
		if err := tx.QueryRow(ctx, `SELECT count(DISTINCT r.id),
				count(DISTINCT r.id) FILTER (WHERE o.supplier_id <> $2 OR o.site_id <> $3),
				count(DISTINCT r.id) FILTER (WHERE r.invoice_id IS NOT NULL),
				coalesce(sum(round(rl.quantity * l.unit_price, 2)), 0), coalesce(sum(round(rl.quantity * l.unit_price * l.tax_rate / 100, 2)), 0)
			FROM purchasing.receipts r JOIN purchasing.orders o ON o.id = r.order_id
			JOIN purchasing.receipt_lines rl ON rl.receipt_id = r.id
			JOIN purchasing.order_lines l ON l.order_id = rl.order_id AND l.line = rl.line
			WHERE r.id = ANY($1::uuid[])`, in.ReceiptIDs, in.SupplierID, pr.SiteID).
			Scan(&found, &foreign, &invoiced, &subtotal, &tax); err != nil {
			return err
		}
		switch {
		case found != len(in.ReceiptIDs) || foreign > 0:
			return bad("Recepción inválida", "Las recepciones son de este proveedor y de esta sede")
		case invoiced > 0:
			return conflict("Alguna recepción ya está legalizada", "")
		case math.Abs(round2(subtotal+tax)-in.Total) > 0.005:
			return conflict("La factura no cuadra con lo recibido",
				fmt.Sprintf("Lo recibido a los precios de la orden suma %.2f; la factura dice %.2f. Pide la nota crédito o débito al proveedor", round2(subtotal+tax), in.Total))
		}
		due := issued.AddDate(0, 0, terms).Format(time.DateOnly)
		_, err := tx.Exec(ctx, `INSERT INTO purchasing.invoices (id, supplier_id, site_id, number, cufe, issued_on, due_on, subtotal, tax,
				recorded_by, recorded_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
			id, in.SupplierID, pr.SiteID, in.Number, in.CUFE, in.IssuedOn, due, subtotal, tax, pr.UserID, s.now())
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return conflict("Esa factura de ese proveedor ya está registrada", "")
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE purchasing.receipts SET invoice_id = $1 WHERE id = ANY($2::uuid[])`, id, in.ReceiptIDs); err != nil {
			return err
		}
		return record(ctx, tx, "purchasing.invoice", "supplier_invoice", id)
	})
	if err != nil {
		return Invoice{}, err
	}
	list, err := s.invoices(ctx, s.db, `i.id = $2`, id)
	if err != nil || len(list) == 0 {
		return Invoice{}, err
	}
	return list[0], nil
}

type PaymentInput struct {
	Amount    float64 `json:"amount"`
	PaidOn    string  `json:"paid_on"`
	Reference string  `json:"reference"`
}

// Pay registra un pago a una factura de la sede; no supera el saldo.
func (s *Service) Pay(ctx context.Context, id string, in PaymentInput) (Invoice, error) {
	in.Reference = strings.TrimSpace(in.Reference)
	switch {
	case !httpx.ValidUUID(id):
		return Invoice{}, errNotFound
	case in.Amount <= 0 || in.Amount*100 != math.Trunc(in.Amount*100):
		return Invoice{}, bad("Valor inválido", "Mayor que cero, con centavos a lo sumo")
	case !textBetween(in.Reference, 3, 60):
		return Invoice{}, bad("Escribe la referencia del pago", "Transferencia, cheque o comprobante de egreso")
	}
	if _, err := time.Parse(time.DateOnly, in.PaidOn); err != nil || in.PaidOn > s.now().In(bogota).Format(time.DateOnly) {
		return Invoice{}, bad("Fecha de pago inválida", "AAAA-MM-DD, no futura")
	}
	pr := principal(ctx)
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var total, paid float64
		var issued string
		err := tx.QueryRow(ctx, `SELECT total, to_char(issued_on, 'YYYY-MM-DD'),
				coalesce((SELECT sum(amount) FROM purchasing.payments p WHERE p.invoice_id = i.id), 0)
			FROM purchasing.invoices i WHERE i.id = $1 AND i.site_id = $2 FOR UPDATE`, id, pr.SiteID).Scan(&total, &issued, &paid)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		if in.PaidOn < issued {
			return bad("El pago es anterior a la factura", "")
		}
		if in.Amount > round2(total-paid)+0.005 {
			return conflict("Es más que el saldo", fmt.Sprintf("El saldo es %.2f", round2(total-paid)))
		}
		if _, err := tx.Exec(ctx, `INSERT INTO purchasing.payments (id, invoice_id, amount, paid_on, reference, recorded_by, recorded_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`, newID(), id, in.Amount, in.PaidOn, in.Reference, pr.UserID, s.now()); err != nil {
			return err
		}
		return record(ctx, tx, "purchasing.payment", "supplier_invoice", id)
	})
	if err != nil {
		return Invoice{}, err
	}
	list, err := s.invoices(ctx, s.db, `i.id = $2`, id)
	if err != nil || len(list) == 0 {
		return Invoice{}, err
	}
	return list[0], nil
}

// Aging es la cartera por pagar por edades, por proveedor.
type Aging struct {
	Supplier Supplier `json:"supplier"`
	Current  float64  `json:"current"`
	Days30   float64  `json:"days_1_30"`
	Days60   float64  `json:"days_31_60"`
	Days90   float64  `json:"days_61_90"`
	Over90   float64  `json:"over_90"`
	Total    float64  `json:"total"`
}

// Payables devuelve lo que se debe a cada proveedor de la sede por edades de
// vencimiento.
func (s *Service) Payables(ctx context.Context) ([]Aging, error) {
	list, err := s.invoices(ctx, s.db, `i.site_id = $2`, principal(ctx).SiteID)
	if err != nil {
		return nil, err
	}
	by := map[string]*Aging{}
	order := []string{}
	for _, x := range list {
		if x.Balance <= 0 {
			continue
		}
		a, ok := by[x.Supplier.ID]
		if !ok {
			a = &Aging{Supplier: x.Supplier}
			by[x.Supplier.ID] = a
			order = append(order, x.Supplier.ID)
		}
		switch d := x.DaysLate; {
		case d == 0:
			a.Current += x.Balance
		case d <= 30:
			a.Days30 += x.Balance
		case d <= 60:
			a.Days60 += x.Balance
		case d <= 90:
			a.Days90 += x.Balance
		default:
			a.Over90 += x.Balance
		}
		a.Total += x.Balance
	}
	out := make([]Aging, 0, len(order))
	for _, id := range order {
		a := by[id]
		a.Current, a.Days30, a.Days60, a.Days90, a.Over90, a.Total = round2(a.Current), round2(a.Days30), round2(a.Days60),
			round2(a.Days90), round2(a.Over90), round2(a.Total)
		out = append(out, *a)
	}
	return out, nil
}
