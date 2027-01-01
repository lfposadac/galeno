// Package traceability sigue un lote por CUM y registro INVIMA desde que
// entra hasta el paciente que lo recibió (para un retiro del mercado) y
// consolida por trimestre lo comprado y lo entregado de cada medicamento con
// CUM, la base del reporte de precios al SISMED (Circular 21 de 2026,
// modificada por la Circular 24 de 2026). No arma el archivo MED101.
package traceability

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // la hora de Colombia, aunque el sistema no tenga la base de zonas

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lfposadac/galeno/internal/modules/inventory"
	"github.com/lfposadac/galeno/internal/modules/patients"
	"github.com/lfposadac/galeno/internal/modules/pharmacy"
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

// Patients da el nombre y documento de quien recibió el lote.
type Patients interface {
	Summaries(ctx context.Context, ids []string) (map[string]patients.Summary, error)
}

type Service struct {
	db       *pgxpool.Pool
	patients Patients
	now      func() time.Time
}

func NewService(db *pgxpool.Pool, p Patients, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{db: db, patients: p, now: now}
}

func principal(ctx context.Context) httpx.Principal {
	pr, _ := httpx.PrincipalFrom(ctx)
	return pr
}

var (
	lotRe  = regexp.MustCompile(`^[A-Z0-9/.-]{1,30}$`)
	errLot = httpx.Errf(http.StatusBadRequest, "Indica el producto y el número de lote", "")
)

// Trace es un lote con sus movimientos en la sede y cuántos pacientes lo
// recibieron.
type Trace struct {
	Lot       inventory.LotInfo         `json:"lot"`
	Movements []inventory.TraceMovement `json:"movements"`
	Patients  int                       `json:"patients"`
	Dispensed float64                   `json:"dispensed"`
}

// Trace busca un lote por producto y número. No dice quiénes lo recibieron:
// solo cuántos; la lista la ve farmacia con Recipients.
func (s *Service) Trace(ctx context.Context, itemID, lotNumber string) (Trace, error) {
	lotNumber = strings.ToUpper(strings.TrimSpace(lotNumber))
	if !httpx.ValidUUID(itemID) || !lotRe.MatchString(lotNumber) {
		return Trace{}, errLot
	}
	pr := principal(ctx)
	var out Trace
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		info, moves, err := inventory.FindLot(ctx, tx, pr.SiteID, itemID, lotNumber)
		if err != nil {
			return err
		}
		uses, err := s.uses(ctx, tx, pr.SiteID, info.LotID)
		if err != nil {
			return err
		}
		seen := map[string]bool{}
		for _, u := range uses {
			seen[u.PatientID] = true
			out.Dispensed += u.Quantity
		}
		out = Trace{Lot: info, Movements: moves, Patients: len(seen), Dispensed: out.Dispensed}
		return nil
	})
	return out, err
}

// Recipient es un paciente que recibió parte del lote.
type Recipient struct {
	Patient   patients.Summary `json:"patient"`
	Source    string           `json:"source"` // dispensation | surgery
	Reference string           `json:"reference"`
	Quantity  float64          `json:"quantity"`
	At        time.Time        `json:"at"`
}

type use struct {
	PatientID, Source, Reference string
	Quantity                     float64
	At                           time.Time
}

func (s *Service) uses(ctx context.Context, tx pgx.Tx, siteID, lotID string) ([]use, error) {
	disp, err := pharmacy.LotRecipients(ctx, tx, siteID, lotID)
	if err != nil {
		return nil, err
	}
	surg, err := surgery.LotPatients(ctx, tx, siteID, lotID)
	if err != nil {
		return nil, err
	}
	out := make([]use, 0, len(disp)+len(surg))
	for _, d := range disp {
		out = append(out, use{d.PatientID, "dispensation", d.Reference, d.Quantity, d.At})
	}
	for _, u := range surg {
		out = append(out, use{u.PatientID, "surgery", u.Reference, u.Quantity, u.At})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out, nil
}

// Recipients lista a quién llegó un lote de la sede. Es para un retiro del
// mercado o una alerta sanitaria: el motivo es obligatorio y cada paciente de
// la lista queda en la bitácora con ese motivo.
func (s *Service) Recipients(ctx context.Context, itemID, lotNumber, reason string) ([]Recipient, error) {
	lotNumber = strings.ToUpper(strings.TrimSpace(lotNumber))
	if !httpx.ValidUUID(itemID) || !lotRe.MatchString(lotNumber) {
		return nil, errLot
	}
	reason = strings.TrimSpace(reason)
	if n := len([]rune(reason)); n < 10 || n > 500 {
		return nil, httpx.Errf(http.StatusBadRequest, "Escribe el motivo: la alerta sanitaria o el retiro del mercado (10 a 500 caracteres)", "")
	}
	pr := principal(ctx)
	out := []Recipient{}
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		info, _, err := inventory.FindLot(ctx, tx, pr.SiteID, itemID, lotNumber)
		if err != nil {
			return err
		}
		uses, err := s.uses(ctx, tx, pr.SiteID, info.LotID)
		if err != nil {
			return err
		}
		ids := make([]string, 0, len(uses))
		for _, u := range uses {
			ids = append(ids, u.PatientID)
		}
		sums, err := s.patients.Summaries(ctx, ids)
		if err != nil {
			return err
		}
		logged := map[string]bool{}
		for _, u := range uses {
			if !logged[u.PatientID] {
				logged[u.PatientID] = true
				if err := audit.Record(ctx, tx, audit.Event{ActorID: pr.UserID, Action: "traceability.recipients", ResourceType: "lot",
					ResourceID: info.LotID, PatientID: u.PatientID, SiteID: pr.SiteID, Reason: reason, RequestID: httpx.RequestID(ctx)}); err != nil {
					return err
				}
			}
			out = append(out, Recipient{Patient: sums[u.PatientID], Source: u.Source, Reference: u.Reference, Quantity: u.Quantity, At: u.At})
		}
		return nil
	})
	return out, err
}

// SismedReport es la consolidación de un trimestre.
type SismedReport struct {
	Year    int                   `json:"year"`
	Quarter int                   `json:"quarter"`
	From    string                `json:"from"`
	To      string                `json:"to"`
	DueOn   string                `json:"due_on"`
	Rows    []inventory.SismedRow `json:"rows"`
}

// Quarter devuelve el primer día del trimestre, el primero del siguiente y
// la fecha límite de reporte (Circular 21 de 2026: 30 de abril, 31 de julio,
// 31 de octubre y 15 de febrero).
func Quarter(year, q int) (time.Time, time.Time, string, error) {
	if year < 2020 || year > 2100 || q < 1 || q > 4 {
		return time.Time{}, time.Time{}, "", httpx.Errf(http.StatusBadRequest, "Indica el año y el trimestre (1 a 4)", "")
	}
	from := time.Date(year, time.Month(3*(q-1)+1), 1, 0, 0, 0, 0, bogota)
	to := from.AddDate(0, 3, 0)
	due := map[int]string{1: "%d-04-30", 2: "%d-07-31", 3: "%d-10-31"}
	if q == 4 {
		return from, to, fmt.Sprintf("%d-02-15", year+1), nil
	}
	return from, to, fmt.Sprintf(due[q], year), nil
}

func (s *Service) Sismed(ctx context.Context, year, quarter string) (SismedReport, error) {
	y, err1 := strconv.Atoi(year)
	q, err2 := strconv.Atoi(quarter)
	if err1 != nil || err2 != nil {
		y, q = 0, 0
	}
	from, to, due, err := Quarter(y, q)
	if err != nil {
		return SismedReport{}, err
	}
	if from.After(s.now()) {
		return SismedReport{}, httpx.Errf(http.StatusBadRequest, "Ese trimestre todavía no empieza", "")
	}
	rows, err := inventory.Sismed(ctx, s.db, principal(ctx).SiteID, from, to)
	if err != nil {
		return SismedReport{}, err
	}
	return SismedReport{Year: y, Quarter: q, From: from.Format(time.DateOnly), To: to.AddDate(0, 0, -1).Format(time.DateOnly), DueOn: due, Rows: rows}, nil
}
