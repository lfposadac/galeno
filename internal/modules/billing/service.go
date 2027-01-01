// Package billing lleva la cuenta del paciente por atención: cargos de
// servicios (con el precio que da el contrato vigente del pagador o el
// manual para particulares) e insumos quirúrgicos, anulación con motivo y
// facturas parciales y final con la cuota moderadora o el copago de la
// Circular Externa 48 de 2025 (topes por evento y por año). La emisión
// electrónica (FEV con RIPS) es una etapa aparte.
package billing

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"
	_ "time/tzdata" // la hora de Colombia, aunque el sistema no tenga la base de zonas
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lfposadac/galeno/internal/modules/contracts"
	"github.com/lfposadac/galeno/internal/modules/coverage"
	"github.com/lfposadac/galeno/internal/modules/encounters"
	"github.com/lfposadac/galeno/internal/modules/patients"
	"github.com/lfposadac/galeno/internal/modules/surgery"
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

// Encounters busca la atención por número de ingreso.
type Encounters interface {
	AdmissionAt(ctx context.Context, number string) (encounters.Admission, error)
}

// Coverage da la afiliación del paciente en una fecha.
type Coverage interface {
	On(ctx context.Context, patientID string, day time.Time) (coverage.Affiliation, bool, error)
}

// Patients da nombre y documento (módulo de pacientes).
type Patients interface {
	Summaries(ctx context.Context, ids []string) (map[string]patients.Summary, error)
}

// Payers da los pagadores (módulo de aseguramiento).
type Payers interface {
	Payers(ctx context.Context) ([]coverage.Payer, error)
}

// Supplies da los insumos quirúrgicos de la atención.
type Supplies interface {
	Charges(ctx context.Context, encounterID string) ([]surgery.Charge, error)
}

type Service struct {
	db         *pgxpool.Pool
	encounters Encounters
	coverage   Coverage
	payers     Payers
	patients   Patients
	supplies   Supplies
	now        func() time.Time
}

// Coverage y Payers los da el mismo servicio de aseguramiento.
type CoverageService interface {
	Coverage
	Payers
}

func NewService(db *pgxpool.Pool, e Encounters, c CoverageService, p Patients, s Supplies, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{db: db, encounters: e, coverage: c, payers: c, patients: p, supplies: s, now: now}
}

// names completa paciente, pagador y contrato de las cuentas.
func (s *Service) names(ctx context.Context, q querier, list []Account) error {
	if len(list) == 0 {
		return nil
	}
	pids, cids := []string{}, []string{}
	for _, a := range list {
		pids = append(pids, a.PatientID)
		if a.ContractID != nil {
			cids = append(cids, *a.ContractID)
		}
	}
	people, err := s.patients.Summaries(ctx, pids)
	if err != nil {
		return err
	}
	payers, err := s.payers.Payers(ctx)
	if err != nil {
		return err
	}
	pn := map[string]string{}
	for _, p := range payers {
		pn[p.ID] = p.Name
	}
	numbers, err := contracts.Numbers(ctx, q, cids)
	if err != nil {
		return err
	}
	for i := range list {
		a := &list[i]
		a.PatientName = people[a.PatientID].FullName
		if a.PayerID != nil {
			n := pn[*a.PayerID]
			a.PayerName = &n
		}
		if a.ContractID != nil {
			n := numbers[*a.ContractID]
			a.ContractNumber = &n
		}
	}
	return nil
}

var errNotFound = httpx.Errf(http.StatusNotFound, "No encontrado", "")

func bad(title, detail string) error      { return httpx.Errf(http.StatusBadRequest, title, detail) }
func conflict(title, detail string) error { return httpx.Errf(http.StatusConflict, title, detail) }

func principal(ctx context.Context) httpx.Principal {
	pr, _ := httpx.PrincipalFrom(ctx)
	return pr
}

func record(ctx context.Context, tx pgx.Tx, action, id, patientID string) error {
	pr := principal(ctx)
	return audit.Record(ctx, tx, audit.Event{ActorID: pr.UserID, Action: action, ResourceType: "account", ResourceID: id,
		PatientID: patientID, SiteID: pr.SiteID, RequestID: httpx.RequestID(ctx)})
}

func newID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func (s *Service) today() time.Time {
	y, m, d := s.now().In(bogota).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// Regime sale del tipo de usuario del RIPS: 01 a 03 contributivo, 04
// subsidiado; los demás no pagan cuota ni copago por esta vía.
func Regime(userType string) string {
	switch userType {
	case "01", "02", "03":
		return "contributory"
	case "04":
		return "subsidized"
	}
	return ""
}

// Charge es un cargo de la cuenta.
type Charge struct {
	ID          string     `json:"id"`
	Source      string     `json:"source"`
	CUPSCode    *string    `json:"cups_code"`
	ItemID      *string    `json:"item_id"`
	Description string     `json:"description"`
	Quantity    float64    `json:"quantity"`
	UnitPrice   float64    `json:"unit_price"`
	Total       float64    `json:"total"`
	PriceSource string     `json:"price_source"`
	CreatedBy   string     `json:"created_by"`
	CreatedAt   time.Time  `json:"created_at"`
	InvoiceID   *string    `json:"invoice_id"`
	VoidReason  *string    `json:"void_reason"`
	VoidedAt    *time.Time `json:"voided_at"`
}

// Invoice es una factura de la cuenta.
type Invoice struct {
	ID           string    `json:"id"`
	Number       string    `json:"number"`
	Kind         string    `json:"kind"`
	CostSharing  string    `json:"cost_sharing"`
	Exemption    *string   `json:"exemption"`
	Subtotal     float64   `json:"subtotal"`
	PatientShare float64   `json:"patient_share"`
	PayerTotal   float64   `json:"payer_total"`
	IssuedBy     string    `json:"issued_by"`
	IssuedAt     time.Time `json:"issued_at"`
}

// Account es la cuenta de una atención.
type Account struct {
	ID              string    `json:"id"`
	EncounterID     string    `json:"encounter_id"`
	AdmissionNumber string    `json:"admission_number"`
	PatientID       string    `json:"patient_id"`
	PatientName     string    `json:"patient_name"`
	PayerID         *string   `json:"payer_id"`
	PayerName       *string   `json:"payer_name"`
	ContractID      *string   `json:"contract_id"`
	ContractNumber  *string   `json:"contract_number"`
	UserType        *string   `json:"user_type"`
	Regime          *string   `json:"regime"`
	IncomeBand      *int      `json:"income_band"`
	Status          string    `json:"status"`
	OpenedBy        string    `json:"opened_by"`
	OpenedAt        time.Time `json:"opened_at"`
	Pending         float64   `json:"pending"`
	Charges         []Charge  `json:"charges"`
	Invoices        []Invoice `json:"invoices"`
}

const accountCols = `a.id, a.encounter_id, a.admission_number, a.patient_id, '', a.payer_id, NULL::text, a.contract_id, NULL::text,
	a.user_type, a.regime, a.income_band, a.status, u.full_name, a.opened_at,
	coalesce((SELECT sum(total) FROM billing.charges x WHERE x.account_id = a.id AND x.invoice_id IS NULL AND x.voided_at IS NULL), 0)`

const accountFrom = ` FROM billing.accounts a JOIN identity.users u ON u.id = a.opened_by`

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func scanAccounts(rows pgx.Rows) ([]Account, error) {
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Account, error) {
		var a Account
		err := r.Scan(&a.ID, &a.EncounterID, &a.AdmissionNumber, &a.PatientID, &a.PatientName, &a.PayerID, &a.PayerName, &a.ContractID,
			&a.ContractNumber, &a.UserType, &a.Regime, &a.IncomeBand, &a.Status, &a.OpenedBy, &a.OpenedAt, &a.Pending)
		a.Charges, a.Invoices = []Charge{}, []Invoice{}
		return a, err
	})
}

// List devuelve las cuentas de la sede, abiertas o todas (las 200 más recientes).
func (s *Service) List(ctx context.Context, all bool) ([]Account, error) {
	rows, err := s.db.Query(ctx, `SELECT `+accountCols+accountFrom+` WHERE a.site_id = $1 AND ($2 OR a.status = 'open')
		ORDER BY a.opened_at DESC LIMIT 200`, principal(ctx).SiteID, all)
	if err != nil {
		return nil, err
	}
	list, err := scanAccounts(rows)
	if err != nil {
		return nil, err
	}
	return list, s.names(ctx, s.db, list)
}

func (s *Service) load(ctx context.Context, q querier, id string) (Account, error) {
	rows, err := q.Query(ctx, `SELECT `+accountCols+accountFrom+` WHERE a.id = $1 AND a.site_id = $2`, id, principal(ctx).SiteID)
	if err != nil {
		return Account{}, err
	}
	list, err := scanAccounts(rows)
	if err != nil {
		return Account{}, err
	}
	if len(list) == 0 {
		return Account{}, errNotFound
	}
	if err := s.names(ctx, q, list); err != nil {
		return Account{}, err
	}
	a := list[0]
	rows, err = q.Query(ctx, `SELECT x.id, x.source, x.cups_code, x.item_id, x.description, x.quantity, x.unit_price, x.total, x.price_source,
			u.full_name, x.created_at, x.invoice_id, x.void_reason, x.voided_at
		FROM billing.charges x JOIN identity.users u ON u.id = x.created_by WHERE x.account_id = $1 ORDER BY x.seq`, id)
	if err != nil {
		return a, err
	}
	if a.Charges, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Charge]); err != nil {
		return a, err
	}
	rows, err = q.Query(ctx, `SELECT i.id, i.number, i.kind, i.cost_sharing, i.exemption, i.subtotal, i.patient_share, i.payer_total,
			u.full_name, i.issued_at
		FROM billing.invoices i JOIN identity.users u ON u.id = i.issued_by WHERE i.account_id = $1 ORDER BY i.number`, id)
	if err != nil {
		return a, err
	}
	a.Invoices, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Invoice])
	return a, err
}

// Get devuelve la cuenta con sus cargos y facturas. La lectura queda en la bitácora.
func (s *Service) Get(ctx context.Context, id string) (Account, error) {
	if !httpx.ValidUUID(id) {
		return Account{}, errNotFound
	}
	var out Account
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var err error
		if out, err = s.load(ctx, tx, id); err != nil {
			return err
		}
		return record(ctx, tx, "billing.read", id, out.PatientID)
	})
	return out, err
}

// OpenInput abre la cuenta de una atención por su número de ingreso.
type OpenInput struct {
	AdmissionNumber string `json:"admission_number"`
	// Banda de ingreso del cotizante (1 menor a 2 SMLMV, 2 entre 2 y 5, 3
	// mayor a 5): obligatoria en el régimen contributivo.
	IncomeBand *int `json:"income_band"`
}

// Open abre la cuenta con el pagador de la afiliación vigente y su contrato.
func (s *Service) Open(ctx context.Context, in OpenInput) (Account, error) {
	enc, err := s.encounters.AdmissionAt(ctx, strings.TrimSpace(in.AdmissionNumber))
	if err != nil {
		return Account{}, err
	}
	day := s.today()
	aff, ok, err := s.coverage.On(ctx, enc.PatientID, day)
	if err != nil {
		return Account{}, err
	}
	var payerID, contractID, userType, regime *string
	if ok {
		userType = &aff.UserType
		if r := Regime(aff.UserType); r != "" {
			regime = &r
		}
		if aff.Payer != nil {
			payerID = &aff.Payer.ID
		}
	}
	if regime != nil && *regime == "contributory" {
		if in.IncomeBand == nil || *in.IncomeBand < 1 || *in.IncomeBand > 3 {
			return Account{}, bad("Indica la banda de ingreso del cotizante", "1: menos de 2 SMLMV, 2: de 2 a 5, 3: más de 5")
		}
	} else {
		in.IncomeBand = nil
	}
	pr := principal(ctx)
	id := newID()
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if payerID != nil {
			c, err := contracts.Current(ctx, tx, *payerID, day)
			if err != nil {
				return err
			}
			if c == "" {
				return conflict("El pagador no tiene un contrato vigente", "Registra el contrato antes de abrir la cuenta")
			}
			contractID = &c
		}
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM billing.accounts WHERE encounter_id = $1)`, enc.ID).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return conflict("La atención ya tiene cuenta", enc.AdmissionNumber)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO billing.accounts (id, encounter_id, admission_number, patient_id, site_id, payer_id, contract_id,
			user_type, regime, income_band, opened_by, opened_at) VALUES ($1, $2, $12, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
			id, enc.ID, enc.PatientID, pr.SiteID, payerID, contractID, userType, regime, in.IncomeBand, pr.UserID, s.now(), enc.AdmissionNumber); err != nil {
			return err
		}
		return record(ctx, tx, "billing.open", id, enc.PatientID)
	})
	if err != nil {
		return Account{}, err
	}
	return s.Get(ctx, id)
}

// lockOpen bloquea la cuenta abierta de la sede.
func (s *Service) lockOpen(ctx context.Context, tx pgx.Tx, id string) (contractID *string, patientID string, encounterID string, err error) {
	var status string
	err = tx.QueryRow(ctx, `SELECT contract_id, patient_id, encounter_id, status FROM billing.accounts WHERE id = $1 AND site_id = $2 FOR UPDATE`,
		id, principal(ctx).SiteID).Scan(&contractID, &patientID, &encounterID, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, "", "", errNotFound
	}
	if err == nil && status != "open" {
		err = conflict("La cuenta está cerrada", "Ya tiene factura final")
	}
	return contractID, patientID, encounterID, err
}

// ChargeInput carga un servicio (CUPS) a la cuenta.
type ChargeInput struct {
	CUPSCode string  `json:"cups_code"`
	Quantity float64 `json:"quantity"`
}

// AddCharge carga un servicio con el precio que da el contrato (o el manual
// para particulares) en la fecha: el cliente nunca manda el precio.
func (s *Service) AddCharge(ctx context.Context, id string, in ChargeInput) (Account, error) {
	if !httpx.ValidUUID(id) {
		return Account{}, errNotFound
	}
	if in.Quantity <= 0 || in.Quantity > 1000 || math.Trunc(in.Quantity) != in.Quantity {
		return Account{}, bad("Cantidad inválida", "Entera, de 1 a 1.000")
	}
	cups := strings.TrimSpace(in.CUPSCode)
	pr := principal(ctx)
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		contractID, patientID, _, err := s.lockOpen(ctx, tx, id)
		if err != nil {
			return err
		}
		var desc, source string
		var unit float64
		if contractID == nil {
			d, v, err := contracts.PrivatePrice(ctx, tx, cups, s.today())
			if err != nil {
				return err
			}
			desc, source, unit = d, "private", v
		} else {
			q, err := contracts.Price(ctx, tx, *contractID, cups, s.today())
			if err != nil {
				return err
			}
			desc, source = q.Description, q.Source
			if q.Price != nil {
				unit = *q.Price
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO billing.charges (id, account_id, source, cups_code, description, quantity, unit_price,
			price_source, created_by, created_at) VALUES ($1, $2, 'service', $3, $4, $5, $6, $7, $8, $9)`,
			newID(), id, cups, desc, in.Quantity, unit, source, pr.UserID, s.now()); err != nil {
			return err
		}
		return record(ctx, tx, "billing.charge", id, patientID)
	})
	if err != nil {
		return Account{}, err
	}
	return s.Get(ctx, id)
}

// ImportSupplies carga los insumos quirúrgicos de la atención al costo, una
// vez: lo que ya se cargó de un producto no se repite.
func (s *Service) ImportSupplies(ctx context.Context, id string) (Account, error) {
	if !httpx.ValidUUID(id) {
		return Account{}, errNotFound
	}
	pr := principal(ctx)
	added := 0
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		_, patientID, encounterID, err := s.lockOpen(ctx, tx, id)
		if err != nil {
			return err
		}
		list, err := s.supplies.Charges(ctx, encounterID)
		if err != nil {
			return err
		}
		for _, c := range list {
			var already float64
			if err := tx.QueryRow(ctx, `SELECT coalesce(sum(quantity), 0) FROM billing.charges
				WHERE account_id = $1 AND item_id = $2 AND voided_at IS NULL`, id, c.ItemID).Scan(&already); err != nil {
				return err
			}
			qty := c.Quantity - already
			if qty <= 0 {
				continue
			}
			unit := math.Round(c.TotalCost/c.Quantity*100) / 100
			if _, err := tx.Exec(ctx, `INSERT INTO billing.charges (id, account_id, source, item_id, description, quantity, unit_price,
				price_source, created_by, created_at) VALUES ($1, $2, 'supply', $3, $4, $5, $6, 'cost', $7, $8)`,
				newID(), id, c.ItemID, c.Name+" ("+c.Unit+")", qty, unit, pr.UserID, s.now()); err != nil {
				return err
			}
			added++
		}
		if added == 0 {
			return conflict("No hay insumos quirúrgicos nuevos para cargar", "")
		}
		return record(ctx, tx, "billing.charge", id, patientID)
	})
	if err != nil {
		return Account{}, err
	}
	return s.Get(ctx, id)
}

// VoidCharge anula un cargo sin facturar, con motivo.
func (s *Service) VoidCharge(ctx context.Context, chargeID, reason string) (Account, error) {
	reason = strings.TrimSpace(reason)
	if n := utf8.RuneCountInString(reason); n < 10 || n > 500 {
		return Account{}, bad("Escribe por qué se anula el cargo (10 a 500 caracteres)", "")
	}
	if !httpx.ValidUUID(chargeID) {
		return Account{}, errNotFound
	}
	pr := principal(ctx)
	var accountID string
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var invoiced, voided bool
		err := tx.QueryRow(ctx, `SELECT x.account_id, x.invoice_id IS NOT NULL, x.voided_at IS NOT NULL FROM billing.charges x
			JOIN billing.accounts a ON a.id = x.account_id WHERE x.id = $1 AND a.site_id = $2`, chargeID, pr.SiteID).Scan(&accountID, &invoiced, &voided)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		_, patientID, _, err := s.lockOpen(ctx, tx, accountID)
		if err != nil {
			return err
		}
		if invoiced || voided {
			return conflict("El cargo ya está facturado o anulado", "Lo facturado se corrige con nota crédito")
		}
		if _, err := tx.Exec(ctx, `UPDATE billing.charges SET void_reason = $2, voided_by = $3, voided_at = $4 WHERE id = $1`,
			chargeID, reason, pr.UserID, s.now()); err != nil {
			return err
		}
		return record(ctx, tx, "billing.void", accountID, patientID)
	})
	if err != nil {
		return Account{}, err
	}
	return s.Get(ctx, accountID)
}

// InvoiceInput factura lo pendiente de la cuenta.
type InvoiceInput struct {
	Kind string `json:"kind"` // partial | final
	// moderating_fee (cuota moderadora), copay (copago) o none con la
	// exención; en particulares no aplica: el paciente paga todo.
	CostSharing string  `json:"cost_sharing"`
	Exemption   *string `json:"exemption"`
}

// Share calcula lo que paga el paciente según la tabla del año: la cuota
// moderadora fija, o el copago (porcentaje del subtotal con tope por evento
// y lo que quede del tope del año).
func Share(kind string, subtotal, fee, pct, capEvent, capYearLeft float64) float64 {
	var v float64
	switch kind {
	case "moderating_fee":
		v = fee
	case "copay":
		v = math.Min(math.Round(subtotal*pct/100), math.Min(capEvent, math.Max(capYearLeft, 0)))
	}
	return math.Min(v, subtotal)
}

// Issue emite una factura (parcial o final) con los cargos pendientes.
func (s *Service) Issue(ctx context.Context, id string, in InvoiceInput) (Account, error) {
	if in.Kind != "partial" && in.Kind != "final" {
		return Account{}, bad("Tipo de factura inválido", "partial o final")
	}
	if !httpx.ValidUUID(id) {
		return Account{}, errNotFound
	}
	pr := principal(ctx)
	now := s.now()
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		_, patientID, _, err := s.lockOpen(ctx, tx, id)
		if err != nil {
			return err
		}
		var payer *string
		var regime *string
		var band *int
		if err := tx.QueryRow(ctx, `SELECT payer_id, regime, income_band FROM billing.accounts WHERE id = $1`, id).Scan(&payer, &regime, &band); err != nil {
			return err
		}
		var subtotal float64
		var n int
		if err := tx.QueryRow(ctx, `SELECT coalesce(sum(total), 0), count(*) FROM billing.charges
			WHERE account_id = $1 AND invoice_id IS NULL AND voided_at IS NULL`, id).Scan(&subtotal, &n); err != nil {
			return err
		}
		if n == 0 && in.Kind == "partial" {
			return conflict("No hay cargos pendientes por facturar", "")
		}
		var share float64
		var exemption *string
		kind := in.CostSharing
		switch {
		case payer == nil:
			kind, share = "private", subtotal
		case regime == nil:
			kind = "none"
			e := "El tipo de usuario no paga cuota moderadora ni copago"
			exemption = &e
		case kind == "none":
			if in.Exemption == nil || utf8.RuneCountInString(strings.TrimSpace(*in.Exemption)) < 10 || utf8.RuneCountInString(strings.TrimSpace(*in.Exemption)) > 500 {
				return bad("Escribe por qué no se cobra (10 a 500 caracteres)", "Urgencia, evento de interés en salud pública, población exenta…")
			}
			e := strings.TrimSpace(*in.Exemption)
			exemption = &e
		case kind == "moderating_fee" || kind == "copay":
			if kind == "moderating_fee" && *regime == "subsidized" {
				return bad("En el régimen subsidiado no se cobra cuota moderadora", "")
			}
			b := 0
			if band != nil {
				b = *band
			}
			year := now.In(bogota).Year()
			var fee, pct, capEvent, capYear float64
			err := tx.QueryRow(ctx, `SELECT moderating_fee, copay_pct, cap_event, cap_year FROM reference.cost_sharing
				WHERE year = $1 AND regime = $2 AND income_band = $3`, year, *regime, b).Scan(&fee, &pct, &capEvent, &capYear)
			if errors.Is(err, pgx.ErrNoRows) {
				return conflict("No están cargados los montos de cuota moderadora y copago del año", fmt.Sprint(year))
			}
			if err != nil {
				return err
			}
			var used float64
			if err := tx.QueryRow(ctx, `SELECT coalesce(sum(i.patient_share), 0) FROM billing.invoices i JOIN billing.accounts a ON a.id = i.account_id
				WHERE a.patient_id = $1 AND i.cost_sharing = 'copay' AND i.issued_at >= $2`, patientID,
				time.Date(year, 1, 1, 0, 0, 0, 0, bogota)).Scan(&used); err != nil {
				return err
			}
			share = Share(kind, subtotal, fee, pct, capEvent, capYear-used)
		default:
			return bad("Indica si se cobra cuota moderadora, copago o nada", "moderating_fee, copay o none")
		}
		var seq int
		y := now.In(bogota).Format("2006")
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('billing:invoice:' || $1, 0))`, y); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM billing.invoices WHERE number LIKE 'PF-' || $1 || '-%'`, y).Scan(&seq); err != nil {
			return err
		}
		invoiceID := newID()
		if _, err := tx.Exec(ctx, `INSERT INTO billing.invoices (id, account_id, number, kind, cost_sharing, exemption, subtotal, patient_share,
			issued_by, issued_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`, invoiceID, id, fmt.Sprintf("PF-%s-%05d", y, seq+1), in.Kind,
			kind, exemption, subtotal, share, pr.UserID, now); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE billing.charges SET invoice_id = $2 WHERE account_id = $1 AND invoice_id IS NULL AND voided_at IS NULL`,
			id, invoiceID); err != nil {
			return err
		}
		if in.Kind == "final" {
			if _, err := tx.Exec(ctx, `UPDATE billing.accounts SET status = 'closed', closed_at = $2 WHERE id = $1`, id, now); err != nil {
				return err
			}
		}
		return record(ctx, tx, "billing.invoice", id, patientID)
	})
	if err != nil {
		return Account{}, err
	}
	return s.Get(ctx, id)
}

// CostSharing es una fila de la tabla de montos.
type CostSharing struct {
	Year          int     `json:"year"`
	Regime        string  `json:"regime"`
	IncomeBand    int     `json:"income_band"`
	ModeratingFee float64 `json:"moderating_fee"`
	CopayPct      float64 `json:"copay_pct"`
	CapEvent      float64 `json:"cap_event"`
	CapYear       float64 `json:"cap_year"`
	Source        string  `json:"source"`
}

func (s *Service) CostSharing(ctx context.Context) ([]CostSharing, error) {
	rows, err := s.db.Query(ctx, `SELECT year, regime, income_band, moderating_fee, copay_pct, cap_event, cap_year, source
		FROM reference.cost_sharing ORDER BY year DESC, regime, income_band`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[CostSharing])
}
