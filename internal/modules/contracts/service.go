// Package contracts lleva los acuerdos de voluntades con los pagadores
// (Decreto 780 de 2016, capítulo sustituido por el Decreto 441 de 2022):
// modalidad de pago, vigencia, tope con alerta de ejecución, manual
// tarifario con su ajuste, servicios incluidos y precios propios. Calcula el
// precio de un CUPS en una fecha para que facturación no lo escriba a mano.
package contracts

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
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lfposadac/galeno/internal/modules/coverage"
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

// ExpiringDays es desde cuántos días antes del vencimiento se alerta.
const ExpiringDays = 30

// Payers da los pagadores (módulo de aseguramiento).
type Payers interface {
	Payers(ctx context.Context) ([]coverage.Payer, error)
}

type Service struct {
	db     *pgxpool.Pool
	payers Payers
	now    func() time.Time
}

func NewService(db *pgxpool.Pool, p Payers, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{db: db, payers: p, now: now}
}

var (
	errNotFound = httpx.Errf(http.StatusNotFound, "No encontrado", "")
	numberRe    = regexp.MustCompile(`^[A-Z0-9/.-]{3,30}$`)
	modalities  = map[string]bool{"event": true, "capitation": true, "global_prospective": true, "package": true}
)

func bad(title, detail string) error      { return httpx.Errf(http.StatusBadRequest, title, detail) }
func conflict(title, detail string) error { return httpx.Errf(http.StatusConflict, title, detail) }

func principal(ctx context.Context) httpx.Principal {
	pr, _ := httpx.PrincipalFrom(ctx)
	return pr
}

func record(ctx context.Context, tx pgx.Tx, action, id string) error {
	pr := principal(ctx)
	return audit.Record(ctx, tx, audit.Event{ActorID: pr.UserID, Action: action, ResourceType: "contract", ResourceID: id,
		SiteID: pr.SiteID, RequestID: httpx.RequestID(ctx)})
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

// Manual es un manual tarifario.
type Manual struct {
	Code    string `json:"code"`
	Name    string `json:"name"`
	Version string `json:"version"`
}

func (s *Service) Manuals(ctx context.Context) ([]Manual, error) {
	rows, err := s.db.Query(ctx, `SELECT code, name, version FROM reference.tariff_manuals ORDER BY name`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Manual])
}

// Contract es un contrato con su pagador y sus alertas.
type Contract struct {
	ID               string     `json:"id"`
	PayerID          string     `json:"payer_id"`
	PayerName        string     `json:"payer_name"`
	Number           string     `json:"number"`
	Modality         string     `json:"modality"`
	Manual           *string    `json:"manual"`
	AdjustmentPct    float64    `json:"adjustment_pct"`
	ValidFrom        string     `json:"valid_from"`
	ValidTo          string     `json:"valid_to"`
	CapAmount        *float64   `json:"cap_amount"`
	AlertPct         float64    `json:"alert_pct"`
	Members          *int       `json:"members"`
	MonthlyRate      *float64   `json:"monthly_rate"`
	GlobalAmount     *float64   `json:"global_amount"`
	Status           string     `json:"status"`
	TerminatedReason *string    `json:"terminated_reason"`
	TerminatedAt     *time.Time `json:"terminated_at"`
	CreatedBy        string     `json:"created_by"`
	CreatedAt        time.Time  `json:"created_at"`
	// En vigencia hoy; días para vencer y alerta cuando faltan 30 o menos.
	Current       bool `json:"current"`
	ExpiresInDays int  `json:"expires_in_days"`
	Expiring      bool `json:"expiring"`
}

const contractCols = `c.id, c.payer_id, '', c.number, c.modality, c.manual, c.adjustment_pct, to_char(c.valid_from, 'YYYY-MM-DD'),
	to_char(c.valid_to, 'YYYY-MM-DD'), c.cap_amount, c.alert_pct, c.members, c.monthly_rate, c.global_amount, c.status,
	c.terminated_reason, c.terminated_at, u.full_name, c.created_at`

const contractFrom = ` FROM billing.contracts c JOIN identity.users u ON u.id = c.created_by`

func (s *Service) scan(rows pgx.Rows) ([]Contract, error) {
	list, err := s.scanRows(rows)
	if err != nil || len(list) == 0 {
		return list, err
	}
	payers, err := s.payers.Payers(context.Background())
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, p := range payers {
		names[p.ID] = p.Name
	}
	for i := range list {
		list[i].PayerName = names[list[i].PayerID]
	}
	return list, nil
}

func (s *Service) scanRows(rows pgx.Rows) ([]Contract, error) {
	today := s.today()
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Contract, error) {
		var c Contract
		err := r.Scan(&c.ID, &c.PayerID, &c.PayerName, &c.Number, &c.Modality, &c.Manual, &c.AdjustmentPct, &c.ValidFrom, &c.ValidTo,
			&c.CapAmount, &c.AlertPct, &c.Members, &c.MonthlyRate, &c.GlobalAmount, &c.Status, &c.TerminatedReason, &c.TerminatedAt,
			&c.CreatedBy, &c.CreatedAt)
		if err != nil {
			return c, err
		}
		from, _ := time.Parse(time.DateOnly, c.ValidFrom)
		to, _ := time.Parse(time.DateOnly, c.ValidTo)
		c.Current = c.Status == "active" && !today.Before(from) && !today.After(to)
		c.ExpiresInDays = int(to.Sub(today).Hours() / 24)
		c.Expiring = c.Current && c.ExpiresInDays <= ExpiringDays
		return c, nil
	})
}

// List devuelve los contratos, de un pagador o de todos, los vigentes primero.
func (s *Service) List(ctx context.Context, payerID string) ([]Contract, error) {
	if payerID != "" && !httpx.ValidUUID(payerID) {
		return nil, bad("Pagador inválido", "")
	}
	rows, err := s.db.Query(ctx, `SELECT `+contractCols+contractFrom+`
		WHERE ($1::uuid IS NULL OR c.payer_id = $1) ORDER BY c.status, c.valid_to DESC`, nullable(payerID))
	if err != nil {
		return nil, err
	}
	return s.scan(rows)
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// Input es lo que se registra de un contrato.
type Input struct {
	PayerID       string   `json:"payer_id"`
	Number        string   `json:"number"`
	Modality      string   `json:"modality"`
	Manual        *string  `json:"manual"`
	AdjustmentPct float64  `json:"adjustment_pct"`
	ValidFrom     string   `json:"valid_from"`
	ValidTo       string   `json:"valid_to"`
	CapAmount     *float64 `json:"cap_amount"`
	AlertPct      *float64 `json:"alert_pct"`
	Members       *int     `json:"members"`
	MonthlyRate   *float64 `json:"monthly_rate"`
	GlobalAmount  *float64 `json:"global_amount"`
}

func positive(v *float64, max float64) bool {
	return v == nil || (*v > 0 && *v < max && !math.IsNaN(*v))
}

func (in *Input) validate() error {
	in.Number = strings.ToUpper(strings.TrimSpace(in.Number))
	if !numberRe.MatchString(in.Number) {
		return bad("Número de contrato inválido", "Letras, números, / . - (3 a 30)")
	}
	if !modalities[in.Modality] {
		return bad("Modalidad de pago inválida", "event, capitation, global_prospective o package")
	}
	from, err1 := time.Parse(time.DateOnly, in.ValidFrom)
	to, err2 := time.Parse(time.DateOnly, in.ValidTo)
	if err1 != nil || err2 != nil || to.Before(from) {
		return bad("Vigencia inválida", "La fecha final no puede ser anterior a la inicial")
	}
	if to.Sub(from) > 5*366*24*time.Hour {
		return bad("Vigencia inválida", "Un contrato no dura más de cinco años")
	}
	if math.IsNaN(in.AdjustmentPct) || in.AdjustmentPct < -90 || in.AdjustmentPct > 200 {
		return bad("Ajuste inválido", "Entre -90 % y 200 %")
	}
	in.AdjustmentPct = math.Round(in.AdjustmentPct*100) / 100
	if !positive(in.CapAmount, 1e14) || !positive(in.MonthlyRate, 1e12) || !positive(in.GlobalAmount, 1e14) {
		return bad("Valor inválido", "")
	}
	if in.AlertPct != nil && (*in.AlertPct < 1 || *in.AlertPct > 100) {
		return bad("Alerta de ejecución inválida", "Entre 1 % y 100 %")
	}
	if in.Members != nil && (*in.Members < 1 || *in.Members > 10_000_000) {
		return bad("Población inválida", "")
	}
	if in.Manual != nil && strings.TrimSpace(*in.Manual) == "" {
		in.Manual = nil
	}
	switch in.Modality {
	case "capitation":
		if in.Members == nil || in.MonthlyRate == nil {
			return bad("La capitación lleva la población y el valor por persona al mes", "")
		}
		in.GlobalAmount = nil
	case "global_prospective":
		if in.GlobalAmount == nil {
			return bad("El pago global prospectivo lleva el valor del periodo", "")
		}
		in.Members, in.MonthlyRate = nil, nil
	default:
		if in.Manual == nil && in.AdjustmentPct != 0 {
			return bad("El ajuste es sobre un manual tarifario", "Elige el manual o deja el ajuste en cero y pacta precios propios")
		}
		in.Members, in.MonthlyRate, in.GlobalAmount = nil, nil, nil
	}
	return nil
}

// Create registra un contrato con un pagador activo.
func (s *Service) Create(ctx context.Context, in Input) (Contract, error) {
	if err := in.validate(); err != nil {
		return Contract{}, err
	}
	payers, err := s.payers.Payers(ctx)
	if err != nil {
		return Contract{}, err
	}
	active := false
	for _, p := range payers {
		if p.ID == in.PayerID && p.Active {
			active = true
		}
	}
	if !active {
		return Contract{}, bad("El pagador no existe o está inactivo", "")
	}
	alert := 80.0
	if in.AlertPct != nil {
		alert = *in.AlertPct
	}
	pr := principal(ctx)
	id := newID()
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if in.Manual != nil {
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM reference.tariff_manuals WHERE code = $1)`, *in.Manual).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return bad("Manual tarifario desconocido", *in.Manual)
			}
		}
		var dup bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM billing.contracts WHERE payer_id = $1 AND number = $2)`, in.PayerID, in.Number).
			Scan(&dup); err != nil {
			return err
		}
		if dup {
			return conflict("Ya hay un contrato con ese número para el pagador", in.Number)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO billing.contracts (id, payer_id, number, modality, manual, adjustment_pct, valid_from, valid_to,
			cap_amount, alert_pct, members, monthly_rate, global_amount, created_by, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)`,
			id, in.PayerID, in.Number, in.Modality, in.Manual, in.AdjustmentPct, in.ValidFrom, in.ValidTo, in.CapAmount, alert,
			in.Members, in.MonthlyRate, in.GlobalAmount, pr.UserID, s.now()); err != nil {
			return err
		}
		return record(ctx, tx, "contracts.create", id)
	})
	if err != nil {
		return Contract{}, err
	}
	d, err := s.Get(ctx, id)
	return d.Contract, err
}

// ContractService es un servicio del contrato con su precio.
type ContractService struct {
	CUPSCode    string   `json:"cups_code"`
	Description string   `json:"description"`
	OwnPrice    *float64 `json:"own_price"`
	// Valor del manual hoy y precio que resulta (propio o manual con ajuste).
	ManualValue *float64 `json:"manual_value"`
	Price       *float64 `json:"price"`
}

// Detail es el contrato con sus servicios.
type Detail struct {
	Contract
	Services []ContractService `json:"services"`
}

func (s *Service) Get(ctx context.Context, id string) (Detail, error) {
	if !httpx.ValidUUID(id) {
		return Detail{}, errNotFound
	}
	rows, err := s.db.Query(ctx, `SELECT `+contractCols+contractFrom+` WHERE c.id = $1`, id)
	if err != nil {
		return Detail{}, err
	}
	list, err := s.scan(rows)
	if err != nil {
		return Detail{}, err
	}
	if len(list) == 0 {
		return Detail{}, errNotFound
	}
	d := Detail{Contract: list[0], Services: []ContractService{}}
	rows, err = s.db.Query(ctx, `SELECT cs.cups_code, c.description, cs.price,
			(SELECT t.value FROM reference.tariffs t WHERE t.manual = $2 AND t.cups_code = cs.cups_code
				AND t.valid_from <= $3 AND (t.valid_to IS NULL OR t.valid_to >= $3) ORDER BY t.valid_from DESC LIMIT 1)
		FROM billing.contract_services cs JOIN reference.cups c ON c.code = cs.cups_code
		WHERE cs.contract_id = $1 ORDER BY c.description`, id, d.Manual, s.today())
	if err != nil {
		return Detail{}, err
	}
	d.Services, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (ContractService, error) {
		var x ContractService
		err := r.Scan(&x.CUPSCode, &x.Description, &x.OwnPrice, &x.ManualValue)
		x.Price = price(d.Modality, x.OwnPrice, x.ManualValue, d.AdjustmentPct)
		return x, err
	})
	return d, err
}

// price: en capitación y pago global lo incluido no tiene precio por
// servicio; si no, el precio propio o el manual con el ajuste, al peso.
func price(modality string, own, manual *float64, adj float64) *float64 {
	if modality == "capitation" || modality == "global_prospective" {
		return nil
	}
	if own != nil {
		return own
	}
	if manual == nil {
		return nil
	}
	v := math.Round(*manual * (1 + adj/100))
	return &v
}

// ServiceInput es un servicio del contrato.
type ServiceInput struct {
	CUPSCode string   `json:"cups_code"`
	Price    *float64 `json:"price"`
}

const maxServices = 2000

// SetServices reemplaza los servicios del contrato.
func (s *Service) SetServices(ctx context.Context, id string, in []ServiceInput) (Detail, error) {
	if !httpx.ValidUUID(id) {
		return Detail{}, errNotFound
	}
	if len(in) > maxServices {
		return Detail{}, bad("Demasiados servicios", fmt.Sprintf("Hasta %d", maxServices))
	}
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var modality, status string
		err := tx.QueryRow(ctx, `SELECT modality, status FROM billing.contracts WHERE id = $1 FOR UPDATE`, id).Scan(&modality, &status)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		if status != "active" {
			return conflict("El contrato está terminado", "")
		}
		seen := map[string]bool{}
		codes := make([]string, 0, len(in))
		prices := make([]*float64, 0, len(in))
		for _, x := range in {
			code := strings.TrimSpace(x.CUPSCode)
			if seen[code] {
				return bad("Servicio repetido", code)
			}
			seen[code] = true
			if x.Price != nil && (modality == "capitation" || modality == "global_prospective") {
				return bad("En capitación y pago global los servicios no llevan precio", code)
			}
			if !positive(x.Price, 1e12) && (x.Price == nil || *x.Price != 0) {
				return bad("Precio inválido", code)
			}
			codes = append(codes, code)
			prices = append(prices, x.Price)
		}
		var known int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM reference.cups WHERE code = ANY($1::text[])`, codes).Scan(&known); err != nil {
			return err
		}
		if known != len(codes) {
			return bad("Hay códigos CUPS que no existen", "")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM billing.contract_services WHERE contract_id = $1`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO billing.contract_services (contract_id, cups_code, price)
			SELECT $1, c, p FROM unnest($2::text[], $3::numeric[]) AS x (c, p)`, id, codes, prices); err != nil {
			return err
		}
		return record(ctx, tx, "contracts.services", id)
	})
	if err != nil {
		return Detail{}, err
	}
	return s.Get(ctx, id)
}

// Terminate termina el contrato antes de tiempo, con motivo.
func (s *Service) Terminate(ctx context.Context, id, reason string) (Detail, error) {
	reason = strings.TrimSpace(reason)
	if n := utf8.RuneCountInString(reason); n < 10 || n > 500 {
		return Detail{}, bad("Escribe por qué se termina (10 a 500 caracteres)", "")
	}
	if !httpx.ValidUUID(id) {
		return Detail{}, errNotFound
	}
	pr := principal(ctx)
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE billing.contracts SET status = 'terminated', terminated_reason = $2, terminated_by = $3, terminated_at = $4
			WHERE id = $1 AND status = 'active'`, id, reason, pr.UserID, s.now())
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			var exists bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM billing.contracts WHERE id = $1)`, id).Scan(&exists); err != nil {
				return err
			}
			if !exists {
				return errNotFound
			}
			return conflict("El contrato ya estaba terminado", "")
		}
		return record(ctx, tx, "contracts.terminate", id)
	})
	if err != nil {
		return Detail{}, err
	}
	return s.Get(ctx, id)
}

// Quote es el precio de un CUPS según el contrato en una fecha.
type Quote struct {
	ContractID  string   `json:"contract_id"`
	CUPSCode    string   `json:"cups_code"`
	Description string   `json:"description"`
	On          string   `json:"on"`
	Source      string   `json:"source"` // own | manual | included
	ManualValue *float64 `json:"manual_value"`
	Adjustment  float64  `json:"adjustment_pct"`
	Price       *float64 `json:"price"`
}

// Querier es lo que Price necesita de una conexión o transacción.
type Querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Price calcula el precio de un CUPS según el contrato en una fecha: el
// contrato debe estar vigente y activo; si lista servicios, el CUPS debe
// estar incluido; en capitación y pago global no hay precio por servicio.
func Price(ctx context.Context, q Querier, contractID, cups string, day time.Time) (Quote, error) {
	out := Quote{ContractID: contractID, CUPSCode: cups, On: day.Format(time.DateOnly)}
	var modality, status string
	var manual *string
	var from, to time.Time
	var listed int
	err := q.QueryRow(ctx, `SELECT c.modality, c.status, c.manual, c.adjustment_pct, c.valid_from, c.valid_to,
			(SELECT count(*) FROM billing.contract_services WHERE contract_id = c.id)
		FROM billing.contracts c WHERE c.id = $1`, contractID).Scan(&modality, &status, &manual, &out.Adjustment, &from, &to, &listed)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, errNotFound
	}
	if err != nil {
		return out, err
	}
	if status != "active" || day.Before(from) || day.After(to) {
		return out, conflict("El contrato no está vigente en esa fecha", out.On)
	}
	var own *float64
	var included bool
	err = q.QueryRow(ctx, `SELECT c.description, cs.price, cs.cups_code IS NOT NULL,
			(SELECT t.value FROM reference.tariffs t WHERE t.manual = $3 AND t.cups_code = c.code
				AND t.valid_from <= $4 AND (t.valid_to IS NULL OR t.valid_to >= $4) ORDER BY t.valid_from DESC LIMIT 1)
		FROM reference.cups c LEFT JOIN billing.contract_services cs ON cs.cups_code = c.code AND cs.contract_id = $1
		WHERE c.code = $2`, contractID, cups, manual, day).Scan(&out.Description, &own, &included, &out.ManualValue)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, bad("Código CUPS desconocido", cups)
	}
	if err != nil {
		return out, err
	}
	if listed > 0 && !included {
		return out, conflict("El servicio no está incluido en el contrato", cups)
	}
	out.Price = price(modality, own, out.ManualValue, out.Adjustment)
	switch {
	case modality == "capitation" || modality == "global_prospective":
		out.Source = "included"
	case own != nil:
		out.Source = "own"
	case out.Price != nil:
		out.Source = "manual"
	default:
		return out, conflict("El servicio no tiene precio en el contrato ni valor en el manual", cups)
	}
	return out, nil
}

// Quote calcula el precio para la consola.
func (s *Service) Quote(ctx context.Context, id, cups, on string) (Quote, error) {
	if !httpx.ValidUUID(id) {
		return Quote{}, errNotFound
	}
	day := s.today()
	if on != "" {
		d, err := time.Parse(time.DateOnly, on)
		if err != nil {
			return Quote{}, bad("Fecha inválida", on)
		}
		day = d
	}
	return Price(ctx, s.db, id, strings.TrimSpace(cups), day)
}

// Current devuelve el contrato activo del pagador vigente en la fecha (el
// que empezó más recientemente), o "" si no hay.
func Current(ctx context.Context, q Querier, payerID string, day time.Time) (string, error) {
	var id string
	err := q.QueryRow(ctx, `SELECT id FROM billing.contracts WHERE payer_id = $1 AND status = 'active'
		AND valid_from <= $2 AND valid_to >= $2 ORDER BY valid_from DESC LIMIT 1`, payerID, day).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return id, err
}

// PrivateManual es el manual con que se cobra a un particular (sin pagador).
const PrivateManual = "SOAT-MUESTRA"

// PrivatePrice es el valor del manual para un particular.
func PrivatePrice(ctx context.Context, q Querier, cups string, day time.Time) (string, float64, error) {
	var desc string
	var v *float64
	err := q.QueryRow(ctx, `SELECT c.description, (SELECT t.value FROM reference.tariffs t WHERE t.manual = $2 AND t.cups_code = c.code
			AND t.valid_from <= $3 AND (t.valid_to IS NULL OR t.valid_to >= $3) ORDER BY t.valid_from DESC LIMIT 1)
		FROM reference.cups c WHERE c.code = $1`, cups, PrivateManual, day).Scan(&desc, &v)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", 0, bad("Código CUPS desconocido", cups)
	}
	if err != nil {
		return "", 0, err
	}
	if v == nil {
		return "", 0, conflict("El servicio no tiene valor en el manual para particulares", cups)
	}
	return desc, *v, nil
}

// Numbers devuelve el número de cada contrato.
func Numbers(ctx context.Context, q interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}, ids []string) (map[string]string, error) {
	rows, err := q.Query(ctx, `SELECT id, number FROM billing.contracts WHERE id = ANY($1::uuid[])`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, n string
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}
