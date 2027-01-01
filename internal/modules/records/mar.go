package records

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/lfposadac/galeno/internal/platform/httpx"
)

// Kárdex: la administración de los medicamentos formulados en una atención de
// hospitalización o urgencias. La dosis k de un ítem se programa a la hora de
// la fórmula más k veces su frecuencia, mientras dure el tratamiento.

// OnTimeWindow es el margen alrededor de la hora programada en que una dosis
// cuenta como a tiempo; fuera de él el kárdex la muestra tarde. Es una
// convención de la institución, no una norma.
const OnTimeWindow = time.Hour

var notGivenReasons = map[string]bool{"refused": true, "npo": true, "unavailable": true, "held": true, "absent": true, "other": true}

// AdministrationInput registra una dosis: dada (hora y dosis) o no dada (motivo).
type AdministrationInput struct {
	DoseNumber       int        `json:"dose_number"`
	Status           string     `json:"status"`
	GivenAt          *time.Time `json:"given_at"`
	DoseGiven        *string    `json:"dose_given"`
	Reason           *string    `json:"reason"`
	Notes            *string    `json:"notes"`
	CorrectionReason *string    `json:"correction_reason"`
}

// Administration es el registro vigente de una dosis.
type Administration struct {
	ID               string     `json:"id"`
	Status           string     `json:"status"`
	GivenAt          *time.Time `json:"given_at"`
	DoseGiven        *string    `json:"dose_given"`
	Reason           *string    `json:"reason"`
	Notes            *string    `json:"notes"`
	RecordedBy       string     `json:"recorded_by"`
	RecordedByName   string     `json:"recorded_by_name"`
	RecordedAt       time.Time  `json:"recorded_at"`
	Supersedes       *string    `json:"supersedes"`
	CorrectionReason *string    `json:"correction_reason"`
}

// Dose es una dosis programada y su estado.
type Dose struct {
	Number      int             `json:"number"`
	ScheduledAt time.Time       `json:"scheduled_at"`
	State       string          `json:"state"` // given, late, not_given, due, overdue, pending
	Record      *Administration `json:"record"`
	Corrections int             `json:"corrections"`
}

// KardexItem es un medicamento formulado con sus dosis en la ventana.
type KardexItem struct {
	PrescriptionID string    `json:"prescription_id"`
	Line           int       `json:"line"`
	DCI            string    `json:"dci"`
	Concentration  string    `json:"concentration"`
	Form           string    `json:"form"`
	Route          string    `json:"route"`
	Dose           string    `json:"dose"`
	FrequencyHours int       `json:"frequency_hours"`
	DurationDays   int       `json:"duration_days"`
	StartsAt       time.Time `json:"starts_at"`
	EndsAt         time.Time `json:"ends_at"`
	PrescriberName string    `json:"prescriber_name"`
	TotalDoses     int       `json:"total_doses"`
	Doses          []Dose    `json:"doses"`
}

func (in *AdministrationInput) validate(now, scheduled time.Time) error {
	trim := func(p **string) {
		if *p != nil {
			v := strings.TrimSpace(**p)
			if v == "" {
				*p = nil
			} else {
				*p = &v
			}
		}
	}
	trim(&in.DoseGiven)
	trim(&in.Reason)
	trim(&in.Notes)
	trim(&in.CorrectionReason)
	if in.Notes != nil && !textBetween(*in.Notes, 1, 500) {
		return bad("Nota demasiado larga", "Hasta 500 caracteres")
	}
	switch in.Status {
	case "given":
		if in.GivenAt == nil {
			return bad("Falta la hora en que se administró", "given_at")
		}
		if in.GivenAt.After(now.Add(time.Minute)) {
			return bad("La hora de administración no puede ser futura", "")
		}
		if in.GivenAt.Before(scheduled.Add(-2 * time.Hour)) {
			return bad("Esa hora es muy anterior a la dosis programada", "Hasta dos horas antes")
		}
		if in.DoseGiven == nil || !textBetween(*in.DoseGiven, 1, 60) {
			return bad("Escribe la dosis administrada", "Hasta 60 caracteres")
		}
		if in.Reason != nil {
			return bad("Una dosis dada no lleva motivo de omisión", "")
		}
	case "not_given":
		if in.GivenAt != nil || in.DoseGiven != nil {
			return bad("Una dosis no dada no lleva hora ni dosis", "")
		}
		if in.Reason == nil || !notGivenReasons[*in.Reason] {
			return bad("Elige por qué no se administró", "refused, npo, unavailable, held, absent u other")
		}
		if *in.Reason == "other" && in.Notes == nil {
			return bad("Describe el motivo en la nota", "")
		}
		if scheduled.After(now.Add(OnTimeWindow)) && *in.Reason != "held" {
			return bad("Esa dosis todavía no toca", "Solo se puede suspender por orden médica antes de su hora")
		}
	default:
		return bad("Estado inválido", "given o not_given")
	}
	return nil
}

// item lee un ítem formulado de una atención de la sede, con su agenda.
type itemRow struct {
	encounterID, patientID, scope, status string
	created                               time.Time
	frequency, duration                   int
	cancelled                             bool
}

func (s *Service) itemRow(ctx context.Context, q pgx.Tx, prescriptionID string, line int) (itemRow, error) {
	pr, _ := httpx.PrincipalFrom(ctx)
	var r itemRow
	err := q.QueryRow(ctx, `SELECT p.encounter_id, p.patient_id, e.scope, e.status, p.created_at, i.frequency_hours, i.duration_days,
			EXISTS (SELECT 1 FROM records.cancellations x WHERE x.target_type = 'prescription' AND x.target_id = p.id)
		FROM records.prescriptions p JOIN records.prescription_items i ON i.prescription_id = p.id
		JOIN encounters.encounters e ON e.id = p.encounter_id
		WHERE p.id = $1 AND i.line = $2 AND e.site_id = $3`, prescriptionID, line, pr.SiteID).
		Scan(&r.encounterID, &r.patientID, &r.scope, &r.status, &r.created, &r.frequency, &r.duration, &r.cancelled)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, errNotFound
	}
	return r, err
}

func totalDoses(frequencyHours, durationDays int) int {
	n := durationDays * 24 / frequencyHours
	if durationDays*24%frequencyHours != 0 {
		n++
	}
	return n
}

// Administer registra una dosis (o corrige su registro vigente si trae
// correction_reason). Pide permiso de enfermería y estar en el equipo.
func (s *Service) Administer(ctx context.Context, prescriptionID string, line int, in AdministrationInput) (Administration, error) {
	if !httpx.ValidUUID(prescriptionID) {
		return Administration{}, errNotFound
	}
	pr, _ := httpx.PrincipalFrom(ctx)
	now := s.now()
	var id string
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		it, err := s.itemRow(ctx, tx, prescriptionID, line)
		if err != nil {
			return err
		}
		if _, err := s.canWrite(ctx, tx, it.encounterID, "nursing"); err != nil {
			return err
		}
		if it.scope != "inpatient" && it.scope != "emergency" {
			return httpx.Errf(http.StatusConflict, "El kárdex es de hospitalización y urgencias", "")
		}
		if it.cancelled {
			return httpx.Errf(http.StatusConflict, "La fórmula está anulada", "")
		}
		if in.DoseNumber < 0 || in.DoseNumber >= totalDoses(it.frequency, it.duration) {
			return bad("Esa dosis no está en el tratamiento", "")
		}
		scheduled := it.created.Add(time.Duration(in.DoseNumber*it.frequency) * time.Hour)
		if err := in.validate(now, scheduled); err != nil {
			return err
		}
		// La dosis se bloquea: dos registros a la vez no pasan.
		var current *string
		err = tx.QueryRow(ctx, `SELECT a.id FROM records.administrations a WHERE a.prescription_id = $1 AND a.line = $2 AND a.dose_number = $3
			AND NOT EXISTS (SELECT 1 FROM records.administrations n WHERE n.supersedes = a.id) FOR UPDATE`, prescriptionID, line, in.DoseNumber).Scan(&current)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		action := "records.administration"
		switch {
		case current == nil && in.CorrectionReason != nil:
			return bad("No hay registro que corregir", "")
		case current != nil && in.CorrectionReason == nil:
			return httpx.Errf(http.StatusConflict, "Esa dosis ya está registrada", "Para cambiarla, corrígela con el motivo")
		case in.CorrectionReason != nil:
			if !textBetween(*in.CorrectionReason, 10, 500) {
				return bad("Escribe el motivo de la corrección", "Entre 10 y 500 caracteres")
			}
			action = "records.administration_correct"
		}
		err = tx.QueryRow(ctx, `INSERT INTO records.administrations (prescription_id, line, dose_number, encounter_id, patient_id, scheduled_at,
				status, given_at, dose_given, reason, notes, recorded_by, recorded_at, supersedes, correction_reason)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15) RETURNING id`,
			prescriptionID, line, in.DoseNumber, it.encounterID, it.patientID, scheduled, in.Status, in.GivenAt, in.DoseGiven, in.Reason, in.Notes,
			pr.UserID, now, current, in.CorrectionReason).Scan(&id)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return httpx.Errf(http.StatusConflict, "Esa dosis ya está registrada", "")
		}
		if err != nil {
			return err
		}
		return audited(ctx, tx, action, "administration", id, it.patientID)
	})
	if err != nil {
		return Administration{}, err
	}
	return s.administration(ctx, id)
}

func (s *Service) administration(ctx context.Context, id string) (Administration, error) {
	var a Administration
	err := s.db.QueryRow(ctx, `SELECT a.id, a.status, a.given_at, a.dose_given, a.reason, a.notes, a.recorded_by, u.full_name, a.recorded_at,
			a.supersedes, a.correction_reason
		FROM records.administrations a JOIN identity.users u ON u.id = a.recorded_by WHERE a.id = $1`, id).
		Scan(&a.ID, &a.Status, &a.GivenAt, &a.DoseGiven, &a.Reason, &a.Notes, &a.RecordedBy, &a.RecordedByName, &a.RecordedAt,
			&a.Supersedes, &a.CorrectionReason)
	return a, err
}

// Kardex devuelve los medicamentos formulados en la atención y sus dosis entre
// `from` y `to`, a quien puede leer la historia del paciente.
func (s *Service) Kardex(ctx context.Context, encounterID string, from, to time.Time) ([]KardexItem, error) {
	if !httpx.ValidUUID(encounterID) {
		return nil, errNotFound
	}
	if !to.After(from) || to.Sub(from) > 7*24*time.Hour {
		return nil, bad("Ventana inválida", "Hasta 7 días")
	}
	pr, _ := httpx.PrincipalFrom(ctx)
	var patientID string
	err := s.db.QueryRow(ctx, `SELECT patient_id FROM encounters.encounters WHERE id = $1 AND site_id = $2`, encounterID, pr.SiteID).Scan(&patientID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	if err := s.inTx(ctx, func(tx pgx.Tx) error { return s.readable(ctx, tx, patientID, "") }); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT p.id, i.line, i.dci, i.concentration, i.form, i.route, i.dose, i.frequency_hours, i.duration_days,
			p.created_at, p.prescriber_name
		FROM records.prescriptions p JOIN records.prescription_items i ON i.prescription_id = p.id
		WHERE p.encounter_id = $1
		  AND NOT EXISTS (SELECT 1 FROM records.cancellations x WHERE x.target_type = 'prescription' AND x.target_id = p.id)
		ORDER BY p.created_at, i.line`, encounterID)
	if err != nil {
		return nil, err
	}
	items, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (KardexItem, error) {
		var k KardexItem
		err := r.Scan(&k.PrescriptionID, &k.Line, &k.DCI, &k.Concentration, &k.Form, &k.Route, &k.Dose, &k.FrequencyHours,
			&k.DurationDays, &k.StartsAt, &k.PrescriberName)
		return k, err
	})
	if err != nil {
		return nil, err
	}
	// Registros vigentes de la atención y cuántas veces se corrigió cada dosis.
	type key struct {
		p    string
		l, n int
	}
	records := map[key]*Administration{}
	corrections := map[key]int{}
	arows, err := s.db.Query(ctx, `SELECT a.prescription_id, a.line, a.dose_number, a.id, a.status, a.given_at, a.dose_given, a.reason, a.notes,
			a.recorded_by, u.full_name, a.recorded_at, a.supersedes, a.correction_reason,
			EXISTS (SELECT 1 FROM records.administrations n WHERE n.supersedes = a.id)
		FROM records.administrations a JOIN identity.users u ON u.id = a.recorded_by WHERE a.encounter_id = $1`, encounterID)
	if err != nil {
		return nil, err
	}
	for arows.Next() {
		var k key
		var a Administration
		var replaced bool
		if err := arows.Scan(&k.p, &k.l, &k.n, &a.ID, &a.Status, &a.GivenAt, &a.DoseGiven, &a.Reason, &a.Notes, &a.RecordedBy,
			&a.RecordedByName, &a.RecordedAt, &a.Supersedes, &a.CorrectionReason, &replaced); err != nil {
			arows.Close()
			return nil, err
		}
		if a.Supersedes != nil {
			corrections[k]++
		}
		if !replaced {
			rec := a
			records[k] = &rec
		}
	}
	arows.Close()
	if err := arows.Err(); err != nil {
		return nil, err
	}
	now := s.now()
	for i := range items {
		k := &items[i]
		k.TotalDoses = totalDoses(k.FrequencyHours, k.DurationDays)
		k.EndsAt = k.StartsAt.Add(time.Duration(k.DurationDays*24) * time.Hour)
		k.Doses = []Dose{}
		step := time.Duration(k.FrequencyHours) * time.Hour
		for n := 0; n < k.TotalDoses; n++ {
			at := k.StartsAt.Add(time.Duration(n) * step)
			if at.Before(from) || !at.Before(to) {
				continue
			}
			d := Dose{Number: n, ScheduledAt: at, Record: records[key{k.PrescriptionID, k.Line, n}], Corrections: corrections[key{k.PrescriptionID, k.Line, n}]}
			d.State = doseState(d, now)
			k.Doses = append(k.Doses, d)
		}
	}
	return items, nil
}

// doseState: dada (a tiempo o tarde), no dada, o sin registro: pendiente,
// toca ahora (dentro del margen) o atrasada.
func doseState(d Dose, now time.Time) string {
	if r := d.Record; r != nil {
		if r.Status == "not_given" {
			return "not_given"
		}
		if r.GivenAt.Sub(d.ScheduledAt) > OnTimeWindow {
			return "late"
		}
		return "given"
	}
	switch {
	case now.Before(d.ScheduledAt.Add(-OnTimeWindow)):
		return "pending"
	case now.After(d.ScheduledAt.Add(OnTimeWindow)):
		return "overdue"
	default:
		return "due"
	}
}
