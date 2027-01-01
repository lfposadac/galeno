// Package pharmacy dispensa las fórmulas médicas desde la farmacia de la
// sede: por línea y por lote (primero el que vence antes, o el lote leído del
// empaque), con entregas parciales cuyo pendiente vence a las 48 horas de la
// reclamación (Resolución 1604 de 2013), medicamentos de control especial
// con su recetario oficial (Resolución 1478 de 2006) y devoluciones que
// vuelven al mismo lote. Las salidas y devoluciones pasan por inventario.
package pharmacy

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"
	_ "time/tzdata" // la hora de Colombia, aunque el sistema no tenga la base de zonas
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lfposadac/galeno/internal/modules/access"
	"github.com/lfposadac/galeno/internal/modules/inventory"
	"github.com/lfposadac/galeno/internal/modules/records"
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

const (
	// PendingWindow es el plazo para entregar lo pendiente desde que el
	// paciente reclamó (Resolución 1604 de 2013, artículo 1).
	PendingWindow = 48 * time.Hour
	// ControlledDays es cuánto después de la fecha de la fórmula se puede
	// dispensar un medicamento de control especial (Resolución 1478 de 2006,
	// artículo 97, numeral 1, literal m).
	ControlledDays = 15
	queueDays      = 30
)

// Records da las fórmulas (módulo de historia clínica).
type Records interface {
	PrescriptionAt(ctx context.Context, id string) (records.Prescription, string, error)
	SitePrescriptions(ctx context.Context, siteID string, since time.Time, today string) ([]records.Prescription, error)
}

// Checker dice si alguien tiene un permiso en la sede (módulo de acceso).
type Checker interface {
	Can(ctx context.Context, userID, siteID string, p access.Permission) (bool, error)
}

type Service struct {
	db      *pgxpool.Pool
	records Records
	access  Checker
	now     func() time.Time
}

func NewService(db *pgxpool.Pool, r Records, a Checker, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{db: db, records: r, access: a, now: now}
}

var (
	errNotFound = httpx.Errf(http.StatusNotFound, "No encontrado", "")
	controlRe   = regexp.MustCompile(`^[A-Z0-9/.-]{3,30}$`)
	lotRe       = regexp.MustCompile(`^[A-Z0-9/.-]{1,30}$`)
)

func bad(title, detail string) error { return httpx.Errf(http.StatusBadRequest, title, detail) }

func conflict(title, detail string) error { return httpx.Errf(http.StatusConflict, title, detail) }

func principal(ctx context.Context) httpx.Principal {
	pr, _ := httpx.PrincipalFrom(ctx)
	return pr
}

func record(ctx context.Context, tx pgx.Tx, action, resourceType, resourceID, patientID string) error {
	pr := principal(ctx)
	return audit.Record(ctx, tx, audit.Event{ActorID: pr.UserID, Action: action, ResourceType: resourceType,
		ResourceID: resourceID, PatientID: patientID, SiteID: pr.SiteID, RequestID: httpx.RequestID(ctx)})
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

func whole(v float64) bool { return v >= 0 && v <= 9999 && v == float64(int(v)) }

func (s *Service) today() string { return s.now().In(bogota).Format(time.DateOnly) }

// prescription trae la fórmula si es de la sede de quien la pide. Una de
// otra sede es «no encontrada»: farmacia no ve fórmulas ajenas.
func (s *Service) prescription(ctx context.Context, id string) (records.Prescription, error) {
	if !httpx.ValidUUID(id) {
		return records.Prescription{}, errNotFound
	}
	p, site, err := s.records.PrescriptionAt(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && site != principal(ctx).SiteID) {
		return records.Prescription{}, errNotFound
	}
	return p, err
}

// ---------- estado de una fórmula ----------

// LineStatus es cómo va una línea de la fórmula.
type LineStatus struct {
	records.Item
	Dispensed    float64    `json:"dispensed"`
	Returned     float64    `json:"returned"`
	Pending      float64    `json:"pending"`
	PendingSince *time.Time `json:"pending_since"`
	DueAt        *time.Time `json:"due_at"`
	Overdue      bool       `json:"overdue"`
	// Con una bodega elegida: cuánto hay sin vencer y si es de control especial.
	Available  *float64 `json:"available"`
	Controlled bool     `json:"controlled"`
}

// DispensedLine es lo que salió de un lote para una línea.
type DispensedLine struct {
	ID           string  `json:"id"`
	Line         int     `json:"line"`
	LotNumber    *string `json:"lot_number"`
	ExpiresOn    *string `json:"expires_on"`
	Quantity     float64 `json:"quantity"`
	UnitCost     float64 `json:"unit_cost"`
	TotalCost    float64 `json:"total_cost"`
	Returned     float64 `json:"returned"`
	PendingAfter float64 `json:"pending_after"`
	lotID        *string
}

// Dispensation es una entrega.
type Dispensation struct {
	ID              string          `json:"id"`
	Warehouse       string          `json:"warehouse"`
	ReceivedBy      string          `json:"received_by"`
	ControlDocument *string         `json:"control_document"`
	DispensedBy     string          `json:"dispensed_by"`
	DispensedAt     time.Time       `json:"dispensed_at"`
	Lines           []DispensedLine `json:"lines"`
	warehouseID     string
}

// Dispensing es la fórmula con lo entregado, lo pendiente y las entregas.
type Dispensing struct {
	Prescription  records.Prescription `json:"prescription"`
	Expired       bool                 `json:"expired"`
	Complete      bool                 `json:"complete"`
	Lines         []LineStatus         `json:"lines"`
	Dispensations []Dispensation       `json:"dispensations"`
}

// Get devuelve la fórmula para dispensarla. Con warehouseID dice además
// cuánto hay de cada línea en esa farmacia. La lectura queda en la bitácora.
func (s *Service) Get(ctx context.Context, id, warehouseID string) (Dispensing, error) {
	p, err := s.prescription(ctx, id)
	if err != nil {
		return Dispensing{}, err
	}
	var out Dispensing
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if warehouseID != "" {
			if err := inventory.DispensingWarehouse(ctx, tx, warehouseID, principal(ctx).SiteID); err != nil {
				return err
			}
		}
		var err error
		out, err = s.state(ctx, tx, p, warehouseID)
		if err != nil {
			return err
		}
		return record(ctx, tx, "pharmacy.read", "prescription", p.ID, p.PatientID)
	})
	return out, err
}

func (s *Service) state(ctx context.Context, tx pgx.Tx, p records.Prescription, warehouseID string) (Dispensing, error) {
	now := s.now()
	today := now.In(bogota).Format(time.DateOnly)
	out := Dispensing{Prescription: p, Expired: p.ValidUntil < today, Dispensations: []Dispensation{}}
	rows, err := tx.Query(ctx, `SELECT d.id, d.warehouse_id, d.received_by, d.control_document, u.full_name, d.dispensed_at
		FROM pharmacy.dispensations d JOIN identity.users u ON u.id = d.dispensed_by
		WHERE d.prescription_id = $1 ORDER BY d.dispensed_at, d.id`, p.ID)
	if err != nil {
		return out, err
	}
	out.Dispensations, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Dispensation, error) {
		var d Dispensation
		err := r.Scan(&d.ID, &d.warehouseID, &d.ReceivedBy, &d.ControlDocument, &d.DispensedBy, &d.DispensedAt)
		d.Lines = []DispensedLine{}
		return d, err
	})
	if err != nil {
		return out, err
	}
	byID := map[string]*Dispensation{}
	whs := []string{}
	for i := range out.Dispensations {
		byID[out.Dispensations[i].ID] = &out.Dispensations[i]
		whs = append(whs, out.Dispensations[i].warehouseID)
	}
	rows, err = tx.Query(ctx, `SELECT l.dispensation_id, l.id, l.line, l.lot_id, l.quantity, l.unit_cost, l.total_cost, l.pending_after,
			coalesce((SELECT sum(r.quantity) FROM pharmacy.returns r WHERE r.line_id = l.id), 0)
		FROM pharmacy.dispensation_lines l WHERE l.prescription_id = $1 ORDER BY l.line, l.pending_after DESC, l.id`, p.ID)
	if err != nil {
		return out, err
	}
	type row struct {
		dispensation string
		DispensedLine
	}
	lines, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
		var x row
		err := r.Scan(&x.dispensation, &x.ID, &x.Line, &x.lotID, &x.Quantity, &x.UnitCost, &x.TotalCost, &x.PendingAfter, &x.Returned)
		return x, err
	})
	if err != nil {
		return out, err
	}
	lots := []string{}
	for _, x := range lines {
		if x.lotID != nil {
			lots = append(lots, *x.lotID)
		}
	}
	labels, names, err := inventory.Labels(ctx, tx, lots, whs)
	if err != nil {
		return out, err
	}
	dispensed := map[int]float64{}
	returned := map[int]float64{}
	since := map[int]time.Time{}
	for _, x := range lines {
		d := byID[x.dispensation]
		if x.lotID != nil {
			l := labels[*x.lotID]
			x.LotNumber, x.ExpiresOn = &l.Number, &l.ExpiresOn
		}
		d.Lines = append(d.Lines, x.DispensedLine)
		dispensed[x.Line] += x.Quantity
		returned[x.Line] += x.Returned
		if x.PendingAfter > 0 {
			if t, ok := since[x.Line]; !ok || d.DispensedAt.Before(t) {
				since[x.Line] = d.DispensedAt
			}
		}
	}
	for i := range out.Dispensations {
		out.Dispensations[i].Warehouse = names[out.Dispensations[i].warehouseID]
	}
	out.Complete = true
	for _, it := range p.Items {
		ls := LineStatus{Item: it, Dispensed: dispensed[it.Line], Returned: returned[it.Line]}
		ls.Pending = float64(it.TotalUnits) - ls.Dispensed
		if ls.Pending > 0 {
			out.Complete = false
			if t, ok := since[it.Line]; ok {
				due := t.Add(PendingWindow)
				ls.PendingSince, ls.DueAt, ls.Overdue = &t, &due, now.After(due)
			}
		}
		if warehouseID != "" {
			avail, controlled, err := inventory.Available(ctx, tx, today, warehouseID, it.MedicationCode)
			if err != nil {
				return out, err
			}
			ls.Available, ls.Controlled = &avail, controlled
		}
		out.Lines = append(out.Lines, ls)
	}
	return out, nil
}

// ---------- dispensar ----------

// DispenseLine es lo que se entrega de una línea. Cantidad cero deja
// constancia de que el paciente reclamó y no había. LotNumber es opcional:
// el lote leído del empaque; sin él sale primero el que vence antes.
type DispenseLine struct {
	Line      int     `json:"line"`
	Quantity  float64 `json:"quantity"`
	LotNumber *string `json:"lot_number"`
}

type DispenseInput struct {
	WarehouseID     string         `json:"warehouse_id"`
	ReceivedBy      string         `json:"received_by"`
	ControlDocument *string        `json:"control_document"`
	Lines           []DispenseLine `json:"lines"`
}

func (in *DispenseInput) validate() error {
	in.ReceivedBy = strings.Join(strings.Fields(in.ReceivedBy), " ")
	if !textBetween(in.ReceivedBy, 3, 120) {
		return bad("Escribe quién recibe", "El paciente o quien reclama por él, de 3 a 120 caracteres")
	}
	if in.ControlDocument != nil {
		v := strings.ToUpper(strings.TrimSpace(*in.ControlDocument))
		if v == "" {
			in.ControlDocument = nil
		} else if !controlRe.MatchString(v) {
			return bad("Número de recetario inválido", "De 3 a 30 letras, números, puntos, barras o guiones")
		} else {
			in.ControlDocument = &v
		}
	}
	if len(in.Lines) == 0 || len(in.Lines) > 20 {
		return bad("Elige qué entregas", "De 1 a 20 líneas")
	}
	seen := map[int]bool{}
	for i, l := range in.Lines {
		if seen[l.Line] {
			return bad("Línea repetida", fmt.Sprintf("La línea %d está dos veces", l.Line))
		}
		seen[l.Line] = true
		if !whole(l.Quantity) {
			return bad("Cantidad inválida", "Unidades enteras, de 0 a 9999")
		}
		if l.LotNumber != nil {
			v := strings.ToUpper(strings.TrimSpace(*l.LotNumber))
			switch {
			case v == "":
				in.Lines[i].LotNumber = nil
			case !lotRe.MatchString(v):
				return bad("Lote inválido", "")
			default:
				in.Lines[i].LotNumber = &v
			}
		}
	}
	return nil
}

func lockPrescription(ctx context.Context, tx pgx.Tx, id string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('pharmacy:' || $1, 0))`, id)
	return err
}

// Dispense entrega lo que hay de una fórmula vigente de la sede.
func (s *Service) Dispense(ctx context.Context, id string, in DispenseInput) (Dispensing, error) {
	if err := in.validate(); err != nil {
		return Dispensing{}, err
	}
	p, err := s.prescription(ctx, id)
	if err != nil {
		return Dispensing{}, err
	}
	if p.Cancellation != nil {
		return Dispensing{}, conflict("La fórmula está anulada", p.Cancellation.Reason)
	}
	now := s.now()
	today := now.In(bogota).Format(time.DateOnly)
	if p.ValidUntil < today {
		return Dispensing{}, conflict("La fórmula venció", "Estuvo vigente hasta el "+p.ValidUntil+"; el paciente necesita una nueva")
	}
	pr := principal(ctx)
	items := map[int]records.Item{}
	for _, it := range p.Items {
		items[it.Line] = it
	}
	var out Dispensing
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := lockPrescription(ctx, tx, p.ID); err != nil {
			return err
		}
		if err := inventory.DispensingWarehouse(ctx, tx, in.WarehouseID, pr.SiteID); err != nil {
			return err
		}
		done := map[int]float64{}
		rows, err := tx.Query(ctx, `SELECT line, sum(quantity) FROM pharmacy.dispensation_lines WHERE prescription_id = $1 GROUP BY line`, p.ID)
		if err != nil {
			return err
		}
		for rows.Next() {
			var line int
			var q float64
			if err := rows.Scan(&line, &q); err != nil {
				rows.Close()
				return err
			}
			done[line] = q
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		dispID := newID()
		if _, err := tx.Exec(ctx, `INSERT INTO pharmacy.dispensations (id, prescription_id, patient_id, site_id, warehouse_id, received_by,
				control_document, dispensed_by, dispensed_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
			dispID, p.ID, p.PatientID, pr.SiteID, in.WarehouseID, in.ReceivedBy, in.ControlDocument, pr.UserID, now); err != nil {
			return err
		}
		anyControlled := false
		for _, l := range in.Lines {
			it, ok := items[l.Line]
			if !ok {
				return bad("Línea inválida", fmt.Sprintf("La fórmula no tiene línea %d", l.Line))
			}
			pending := float64(it.TotalUnits) - done[l.Line]
			if pending <= 0 {
				return conflict("Esa línea ya se entregó completa", it.DCI)
			}
			if l.Quantity > pending {
				return conflict("Es más de lo pendiente", fmt.Sprintf("%s: quedan %g", it.DCI, pending))
			}
			_, controlled, err := inventory.Available(ctx, tx, today, in.WarehouseID, it.MedicationCode)
			if err != nil {
				return err
			}
			if controlled {
				anyControlled = true
			}
			if l.Quantity == 0 {
				if _, err := tx.Exec(ctx, `INSERT INTO pharmacy.dispensation_lines (id, dispensation_id, prescription_id, line, quantity,
						unit_cost, pending_after) VALUES ($1, $2, $3, $4, 0, 0, $5)`, newID(), dispID, p.ID, l.Line, pending); err != nil {
					return err
				}
				continue
			}
			lot := ""
			if l.LotNumber != nil {
				lot = *l.LotNumber
			}
			allocs, err := inventory.Allocate(ctx, tx, today, in.WarehouseID, it.MedicationCode, l.Quantity, lot)
			if err != nil {
				return err
			}
			left := pending
			for _, a := range allocs {
				anyControlled = anyControlled || a.Controlled
				cost, err := inventory.Issue(ctx, tx, now, in.WarehouseID, a.LotID, a.Quantity, "dispensation", dispID)
				if err != nil {
					return err
				}
				left -= a.Quantity
				if _, err := tx.Exec(ctx, `INSERT INTO pharmacy.dispensation_lines (id, dispensation_id, prescription_id, line, item_id, lot_id,
						quantity, unit_cost, pending_after) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
					newID(), dispID, p.ID, l.Line, a.ItemID, a.LotID, a.Quantity, cost, left); err != nil {
					return err
				}
			}
		}
		if anyControlled {
			if err := s.controlled(ctx, p, in, now); err != nil {
				return err
			}
		}
		if err := record(ctx, tx, "pharmacy.dispense", "dispensation", dispID, p.PatientID); err != nil {
			return err
		}
		out, err = s.state(ctx, tx, p, in.WarehouseID)
		return err
	})
	return out, err
}

// controlled aplica las reglas de los medicamentos de control especial:
// permiso propio, número del recetario oficial y no más de 15 días desde la
// fecha de la fórmula.
func (s *Service) controlled(ctx context.Context, p records.Prescription, in DispenseInput, now time.Time) error {
	pr := principal(ctx)
	ok, err := s.access.Can(ctx, pr.UserID, pr.SiteID, access.ControlledDrugs)
	if err != nil {
		return err
	}
	if !ok {
		return httpx.Errf(http.StatusForbidden, "Sin permiso para medicamentos de control especial",
			"Los dispensa el químico farmacéutico o el regente con ese permiso")
	}
	if in.ControlDocument == nil {
		return bad("Falta el número del recetario oficial",
			"Un medicamento de control especial se dispensa con el recetario oficial o la fórmula que exige la Resolución 1478 de 2006")
	}
	issued := p.CreatedAt.In(bogota)
	y, m, d := issued.Date()
	limit := time.Date(y, m, d+ControlledDays, 0, 0, 0, 0, bogota).Format(time.DateOnly)
	if now.In(bogota).Format(time.DateOnly) > limit {
		return conflict("La fórmula de control especial pasó de 15 días",
			"Se podía dispensar hasta el "+limit+"; el paciente necesita una nueva")
	}
	return nil
}

// ---------- devoluciones ----------

type ReturnLine struct {
	LineID   string  `json:"line_id"`
	Quantity float64 `json:"quantity"`
}

type ReturnInput struct {
	Reason string       `json:"reason"`
	Lines  []ReturnLine `json:"lines"`
}

// Return recibe lo que el paciente no usó: vuelve al mismo lote y bodega, al
// costo con que salió. No reabre el pendiente de la fórmula.
func (s *Service) Return(ctx context.Context, dispensationID string, in ReturnInput) (Dispensing, error) {
	in.Reason = strings.TrimSpace(in.Reason)
	if !textBetween(in.Reason, 10, 500) {
		return Dispensing{}, bad("Escribe el motivo de la devolución", "De 10 a 500 caracteres")
	}
	if len(in.Lines) == 0 || len(in.Lines) > 20 {
		return Dispensing{}, bad("Elige qué se devuelve", "De 1 a 20 líneas")
	}
	seen := map[string]bool{}
	for _, l := range in.Lines {
		if !httpx.ValidUUID(l.LineID) || seen[l.LineID] {
			return Dispensing{}, bad("Línea inválida", "")
		}
		seen[l.LineID] = true
		if !whole(l.Quantity) || l.Quantity == 0 {
			return Dispensing{}, bad("Cantidad inválida", "Unidades enteras, de 1 a 9999")
		}
	}
	if !httpx.ValidUUID(dispensationID) {
		return Dispensing{}, errNotFound
	}
	pr := principal(ctx)
	var prescriptionID, warehouseID string
	err := s.db.QueryRow(ctx, `SELECT prescription_id, warehouse_id FROM pharmacy.dispensations WHERE id = $1 AND site_id = $2`,
		dispensationID, pr.SiteID).Scan(&prescriptionID, &warehouseID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Dispensing{}, errNotFound
	}
	if err != nil {
		return Dispensing{}, err
	}
	p, err := s.prescription(ctx, prescriptionID)
	if err != nil {
		return Dispensing{}, err
	}
	now := s.now()
	today := now.In(bogota).Format(time.DateOnly)
	var out Dispensing
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := lockPrescription(ctx, tx, p.ID); err != nil {
			return err
		}
		for _, l := range in.Lines {
			var lot *string
			var qty, cost, back float64
			err := tx.QueryRow(ctx, `SELECT lot_id, quantity, unit_cost,
					coalesce((SELECT sum(r.quantity) FROM pharmacy.returns r WHERE r.line_id = l.id), 0)
				FROM pharmacy.dispensation_lines l WHERE l.id = $1 AND l.dispensation_id = $2`, l.LineID, dispensationID).Scan(&lot, &qty, &cost, &back)
			if errors.Is(err, pgx.ErrNoRows) || (err == nil && lot == nil) {
				return bad("Línea inválida", "No es una entrega de esta dispensación")
			}
			if err != nil {
				return err
			}
			if l.Quantity > qty-back {
				return conflict("Es más de lo entregado", fmt.Sprintf("Se pueden devolver %g", qty-back))
			}
			retID := newID()
			if err := inventory.Return(ctx, tx, now, today, warehouseID, *lot, l.Quantity, cost, "dispensation", dispensationID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO pharmacy.returns (id, line_id, quantity, reason, returned_by, returned_at)
				VALUES ($1, $2, $3, $4, $5, $6)`, retID, l.LineID, l.Quantity, in.Reason, pr.UserID, now); err != nil {
				return err
			}
		}
		if err := record(ctx, tx, "pharmacy.return", "dispensation", dispensationID, p.PatientID); err != nil {
			return err
		}
		out, err = s.state(ctx, tx, p, "")
		return err
	})
	return out, err
}

// Pharmacies son las farmacias activas de la sede, desde donde se dispensa.
func (s *Service) Pharmacies(ctx context.Context) ([]inventory.Warehouse, error) {
	return inventory.Pharmacies(ctx, s.db, principal(ctx).SiteID)
}

// ---------- cola ----------

// QueueRow es una fórmula de la sede con algo por entregar.
type QueueRow struct {
	PrescriptionID  string     `json:"prescription_id"`
	PatientName     string     `json:"patient_name"`
	PatientDocument string     `json:"patient_document"`
	PrescriberName  string     `json:"prescriber_name"`
	CreatedAt       time.Time  `json:"created_at"`
	ValidUntil      string     `json:"valid_until"`
	Lines           int        `json:"lines"`
	PendingUnits    float64    `json:"pending_units"`
	Started         bool       `json:"started"`
	DueAt           *time.Time `json:"due_at"`
	Overdue         bool       `json:"overdue"`
}

// Queue devuelve las fórmulas vigentes de la sede de los últimos 30 días con
// algo por entregar: primero los pendientes vencidos, luego los que vencen
// antes y al final las que nadie ha reclamado.
func (s *Service) Queue(ctx context.Context) ([]QueueRow, error) {
	pr := principal(ctx)
	now := s.now()
	list, err := s.records.SitePrescriptions(ctx, pr.SiteID, now.Add(-queueDays*24*time.Hour), s.today())
	if err != nil {
		return nil, err
	}
	out := []QueueRow{}
	if len(list) == 0 {
		return out, nil
	}
	ids := make([]string, 0, len(list))
	for _, p := range list {
		ids = append(ids, p.ID)
	}
	type agg struct {
		qty   map[int]float64
		since map[int]time.Time
	}
	by := map[string]*agg{}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT l.prescription_id, l.line, l.quantity, l.pending_after, d.dispensed_at
			FROM pharmacy.dispensation_lines l JOIN pharmacy.dispensations d ON d.id = l.dispensation_id
			WHERE l.prescription_id = ANY($1::uuid[])`, ids)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var pid string
			var line int
			var q, after float64
			var at time.Time
			if err := rows.Scan(&pid, &line, &q, &after, &at); err != nil {
				return err
			}
			a := by[pid]
			if a == nil {
				a = &agg{qty: map[int]float64{}, since: map[int]time.Time{}}
				by[pid] = a
			}
			a.qty[line] += q
			if t, ok := a.since[line]; after > 0 && (!ok || at.Before(t)) {
				a.since[line] = at
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows.Close()
		return record(ctx, tx, "pharmacy.queue", "site", pr.SiteID, "")
	})
	if err != nil {
		return nil, err
	}
	for _, p := range list {
		row := QueueRow{PrescriptionID: p.ID, PatientName: p.PatientName, PatientDocument: p.PatientDocument,
			PrescriberName: p.PrescriberName, CreatedAt: p.CreatedAt, ValidUntil: p.ValidUntil, Lines: len(p.Items)}
		a := by[p.ID]
		row.Started = a != nil
		for _, it := range p.Items {
			var done float64
			if a != nil {
				done = a.qty[it.Line]
			}
			pending := float64(it.TotalUnits) - done
			if pending <= 0 {
				continue
			}
			row.PendingUnits += pending
			if a != nil {
				if t, ok := a.since[it.Line]; ok {
					due := t.Add(PendingWindow)
					if row.DueAt == nil || due.Before(*row.DueAt) {
						row.DueAt = &due
					}
				}
			}
		}
		if row.PendingUnits == 0 {
			continue
		}
		row.Overdue = row.DueAt != nil && now.After(*row.DueAt)
		out = append(out, row)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if (a.DueAt != nil) != (b.DueAt != nil) {
			return a.DueAt != nil
		}
		if a.DueAt != nil && !a.DueAt.Equal(*b.DueAt) {
			return a.DueAt.Before(*b.DueAt)
		}
		return a.CreatedAt.Before(b.CreatedAt)
	})
	return out, nil
}

// LotUse es a quién llegó parte de un lote.
type LotUse struct {
	PatientID string    `json:"patient_id"`
	Quantity  float64   `json:"quantity"`
	At        time.Time `json:"at"`
	Reference string    `json:"reference"`
}

// LotRecipients dice a qué pacientes de la sede se les dispensó un lote (lo
// entregado menos lo devuelto), para un retiro del mercado.
func LotRecipients(ctx context.Context, q inventory.Querier, siteID, lotID string) ([]LotUse, error) {
	rows, err := q.Query(ctx, `SELECT d.patient_id, sum(l.quantity - coalesce(r.q, 0)), min(d.dispensed_at), d.prescription_id::text
		FROM pharmacy.dispensation_lines l JOIN pharmacy.dispensations d ON d.id = l.dispensation_id
		LEFT JOIN LATERAL (SELECT sum(x.quantity) AS q FROM pharmacy.returns x WHERE x.line_id = l.id) r ON true
		WHERE l.lot_id = $1 AND d.site_id = $2
		GROUP BY d.patient_id, d.prescription_id HAVING sum(l.quantity - coalesce(r.q, 0)) > 0
		ORDER BY min(d.dispensed_at)`, lotID, siteID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[LotUse])
}
