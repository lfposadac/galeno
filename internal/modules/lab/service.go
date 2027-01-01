// Package lab es el laboratorio clínico: catálogo de exámenes con su muestra,
// parámetros y valores de referencia por sexo y edad; lista de trabajo con las
// órdenes de la sede; toma y rechazo de muestras con número de accesión;
// resultados por versión con su marca (bajo, alto, crítico) y validación por
// bacteriología. Un resultado validado no cambia: se corrige con otra versión.
package lab

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // la hora de Colombia, aunque el sistema no tenga la base de zonas
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lfposadac/galeno/internal/modules/encounters"
	"github.com/lfposadac/galeno/internal/modules/patients"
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

const worklistDays = 14

// Records da las órdenes (módulo de historia clínica).
type Records interface {
	OrderAt(ctx context.Context, id string) (records.Order, string, error)
	SiteOrders(ctx context.Context, siteID string, codes []string, since time.Time) ([]records.Order, error)
}

// Patients da nombre, documento, fecha de nacimiento y sexo.
type Patients interface {
	Summaries(ctx context.Context, ids []string) (map[string]patients.Summary, error)
}

// Encounters dice si hay relación de cuidado.
type Encounters interface {
	HasCare(ctx context.Context, userID, patientID, siteID string) (encounters.Care, error)
}

type Service struct {
	db         *pgxpool.Pool
	records    Records
	patients   Patients
	encounters Encounters
	now        func() time.Time
}

func NewService(db *pgxpool.Pool, r Records, p Patients, e Encounters, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{db: db, records: r, patients: p, encounters: e, now: now}
}

var (
	errNotFound = httpx.Errf(http.StatusNotFound, "No encontrado", "")
	errNoCare   = httpx.Errf(http.StatusForbidden, "Sin relación de cuidado con este paciente",
		"Debes estar en el equipo de una de sus atenciones en esta sede, o abrir un acceso de emergencia justificado")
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

func optText(p **string, lo, hi int, title string) error {
	if *p == nil {
		return nil
	}
	v := strings.Join(strings.Fields(**p), " ")
	if v == "" {
		*p = nil
		return nil
	}
	if !textBetween(v, lo, hi) {
		return bad(title, fmt.Sprintf("De %d a %d caracteres", lo, hi))
	}
	*p = &v
	return nil
}

func newID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// ---------- catálogo ----------

// Range son los valores de referencia y críticos que aplican.
type Range struct {
	Low          *float64 `json:"low"`
	High         *float64 `json:"high"`
	CriticalLow  *float64 `json:"critical_low"`
	CriticalHigh *float64 `json:"critical_high"`
	Version      string   `json:"version"`
}

// Parameter es un dato que reporta un examen.
type Parameter struct {
	Code     string   `json:"code"`
	Name     string   `json:"name"`
	Unit     *string  `json:"unit"`
	Kind     string   `json:"kind"`
	Decimals int      `json:"decimals"`
	Options  []string `json:"options"`
	Range    *Range   `json:"range,omitempty"`
}

// Test es un examen del catálogo.
type Test struct {
	CUPSCode        string      `json:"cups_code"`
	Description     string      `json:"description"`
	Area            string      `json:"area"`
	Specimen        string      `json:"specimen"`
	Container       string      `json:"container"`
	Conditions      *string     `json:"conditions"`
	Notifiable      bool        `json:"notifiable"`
	ConsentRequired bool        `json:"consent_required"`
	Version         string      `json:"version"`
	// values, culture o pathology: qué plantilla de informe usa.
	ReportKind string      `json:"report_kind"`
	Parameters []Parameter `json:"parameters"`
}

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

func tests(ctx context.Context, q querier, codes []string) (map[string]*Test, []string, error) {
	rows, err := q.Query(ctx, `SELECT t.cups_code, c.description, t.area, t.specimen, t.container, t.conditions, t.notifiable,
			t.consent_required, t.version, t.report_kind
		FROM reference.lab_tests t JOIN reference.cups c ON c.code = t.cups_code
		WHERE $1::text[] IS NULL OR t.cups_code = ANY($1::text[]) ORDER BY t.area, c.description`, codes)
	if err != nil {
		return nil, nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Test, error) {
		var t Test
		err := r.Scan(&t.CUPSCode, &t.Description, &t.Area, &t.Specimen, &t.Container, &t.Conditions, &t.Notifiable,
			&t.ConsentRequired, &t.Version, &t.ReportKind)
		t.Parameters = []Parameter{}
		return t, err
	})
	if err != nil {
		return nil, nil, err
	}
	by := map[string]*Test{}
	order := make([]string, 0, len(list))
	for i := range list {
		by[list[i].CUPSCode] = &list[i]
		order = append(order, list[i].CUPSCode)
	}
	rows, err = q.Query(ctx, `SELECT cups_code, code, name, unit, kind, decimals, options FROM reference.lab_parameters
		WHERE cups_code = ANY($1::text[]) ORDER BY cups_code, position`, order)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var code string
		var p Parameter
		var options *string
		if err := rows.Scan(&code, &p.Code, &p.Name, &p.Unit, &p.Kind, &p.Decimals, &options); err != nil {
			return nil, nil, err
		}
		p.Options = []string{}
		if options != nil {
			p.Options = strings.Split(*options, "|")
		}
		by[code].Parameters = append(by[code].Parameters, p)
	}
	return by, order, rows.Err()
}

// Catalog devuelve el catálogo de exámenes con sus parámetros.
func (s *Service) Catalog(ctx context.Context) ([]Test, error) {
	by, order, err := tests(ctx, s.db, nil)
	if err != nil {
		return nil, err
	}
	out := make([]Test, 0, len(order))
	for _, c := range order {
		out = append(out, *by[c])
	}
	return out, nil
}

// ageDays es la edad en días en la fecha dada.
func ageDays(birth string, at time.Time) int {
	b, err := time.ParseInLocation(time.DateOnly, birth, bogota)
	if err != nil {
		return 0
	}
	d := at.In(bogota)
	day := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, bogota)
	return int(day.Sub(b).Hours() / 24)
}

// withRanges pone en cada parámetro el rango que aplica al sexo y la edad:
// primero el del sexo del paciente, luego el de ambos sexos.
func withRanges(ctx context.Context, q querier, t *Test, sex string, age int) error {
	rows, err := q.Query(ctx, `SELECT DISTINCT ON (parameter) parameter, low, high, critical_low, critical_high, version
		FROM reference.lab_ranges
		WHERE cups_code = $1 AND (sex IS NULL OR sex = $2) AND $3 BETWEEN age_min_days AND age_max_days
		ORDER BY parameter, sex NULLS LAST`, t.CUPSCode, sex, age)
	if err != nil {
		return err
	}
	defer rows.Close()
	ranges := map[string]*Range{}
	for rows.Next() {
		var p string
		var r Range
		if err := rows.Scan(&p, &r.Low, &r.High, &r.CriticalLow, &r.CriticalHigh, &r.Version); err != nil {
			return err
		}
		ranges[p] = &r
	}
	for i := range t.Parameters {
		t.Parameters[i].Range = ranges[t.Parameters[i].Code]
	}
	return rows.Err()
}

// flag dice si un valor es crítico bajo (LL), bajo (L), normal (N), alto (H)
// o crítico alto (HH). Sin rango no hay marca.
func flag(v float64, r *Range) *string {
	if r == nil || (r.Low == nil && r.High == nil) {
		return nil
	}
	f := "N"
	switch {
	case r.CriticalLow != nil && v <= *r.CriticalLow:
		f = "LL"
	case r.CriticalHigh != nil && v >= *r.CriticalHigh:
		f = "HH"
	case r.Low != nil && v < *r.Low:
		f = "L"
	case r.High != nil && v > *r.High:
		f = "H"
	}
	return &f
}

// ---------- lista de trabajo ----------

// SampleRef es la muestra vigente de una orden.
type SampleRef struct {
	ID          string    `json:"id"`
	Accession   string    `json:"accession"`
	Status      string    `json:"status"`
	CollectedAt time.Time `json:"collected_at"`
}

// WorkItem es una orden de laboratorio de la sede.
type WorkItem struct {
	OrderID         string     `json:"order_id"`
	PatientID       string     `json:"patient_id"`
	PatientName     string     `json:"patient_name"`
	PatientDocument string     `json:"patient_document"`
	CUPSCode        string     `json:"cups_code"`
	Description     string     `json:"description"`
	Area            string     `json:"area"`
	Specimen        string     `json:"specimen"`
	Container       string     `json:"container"`
	ConsentRequired bool       `json:"consent_required"`
	Priority        string     `json:"priority"`
	OrderedBy       string     `json:"ordered_by"`
	OrderedAt       time.Time  `json:"ordered_at"`
	Sample          *SampleRef `json:"sample"`
}

// Worklist devuelve las órdenes de laboratorio de la sede de las últimas dos
// semanas. Con pending, solo las que no tienen resultado validado; primero
// las urgentes y las que no tienen muestra.
func (s *Service) Worklist(ctx context.Context, pending bool) ([]WorkItem, error) {
	pr := principal(ctx)
	by, codes, err := tests(ctx, s.db, nil)
	if err != nil {
		return nil, err
	}
	orders, err := s.records.SiteOrders(ctx, pr.SiteID, codes, s.now().Add(-worklistDays*24*time.Hour))
	if err != nil {
		return nil, err
	}
	out := []WorkItem{}
	if len(orders) == 0 {
		return out, nil
	}
	ids, pids := make([]string, len(orders)), make([]string, len(orders))
	for i, o := range orders {
		ids[i], pids[i] = o.ID, o.PatientID
	}
	samples := map[string]*SampleRef{}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT order_id, id, accession, status, collected_at FROM lab.samples
			WHERE order_id = ANY($1::uuid[]) AND status <> 'rejected'`, ids)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var order string
			var r SampleRef
			if err := rows.Scan(&order, &r.ID, &r.Accession, &r.Status, &r.CollectedAt); err != nil {
				return err
			}
			samples[order] = &r
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows.Close()
		return record(ctx, tx, "lab.worklist", "site", pr.SiteID, "")
	})
	if err != nil {
		return nil, err
	}
	people, err := s.patients.Summaries(ctx, pids)
	if err != nil {
		return nil, err
	}
	for _, o := range orders {
		t := by[o.Procedure.Code]
		sm := samples[o.ID]
		if pending && sm != nil && sm.Status == "validated" {
			continue
		}
		pt := people[o.PatientID]
		out = append(out, WorkItem{OrderID: o.ID, PatientID: o.PatientID, PatientName: pt.FullName,
			PatientDocument: pt.DocumentType + " " + pt.DocumentNumber, CUPSCode: t.CUPSCode, Description: t.Description, Area: t.Area,
			Specimen: t.Specimen, Container: t.Container, ConsentRequired: t.ConsentRequired, Priority: o.Priority,
			OrderedBy: o.AuthorName, OrderedAt: o.CreatedAt, Sample: sm})
	}
	rank := func(w WorkItem) int {
		r := 0
		if w.Priority != "urgent" {
			r += 2
		}
		if w.Sample != nil {
			r++
		}
		return r
	}
	sort.SliceStable(out, func(i, j int) bool {
		if a, b := rank(out[i]), rank(out[j]); a != b {
			return a < b
		}
		return out[i].OrderedAt.Before(out[j].OrderedAt)
	})
	return out, nil
}

// ---------- muestras ----------

type CollectInput struct {
	// Quién firma el consentimiento informado, si el examen lo exige.
	ConsentBy *string `json:"consent_by"`
}

// order trae una orden de laboratorio vigente de la sede.
func (s *Service) order(ctx context.Context, id string) (records.Order, error) {
	if !httpx.ValidUUID(id) {
		return records.Order{}, errNotFound
	}
	o, site, err := s.records.OrderAt(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && site != principal(ctx).SiteID) {
		return records.Order{}, errNotFound
	}
	return o, err
}

// Collect registra la toma y recepción de la muestra de una orden y le da su
// número de accesión (L + fecha AAMMDD + consecutivo del día).
func (s *Service) Collect(ctx context.Context, orderID string, in CollectInput) (Sample, error) {
	if err := optText(&in.ConsentBy, 3, 120, "Nombre de quien consiente inválido"); err != nil {
		return Sample{}, err
	}
	o, err := s.order(ctx, orderID)
	if err != nil {
		return Sample{}, err
	}
	if o.Cancellation != nil {
		return Sample{}, conflict("La orden está anulada", o.Cancellation.Reason)
	}
	by, _, err := tests(ctx, s.db, []string{o.Procedure.Code})
	if err != nil {
		return Sample{}, err
	}
	t, ok := by[o.Procedure.Code]
	if !ok {
		return Sample{}, bad("No es un examen de laboratorio", o.Procedure.Code)
	}
	if t.ConsentRequired && in.ConsentBy == nil {
		return Sample{}, bad("Falta el consentimiento informado", "Este examen exige asesoría y el consentimiento firmado de la persona")
	}
	if !t.ConsentRequired {
		in.ConsentBy = nil
	}
	pr := principal(ctx)
	now := s.now()
	id := newID()
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('lab:order:' || $1, 0))`, o.ID); err != nil {
			return err
		}
		var live bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM lab.samples WHERE order_id = $1 AND status <> 'rejected')`, o.ID).Scan(&live); err != nil {
			return err
		}
		if live {
			return conflict("La orden ya tiene una muestra", "Si la muestra no sirve, recházala con el motivo y toma otra")
		}
		day := now.In(bogota).Format("060102")
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('lab:accession:' || $1, 0))`, day); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM lab.samples WHERE accession LIKE 'L' || $1 || '-%'`, day).Scan(&n); err != nil {
			return err
		}
		accession := fmt.Sprintf("L%s-%04d", day, n+1)
		if _, err := tx.Exec(ctx, `INSERT INTO lab.samples (id, order_id, patient_id, encounter_id, site_id, cups_code, accession, specimen,
				container, consent_by, collected_by, collected_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
			id, o.ID, o.PatientID, o.EncounterID, pr.SiteID, t.CUPSCode, accession, t.Specimen, t.Container, in.ConsentBy, pr.UserID, now); err != nil {
			return err
		}
		return record(ctx, tx, "lab.collect", "lab_sample", id, o.PatientID)
	})
	if err != nil {
		return Sample{}, err
	}
	return s.Sample(ctx, id)
}

// Reject rechaza una muestra que no sirve (hemolizada, insuficiente, mal
// rotulada); la orden queda lista para otra toma.
func (s *Service) Reject(ctx context.Context, id, reason string) (Sample, error) {
	reason = strings.TrimSpace(reason)
	if !textBetween(reason, 10, 500) {
		return Sample{}, bad("Escribe por qué se rechaza", "De 10 a 500 caracteres")
	}
	if !httpx.ValidUUID(id) {
		return Sample{}, errNotFound
	}
	pr := principal(ctx)
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var status, patient string
		err := tx.QueryRow(ctx, `SELECT status, patient_id FROM lab.samples WHERE id = $1 AND site_id = $2 FOR UPDATE`, id, pr.SiteID).
			Scan(&status, &patient)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		if status != "received" {
			return conflict("La muestra ya tiene resultado", "Un resultado se corrige con una versión nueva")
		}
		if _, err := tx.Exec(ctx, `UPDATE lab.samples SET status = 'rejected', rejected_reason = $2, rejected_by = $3, rejected_at = $4
			WHERE id = $1`, id, reason, pr.UserID, s.now()); err != nil {
			return err
		}
		return record(ctx, tx, "lab.reject", "lab_sample", id, patient)
	})
	if err != nil {
		return Sample{}, err
	}
	return s.Sample(ctx, id)
}

// Value es un valor de un resultado.
type Value struct {
	Parameter    string   `json:"parameter"`
	Name         string   `json:"name"`
	NumericValue *float64 `json:"numeric_value"`
	TextValue    *string  `json:"text_value"`
	Unit         *string  `json:"unit"`
	Low          *float64 `json:"low"`
	High         *float64 `json:"high"`
	Flag         *string  `json:"flag"`
	RangeVersion *string  `json:"range_version"`
}

// Result es una versión del resultado de una muestra.
type Result struct {
	ID                 string     `json:"id"`
	Version            int        `json:"version"`
	EnteredBy          string     `json:"entered_by"`
	EnteredAt          time.Time  `json:"entered_at"`
	Comment            *string    `json:"comment"`
	CorrectionReason   *string    `json:"correction_reason"`
	ValidatedBy        *string    `json:"validated_by"`
	ValidatedAt        *time.Time `json:"validated_at"`
	CriticalNotifiedTo *string    `json:"critical_notified_to"`
	Critical           bool       `json:"critical"`
	Values             []Value    `json:"values"`
	Isolates           []Isolate  `json:"isolates"`
	Narrative          *Narrative `json:"narrative"`
}

// Sample es una muestra con su examen, el paciente y sus resultados.
type Sample struct {
	ID              string     `json:"id"`
	OrderID         string     `json:"order_id"`
	EncounterID     string     `json:"encounter_id"`
	PatientID       string     `json:"patient_id"`
	PatientName     string     `json:"patient_name"`
	PatientDocument string     `json:"patient_document"`
	PatientSex      string     `json:"patient_sex"`
	PatientAgeDays  int        `json:"patient_age_days"`
	Accession       string     `json:"accession"`
	Status          string     `json:"status"`
	ConsentBy       *string    `json:"consent_by"`
	CollectedBy     string     `json:"collected_by"`
	CollectedAt     time.Time  `json:"collected_at"`
	RejectedReason  *string    `json:"rejected_reason"`
	RejectedAt      *time.Time `json:"rejected_at"`
	Priority        string     `json:"priority"`
	OrderedBy       string     `json:"ordered_by"`
	Indication      string     `json:"indication"`
	Test            Test       `json:"test"`
	Results         []Result   `json:"results"`
}

// Sample devuelve una muestra de la sede para laboratorio. La lectura queda
// en la bitácora.
func (s *Service) Sample(ctx context.Context, id string) (Sample, error) {
	if !httpx.ValidUUID(id) {
		return Sample{}, errNotFound
	}
	var out Sample
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var err error
		out, err = s.sample(ctx, tx, `s.id = $1 AND s.site_id = $2`, id, principal(ctx).SiteID)
		if err != nil {
			return err
		}
		return record(ctx, tx, "lab.read", "lab_sample", id, out.PatientID)
	})
	return out, err
}

func (s *Service) sample(ctx context.Context, tx pgx.Tx, where string, args ...any) (Sample, error) {
	var out Sample
	var code string
	err := tx.QueryRow(ctx, `SELECT s.id, s.order_id, s.encounter_id, s.patient_id, s.accession, s.status, s.consent_by, u.full_name,
			s.collected_at, s.rejected_reason, s.rejected_at, s.cups_code
		FROM lab.samples s JOIN identity.users u ON u.id = s.collected_by WHERE `+where, args...).
		Scan(&out.ID, &out.OrderID, &out.EncounterID, &out.PatientID, &out.Accession, &out.Status, &out.ConsentBy, &out.CollectedBy,
			&out.CollectedAt, &out.RejectedReason, &out.RejectedAt, &code)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, errNotFound
	}
	if err != nil {
		return out, err
	}
	o, _, err := s.records.OrderAt(ctx, out.OrderID)
	if err != nil {
		return out, err
	}
	out.Priority, out.OrderedBy, out.Indication = o.Priority, o.AuthorName, o.Indication
	people, err := s.patients.Summaries(ctx, []string{out.PatientID})
	if err != nil {
		return out, err
	}
	pt := people[out.PatientID]
	out.PatientName, out.PatientDocument, out.PatientSex = pt.FullName, pt.DocumentType+" "+pt.DocumentNumber, pt.Sex
	out.PatientAgeDays = ageDays(pt.BirthDate, out.CollectedAt)
	by, _, err := tests(ctx, tx, []string{code})
	if err != nil {
		return out, err
	}
	out.Test = *by[code]
	if err := withRanges(ctx, tx, &out.Test, out.PatientSex, out.PatientAgeDays); err != nil {
		return out, err
	}
	out.Results, err = results(ctx, tx, &out.Test, []string{out.ID})
	return out, err
}

// results devuelve las versiones de los resultados de unas muestras, de la
// más reciente a la más antigua.
func results(ctx context.Context, q querier, t *Test, sampleIDs []string) ([]Result, error) {
	rows, err := q.Query(ctx, `SELECT r.id, r.version, u.full_name, r.entered_at, r.comment, r.correction_reason, v.full_name,
			r.validated_at, r.critical_notified_to
		FROM lab.results r JOIN identity.users u ON u.id = r.entered_by LEFT JOIN identity.users v ON v.id = r.validated_by
		WHERE r.sample_id = ANY($1::uuid[]) ORDER BY r.version DESC`, sampleIDs)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Result, error) {
		var x Result
		err := r.Scan(&x.ID, &x.Version, &x.EnteredBy, &x.EnteredAt, &x.Comment, &x.CorrectionReason, &x.ValidatedBy,
			&x.ValidatedAt, &x.CriticalNotifiedTo)
		x.Values = []Value{}
		x.Isolates = []Isolate{}
		return x, err
	})
	if err != nil || len(list) == 0 {
		return list, err
	}
	ids := make([]string, len(list))
	by := map[string]*Result{}
	for i := range list {
		ids[i] = list[i].ID
		by[list[i].ID] = &list[i]
	}
	names := map[string]string{}
	position := map[string]int{}
	if t != nil {
		for i, p := range t.Parameters {
			names[p.Code], position[p.Code] = p.Name, i
		}
	}
	rows, err = q.Query(ctx, `SELECT result_id, parameter, numeric_value, text_value, unit, low, high, flag, range_version
		FROM lab.result_values WHERE result_id = ANY($1::uuid[])`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var rid string
		var v Value
		if err := rows.Scan(&rid, &v.Parameter, &v.NumericValue, &v.TextValue, &v.Unit, &v.Low, &v.High, &v.Flag, &v.RangeVersion); err != nil {
			return nil, err
		}
		v.Name = names[v.Parameter]
		r := by[rid]
		r.Values = append(r.Values, v)
		if v.Flag != nil && (*v.Flag == "LL" || *v.Flag == "HH") {
			r.Critical = true
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := loadReports(ctx, q, by, ids); err != nil {
		return nil, err
	}
	for i := range list {
		sort.SliceStable(list[i].Values, func(a, b int) bool {
			return position[list[i].Values[a].Parameter] < position[list[i].Values[b].Parameter]
		})
	}
	return list, rows.Err()
}

// ---------- resultados ----------

type ValueInput struct {
	Parameter string `json:"parameter"`
	Value     string `json:"value"`
}

type ResultInput struct {
	Values           []ValueInput   `json:"values"`
	Isolates         []IsolateInput `json:"isolates"`
	Narrative        *Narrative     `json:"narrative"`
	Comment          *string        `json:"comment"`
	CorrectionReason *string        `json:"correction_reason"`
}

// Enter registra el resultado de una muestra (versión preliminar). Si ya hay
// uno, la nueva versión lo reemplaza y explica por qué; uno validado sigue
// visible hasta que se valide el nuevo.
func (s *Service) Enter(ctx context.Context, id string, in ResultInput) (Sample, error) {
	if err := optText(&in.Comment, 1, 1000, "Comentario inválido"); err != nil {
		return Sample{}, err
	}
	if err := optText(&in.CorrectionReason, 10, 500, "Motivo de la corrección inválido"); err != nil {
		return Sample{}, err
	}
	if !httpx.ValidUUID(id) {
		return Sample{}, errNotFound
	}
	pr := principal(ctx)
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var status string
		if err := tx.QueryRow(ctx, `SELECT status FROM lab.samples WHERE id = $1 AND site_id = $2 FOR UPDATE`, id, pr.SiteID).
			Scan(&status); errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		} else if err != nil {
			return err
		}
		if status == "rejected" {
			return conflict("La muestra fue rechazada", "Toma otra muestra")
		}
		smp, err := s.sample(ctx, tx, `s.id = $1`, id)
		if err != nil {
			return err
		}
		version := len(smp.Results) + 1
		if version > 1 && in.CorrectionReason == nil {
			return bad("Escribe por qué cambia el resultado", "Ya hay un resultado: la versión nueva explica qué corrige")
		}
		if version == 1 {
			in.CorrectionReason = nil
		}
		given := map[string]string{}
		for _, v := range in.Values {
			given[strings.ToUpper(strings.TrimSpace(v.Parameter))] = strings.TrimSpace(v.Value)
		}
		resultID := newID()
		if _, err := tx.Exec(ctx, `INSERT INTO lab.results (id, sample_id, version, entered_by, entered_at, comment, correction_reason)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`, resultID, id, version, pr.UserID, s.now(), in.Comment, in.CorrectionReason); err != nil {
			return err
		}
		for _, p := range smp.Test.Parameters {
			raw, ok := given[p.Code]
			if !ok || raw == "" {
				return bad("Falta un valor", p.Name)
			}
			var num *float64
			var text, fl, rv *string
			var low, high *float64
			switch p.Kind {
			case "numeric":
				v, err := strconv.ParseFloat(strings.ReplaceAll(raw, ",", "."), 64)
				if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) >= 1e10 {
					return bad("Valor inválido", p.Name)
				}
				scale := math.Pow(10, float64(p.Decimals))
				v = math.Round(v*scale) / scale
				num = &v
				if p.Range != nil {
					low, high, rv = p.Range.Low, p.Range.High, &p.Range.Version
					fl = flag(v, p.Range)
				}
			default:
				if len(p.Options) > 0 {
					match := ""
					for _, o := range p.Options {
						if strings.EqualFold(o, raw) {
							match = o
						}
					}
					if match == "" {
						return bad("Valor inválido", p.Name+": "+strings.Join(p.Options, ", "))
					}
					raw = match
				} else if !textBetween(raw, 1, 200) {
					return bad("Valor inválido", p.Name)
				}
				text = &raw
			}
			if _, err := tx.Exec(ctx, `INSERT INTO lab.result_values (result_id, parameter, numeric_value, text_value, unit, low, high, flag,
				range_version) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`, resultID, p.Code, num, text, p.Unit, low, high, fl, rv); err != nil {
				return err
			}
			delete(given, p.Code)
		}
		for k := range given {
			return bad("Parámetro desconocido", k)
		}
		if err := enterReport(ctx, tx, resultID, smp.Test, in.Values, in); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE lab.samples SET status = 'preliminary' WHERE id = $1`, id); err != nil {
			return err
		}
		return record(ctx, tx, "lab.result", "lab_sample", id, smp.PatientID)
	})
	if err != nil {
		return Sample{}, err
	}
	return s.Sample(ctx, id)
}

type ValidateInput struct {
	// A quién se avisó un valor crítico (nombre y cargo).
	CriticalNotifiedTo *string `json:"critical_notified_to"`
}

// Validate valida la última versión del resultado. Si tiene valores críticos,
// exige decir a quién se avisó.
func (s *Service) Validate(ctx context.Context, id string, in ValidateInput) (Sample, error) {
	if err := optText(&in.CriticalNotifiedTo, 3, 120, "A quién se avisó: nombre inválido"); err != nil {
		return Sample{}, err
	}
	if !httpx.ValidUUID(id) {
		return Sample{}, errNotFound
	}
	pr := principal(ctx)
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var status string
		if err := tx.QueryRow(ctx, `SELECT status FROM lab.samples WHERE id = $1 AND site_id = $2 FOR UPDATE`, id, pr.SiteID).
			Scan(&status); errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		} else if err != nil {
			return err
		}
		smp, err := s.sample(ctx, tx, `s.id = $1`, id)
		if err != nil {
			return err
		}
		if len(smp.Results) == 0 || smp.Results[0].ValidatedAt != nil {
			return conflict("No hay un resultado por validar", "")
		}
		last := smp.Results[0]
		if last.Critical && in.CriticalNotifiedTo == nil {
			return bad("Hay valores críticos", "Avisa al médico tratante y escribe a quién avisaste")
		}
		if !last.Critical {
			in.CriticalNotifiedTo = nil
		}
		if _, err := tx.Exec(ctx, `UPDATE lab.results SET validated_by = $2, validated_at = $3, critical_notified_to = $4 WHERE id = $1`,
			last.ID, pr.UserID, s.now(), in.CriticalNotifiedTo); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE lab.samples SET status = 'validated' WHERE id = $1`, id); err != nil {
			return err
		}
		if last.Critical {
			if err := record(ctx, tx, "lab.critical", "lab_sample", id, smp.PatientID); err != nil {
				return err
			}
		}
		return record(ctx, tx, "lab.validate", "lab_sample", id, smp.PatientID)
	})
	if err != nil {
		return Sample{}, err
	}
	return s.Sample(ctx, id)
}

// ---------- resultados para la historia ----------

// Report es un resultado validado para el médico.
type Report struct {
	SampleID    string    `json:"sample_id"`
	OrderID     string    `json:"order_id"`
	Accession   string    `json:"accession"`
	CUPSCode    string    `json:"cups_code"`
	Description string    `json:"description"`
	Notifiable  bool      `json:"notifiable"`
	CollectedAt time.Time `json:"collected_at"`
	Result      Result    `json:"result"`
}

// PatientResults devuelve los resultados validados del paciente (la última
// versión validada de cada muestra), con las reglas de la historia.
func (s *Service) PatientResults(ctx context.Context, patientID string) ([]Report, error) {
	if !httpx.ValidUUID(patientID) {
		return nil, errNotFound
	}
	pr := principal(ctx)
	care, err := s.encounters.HasCare(ctx, pr.UserID, patientID, pr.SiteID)
	if err != nil {
		return nil, err
	}
	action := map[encounters.Care]string{encounters.CareTeam: "lab.read_results", encounters.EmergencyCare: "lab.read_results_emergency"}[care]
	if action == "" {
		action = "lab.read_denied"
	}
	out := []Report{}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := record(ctx, tx, action, "patient", patientID, patientID); err != nil {
			return err
		}
		if care == encounters.NoCare {
			return nil
		}
		rows, err := tx.Query(ctx, `SELECT id, order_id, accession, cups_code, collected_at FROM lab.samples
			WHERE patient_id = $1 AND status IN ('preliminary', 'validated') ORDER BY collected_at DESC LIMIT 100`, patientID)
		if err != nil {
			return err
		}
		type row struct {
			id, order, accession, code string
			at                         time.Time
		}
		list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
			var x row
			err := r.Scan(&x.id, &x.order, &x.accession, &x.code, &x.at)
			return x, err
		})
		if err != nil || len(list) == 0 {
			return err
		}
		codes := []string{}
		for _, x := range list {
			codes = append(codes, x.code)
		}
		by, _, err := tests(ctx, tx, codes)
		if err != nil {
			return err
		}
		for _, x := range list {
			t := by[x.code]
			rs, err := results(ctx, tx, t, []string{x.id})
			if err != nil {
				return err
			}
			for _, r := range rs {
				if r.ValidatedAt != nil {
					out = append(out, Report{SampleID: x.id, OrderID: x.order, Accession: x.accession, CUPSCode: t.CUPSCode,
						Description: t.Description, Notifiable: t.Notifiable, CollectedAt: x.at, Result: r})
					break
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if care == encounters.NoCare {
		return nil, errNoCare
	}
	return out, nil
}
