package billing

import (
	"context"
	"errors"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/lfposadac/galeno/internal/platform/audit"
	"github.com/lfposadac/galeno/internal/platform/httpx"
)

// Cartera: lo que cada pagador debe de las facturas, su radicación y sus
// recaudos. Es de toda la institución (receivables.manage), no de una sede.

// Receivable es una factura con saldo a cargo del pagador.
type Receivable struct {
	InvoiceID    string     `json:"invoice_id"`
	Number       string     `json:"number"`
	SiteID       string     `json:"site_id"`
	PayerID      string     `json:"payer_id"`
	PayerName    string     `json:"payer_name"`
	IssuedAt     time.Time  `json:"issued_at"`
	PayerTotal   float64    `json:"payer_total"`
	Collected    float64    `json:"collected"`
	Balance      float64    `json:"balance"`
	FilingNumber *string    `json:"filing_number"`
	FiledOn      *string    `json:"filed_on"`
	AgeDays      *int       `json:"age_days"`
	LastPaidOn   *string    `json:"last_paid_on"`
	FiledAt      *time.Time `json:"-"`
}

func (s *Service) receivables(ctx context.Context, q querier, where string, args ...any) ([]Receivable, error) {
	rows, err := q.Query(ctx, `SELECT i.id, i.number, a.site_id, a.payer_id, i.issued_at, i.payer_total,
			coalesce((SELECT sum(amount) FROM billing.collections c WHERE c.invoice_id = i.id), 0),
			f.filing_number, to_char(f.filed_on, 'YYYY-MM-DD'),
			(SELECT to_char(max(paid_on), 'YYYY-MM-DD') FROM billing.collections c WHERE c.invoice_id = i.id)
		FROM billing.invoices i JOIN billing.accounts a ON a.id = i.account_id LEFT JOIN billing.filings f ON f.invoice_id = i.id
		WHERE a.payer_id IS NOT NULL AND i.payer_total > 0 AND `+where+` ORDER BY i.issued_at`, args...)
	if err != nil {
		return nil, err
	}
	today := s.today()
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Receivable, error) {
		var x Receivable
		err := r.Scan(&x.InvoiceID, &x.Number, &x.SiteID, &x.PayerID, &x.IssuedAt, &x.PayerTotal, &x.Collected, &x.FilingNumber, &x.FiledOn, &x.LastPaidOn)
		x.Balance = math.Round((x.PayerTotal-x.Collected)*100) / 100
		if x.FiledOn != nil {
			d, _ := time.Parse(time.DateOnly, *x.FiledOn)
			n := int(today.Sub(d).Hours() / 24)
			x.AgeDays = &n
		}
		return x, err
	})
	if err != nil || len(list) == 0 {
		return list, err
	}
	payers, err := s.payers.Payers(ctx)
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

// Receivables lista las facturas con saldo (o todas con all), de un pagador o de todos.
func (s *Service) Receivables(ctx context.Context, payerID string, all bool) ([]Receivable, error) {
	if payerID != "" && !httpx.ValidUUID(payerID) {
		return nil, bad("Pagador inválido", "")
	}
	list, err := s.receivables(ctx, s.db, `($1::uuid IS NULL OR a.payer_id = $1)`, nullable(payerID))
	if err != nil || all {
		return list, err
	}
	out := []Receivable{}
	for _, x := range list {
		if x.Balance > 0 {
			out = append(out, x)
		}
	}
	return out, nil
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func recordInvoice(ctx context.Context, tx pgx.Tx, action, invoiceID string) error {
	pr := principal(ctx)
	return audit.Record(ctx, tx, audit.Event{ActorID: pr.UserID, Action: action, ResourceType: "invoice", ResourceID: invoiceID,
		RequestID: httpx.RequestID(ctx)})
}

func (s *Service) one(ctx context.Context, invoiceID string) (Receivable, error) {
	list, err := s.receivables(ctx, s.db, `i.id = $1`, invoiceID)
	if err != nil {
		return Receivable{}, err
	}
	if len(list) == 0 {
		return Receivable{}, errNotFound
	}
	return list[0], nil
}

// FilingInput radica la factura ante el pagador.
type FilingInput struct {
	FilingNumber string `json:"filing_number"`
	FiledOn      string `json:"filed_on"`
}

func (s *Service) date(v string, title string) (time.Time, error) {
	d, err := time.Parse(time.DateOnly, v)
	if err != nil || d.After(s.today()) || d.Before(s.today().AddDate(-5, 0, 0)) {
		return d, bad(title, "No puede ser futura ni de hace más de cinco años")
	}
	return d, nil
}

// File registra la radicación; desde ahí corre la edad de la cartera.
func (s *Service) File(ctx context.Context, invoiceID string, in FilingInput) (Receivable, error) {
	if !httpx.ValidUUID(invoiceID) {
		return Receivable{}, errNotFound
	}
	in.FilingNumber = strings.TrimSpace(in.FilingNumber)
	if n := utf8.RuneCountInString(in.FilingNumber); n < 3 || n > 40 {
		return Receivable{}, bad("Número de radicado inválido", "3 a 40 caracteres")
	}
	filed, err := s.date(in.FiledOn, "Fecha de radicación inválida")
	if err != nil {
		return Receivable{}, err
	}
	r, err := s.one(ctx, invoiceID)
	if err != nil {
		return Receivable{}, err
	}
	if filed.Before(time.Date(r.IssuedAt.In(bogota).Year(), r.IssuedAt.In(bogota).Month(), r.IssuedAt.In(bogota).Day(), 0, 0, 0, 0, time.UTC)) {
		return Receivable{}, bad("Fecha de radicación inválida", "No puede ser anterior a la factura")
	}
	pr := principal(ctx)
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `INSERT INTO billing.filings (invoice_id, filing_number, filed_on, filed_by, filed_at)
			VALUES ($1, $2, $3, $4, $5) ON CONFLICT (invoice_id) DO NOTHING`, invoiceID, in.FilingNumber, in.FiledOn, pr.UserID, s.now())
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return conflict("La factura ya está radicada", "")
		}
		return recordInvoice(ctx, tx, "receivables.file", invoiceID)
	})
	if err != nil {
		return Receivable{}, err
	}
	return s.one(ctx, invoiceID)
}

// CollectionInput registra un pago del pagador.
type CollectionInput struct {
	Amount    float64 `json:"amount"`
	PaidOn    string  `json:"paid_on"`
	Reference string  `json:"reference"`
}

// Collect registra un recaudo de una factura radicada, sin pasar del saldo.
func (s *Service) Collect(ctx context.Context, invoiceID string, in CollectionInput) (Receivable, error) {
	if !httpx.ValidUUID(invoiceID) {
		return Receivable{}, errNotFound
	}
	in.Amount = math.Round(in.Amount*100) / 100
	if math.IsNaN(in.Amount) || in.Amount <= 0 || in.Amount >= 1e14 {
		return Receivable{}, bad("Valor inválido", "")
	}
	in.Reference = strings.TrimSpace(in.Reference)
	if n := utf8.RuneCountInString(in.Reference); n < 3 || n > 60 {
		return Receivable{}, bad("Referencia del pago inválida", "3 a 60 caracteres")
	}
	if _, err := s.date(in.PaidOn, "Fecha de pago inválida"); err != nil {
		return Receivable{}, err
	}
	pr := principal(ctx)
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var filedOn time.Time
		err := tx.QueryRow(ctx, `SELECT filed_on FROM billing.filings WHERE invoice_id = $1 FOR UPDATE`, invoiceID).Scan(&filedOn)
		if errors.Is(err, pgx.ErrNoRows) {
			if _, e := s.one(ctx, invoiceID); e != nil {
				return e
			}
			return conflict("Radica la factura antes de registrar pagos", "")
		}
		if err != nil {
			return err
		}
		paid, _ := time.Parse(time.DateOnly, in.PaidOn)
		if paid.Before(filedOn) {
			return bad("Fecha de pago inválida", "No puede ser anterior a la radicación")
		}
		var total, collected float64
		if err := tx.QueryRow(ctx, `SELECT i.payer_total, coalesce((SELECT sum(amount) FROM billing.collections c WHERE c.invoice_id = i.id), 0)
			FROM billing.invoices i WHERE i.id = $1`, invoiceID).Scan(&total, &collected); err != nil {
			return err
		}
		if in.Amount > math.Round((total-collected)*100)/100 {
			return conflict("El pago supera el saldo de la factura", "")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO billing.collections (id, invoice_id, amount, paid_on, reference, recorded_by, recorded_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`, newID(), invoiceID, in.Amount, in.PaidOn, in.Reference, pr.UserID, s.now()); err != nil {
			return err
		}
		return recordInvoice(ctx, tx, "receivables.collect", invoiceID)
	})
	if err != nil {
		return Receivable{}, err
	}
	return s.one(ctx, invoiceID)
}

// Aging es la cartera de un pagador por edades desde la radicación.
type Aging struct {
	PayerID     string  `json:"payer_id"`
	PayerName   string  `json:"payer_name"`
	Unfiled     float64 `json:"unfiled"`
	Days0_30    float64 `json:"days_0_30"`
	Days31_60   float64 `json:"days_31_60"`
	Days61_90   float64 `json:"days_61_90"`
	Days91_180  float64 `json:"days_91_180"`
	Days181_360 float64 `json:"days_181_360"`
	Over360     float64 `json:"over_360"`
	Total       float64 `json:"total"`
}

// Bucket suma un saldo a la edad que le toca.
func (a *Aging) Bucket(balance float64, age *int) {
	switch {
	case age == nil:
		a.Unfiled += balance
	case *age <= 30:
		a.Days0_30 += balance
	case *age <= 60:
		a.Days31_60 += balance
	case *age <= 90:
		a.Days61_90 += balance
	case *age <= 180:
		a.Days91_180 += balance
	case *age <= 360:
		a.Days181_360 += balance
	default:
		a.Over360 += balance
	}
	a.Total += balance
}

// AgingReport agrupa los saldos por pagador.
func (s *Service) AgingReport(ctx context.Context) ([]Aging, error) {
	list, err := s.Receivables(ctx, "", false)
	if err != nil {
		return nil, err
	}
	by := map[string]*Aging{}
	order := []string{}
	for _, x := range list {
		a := by[x.PayerID]
		if a == nil {
			a = &Aging{PayerID: x.PayerID, PayerName: x.PayerName}
			by[x.PayerID] = a
			order = append(order, x.PayerID)
		}
		a.Bucket(x.Balance, x.AgeDays)
	}
	out := make([]Aging, 0, len(order))
	for _, id := range order {
		out = append(out, *by[id])
	}
	return out, nil
}
