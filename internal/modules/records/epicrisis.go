package records

// Epicrisis: el resumen de la historia al egreso de urgencias con observación
// u hospitalización, con los datos del numeral 2.2 del anexo técnico 1 de la
// Resolución 2284 de 2023 (sustituido por la Resolución 1885 de 2024). Es una
// nota de la historia con sus propias secciones, sus diagnósticos de egreso y
// la condición al egreso. En hospitalización, la atención no se cierra sin ella.

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/lfposadac/galeno/internal/platform/httpx"
)

// Secciones de la epicrisis, en el orden del anexo técnico.
var epicrisisSections = map[string]bool{
	"reason": true, "current_illness": true, "history": true, "review_of_systems": true,
	"physical_exam": true, "vital_signs": true, "conduct": true, "course": true,
	"results": true, "therapy_justification": true, "discharge_plan": true,
}

const epicrisisList = "reason, current_illness, history, review_of_systems, physical_exam, vital_signs, conduct, course, results, therapy_justification o discharge_plan"

// Secciones sin las cuales no se firma: las que el anexo no marca como condicionales.
var epicrisisRequired = []struct{ key, label string }{
	{"reason", "el motivo de consulta"},
	{"current_illness", "la enfermedad actual"},
	{"history", "los antecedentes"},
	{"review_of_systems", "la revisión por sistemas"},
	{"physical_exam", "el examen físico"},
	{"vital_signs", "los signos vitales"},
	{"conduct", "la conducta"},
	{"discharge_plan", "el plan de manejo ambulatorio"},
}

// Discharge es la condición al egreso y los días de incapacidad, si los hay.
type Discharge struct {
	Condition      string `json:"condition"`
	IncapacityDays *int   `json:"incapacity_days"`
}

var errEpicrisisExists = httpx.Errf(http.StatusConflict, "Esta atención ya tiene epicrisis",
	"Edita el borrador o, si está firmada, corrígela")

func (in *Input) validateDischarge() error {
	if in.Kind != "epicrisis" {
		if in.Discharge != nil {
			return bad("Solo la epicrisis lleva datos de egreso", "")
		}
		return nil
	}
	if d := in.Discharge; d != nil {
		if d.Condition != "alive" && d.Condition != "dead" {
			return bad("Condición al egreso inválida", "alive o dead")
		}
		if d.IncapacityDays != nil && (*d.IncapacityDays < 1 || *d.IncapacityDays > 180) {
			return bad("Días de incapacidad inválidos", "Entre 1 y 180")
		}
		if d.Condition == "dead" && d.IncapacityDays != nil {
			return bad("Un egreso por fallecimiento no lleva incapacidad", "")
		}
	}
	return nil
}

func saveDischarge(ctx context.Context, tx pgx.Tx, noteID string, d *Discharge) error {
	if _, err := tx.Exec(ctx, `DELETE FROM records.discharges WHERE note_id = $1`, noteID); err != nil {
		return err
	}
	if d == nil {
		return nil
	}
	_, err := tx.Exec(ctx, `INSERT INTO records.discharges (note_id, condition, incapacity_days) VALUES ($1, $2, $3)`,
		noteID, d.Condition, d.IncapacityDays)
	return err
}

type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func loadDischarge(ctx context.Context, q querier, noteID string) (*Discharge, error) {
	var d Discharge
	err := q.QueryRow(ctx, `SELECT condition, incapacity_days FROM records.discharges WHERE note_id = $1`, noteID).
		Scan(&d.Condition, &d.IncapacityDays)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &d, nil
}

// epicrisisAllowed: solo en urgencias y hospitalización.
func epicrisisAllowed(ctx context.Context, tx pgx.Tx, encounterID string) error {
	var scope string
	if err := tx.QueryRow(ctx, `SELECT scope FROM encounters.encounters WHERE id = $1`, encounterID).Scan(&scope); err != nil {
		return err
	}
	if scope == "outpatient" {
		return httpx.Errf(http.StatusConflict, "La epicrisis es de urgencias y hospitalización", "En consulta externa la atención se cierra sin epicrisis")
	}
	return nil
}

// epicrisisComplete revisa, al firmar, lo que el anexo técnico exige siempre.
func epicrisisComplete(ctx context.Context, tx pgx.Tx, noteID string) error {
	var content map[string]string
	var principal, discharge bool
	if err := tx.QueryRow(ctx, `SELECT n.content,
		EXISTS (SELECT 1 FROM records.diagnoses d WHERE d.note_id = n.id AND d.role = 'principal'),
		EXISTS (SELECT 1 FROM records.discharges x WHERE x.note_id = n.id)
		FROM records.notes n WHERE n.id = $1`, noteID).Scan(&content, &principal, &discharge); err != nil {
		return err
	}
	var missing []string
	for _, r := range epicrisisRequired {
		if strings.TrimSpace(content[r.key]) == "" {
			missing = append(missing, r.label)
		}
	}
	if !principal {
		missing = append(missing, "el diagnóstico principal de egreso")
	}
	if !discharge {
		missing = append(missing, "la condición al egreso")
	}
	if len(missing) > 0 {
		return httpx.Errf(http.StatusConflict, "La epicrisis está incompleta", "Falta "+strings.Join(missing, ", "))
	}
	return nil
}

// closeCheck se registra en el cierre de atenciones: ninguna se cierra con una
// epicrisis sin firmar, y una hospitalización no se cierra sin epicrisis firmada.
func (s *Service) closeCheck(ctx context.Context, tx pgx.Tx, encounterID, scope string) error {
	var drafts, signed bool
	if err := tx.QueryRow(ctx, `SELECT
		EXISTS (SELECT 1 FROM records.notes WHERE encounter_id = $1 AND kind = 'epicrisis' AND status = 'draft'),
		EXISTS (SELECT 1 FROM records.notes WHERE encounter_id = $1 AND kind = 'epicrisis' AND status = 'signed')`,
		encounterID).Scan(&drafts, &signed); err != nil {
		return err
	}
	if drafts {
		return httpx.Errf(http.StatusConflict, "La epicrisis no está firmada", "Fírmala antes de cerrar la atención")
	}
	if scope == "inpatient" && !signed {
		return httpx.Errf(http.StatusConflict, "Falta la epicrisis", "Una hospitalización se cierra con la epicrisis firmada")
	}
	return nil
}

// EpicrisisDoc reúne lo que lleva el documento: datos de la atención y del
// paciente, diagnósticos de ingreso y la epicrisis vigente.
type EpicrisisDoc struct {
	EncounterID        string      `json:"encounter_id"`
	AdmissionNumber    *string     `json:"admission_number"`
	Scope              string      `json:"scope"`
	Service            string      `json:"service"`
	OpenedAt           time.Time   `json:"opened_at"`
	ClosedAt           *time.Time  `json:"closed_at"`
	Patient            DocPatient  `json:"patient"`
	AdmissionDiagnoses []Diagnosis `json:"admission_diagnoses"`
	Note               Note        `json:"note"`
	AuthorRethus       *string     `json:"author_rethus"`
	// Documento de quien firma (tipo y número), si está registrado.
	AuthorDocument *string `json:"author_document"`
}

// DocPatient son los datos de identificación del paciente en el documento.
type DocPatient struct {
	FullName       string `json:"full_name"`
	DocumentType   string `json:"document_type"`
	DocumentNumber string `json:"document_number"`
	Sex            string `json:"sex"`
	// Edad en años cumplidos al ingreso.
	AgeYears int `json:"age_years"`
}

// Epicrisis devuelve el documento de la epicrisis firmada vigente de la
// atención, con las mismas reglas de lectura que la historia.
func (s *Service) Epicrisis(ctx context.Context, encounterID string) (EpicrisisDoc, error) {
	pr, _ := httpx.PrincipalFrom(ctx)
	var d EpicrisisDoc
	var patientID string
	err := s.db.QueryRow(ctx, `SELECT id, patient_id, admission_number, scope, service, opened_at, closed_at
		FROM encounters.encounters WHERE id = $1 AND site_id = $2`, encounterID, pr.SiteID).
		Scan(&d.EncounterID, &patientID, &d.AdmissionNumber, &d.Scope, &d.Service, &d.OpenedAt, &d.ClosedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return d, errNotFound
	}
	if err != nil {
		return d, err
	}
	var noteID string
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT n.id FROM records.notes n WHERE n.encounter_id = $1 AND n.kind = 'epicrisis'
			AND n.status = 'signed' AND NOT EXISTS (SELECT 1 FROM records.notes r WHERE r.supersedes = n.id AND r.status = 'signed')
			ORDER BY n.signed_at DESC LIMIT 1`, encounterID).Scan(&noteID)
		if errors.Is(err, pgx.ErrNoRows) {
			noteID = ""
		} else if err != nil {
			return err
		}
		return s.readable(ctx, tx, patientID, noteID)
	})
	if err != nil {
		return d, err
	}
	if noteID == "" {
		return d, httpx.Errf(http.StatusNotFound, "Aún no hay epicrisis firmada", "")
	}
	if d.Note, err = s.load(ctx, noteID); err != nil {
		return d, err
	}
	found, err := s.patients.Summaries(ctx, []string{patientID})
	if err != nil {
		return d, err
	}
	p := found[patientID]
	d.Patient = DocPatient{FullName: p.FullName, DocumentType: p.DocumentType, DocumentNumber: p.DocumentNumber, Sex: p.Sex,
		AgeYears: ageAt(p.BirthDate, d.OpenedAt)}
	// Diagnósticos de ingreso: los de la primera nota de consulta firmada vigente.
	var admission string
	err = s.db.QueryRow(ctx, `SELECT n.id FROM records.notes n WHERE n.encounter_id = $1 AND n.kind = 'consultation'
		AND n.status = 'signed' AND n.supersedes IS NULL ORDER BY n.signed_at LIMIT 1`, encounterID).Scan(&admission)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		d.AdmissionDiagnoses = []Diagnosis{}
	case err != nil:
		return d, err
	default:
		// La versión vigente de esa nota, si fue corregida.
		if err := s.db.QueryRow(ctx, `WITH RECURSIVE chain AS (
				SELECT id, 0 AS depth FROM records.notes WHERE id = $1
				UNION ALL SELECT r.id, c.depth + 1 FROM records.notes r JOIN chain c ON r.supersedes = c.id WHERE r.status = 'signed')
			SELECT id FROM chain ORDER BY depth DESC LIMIT 1`, admission).Scan(&admission); err != nil {
			return d, err
		}
		n, err := s.load(ctx, admission)
		if err != nil {
			return d, err
		}
		d.AdmissionDiagnoses = n.Diagnoses
	}
	if err := s.db.QueryRow(ctx, `SELECT rethus, CASE WHEN document_type IS NULL THEN NULL ELSE document_type || ' ' || document_number END
		FROM encounters.practitioners WHERE user_id = $1`, d.Note.AuthorID).Scan(&d.AuthorRethus, &d.AuthorDocument); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return d, err
	}
	return d, nil
}

// ageAt son los años cumplidos en una fecha (fecha civil de Colombia).
func ageAt(birth string, at time.Time) int {
	b, err := time.Parse(time.DateOnly, birth)
	if err != nil {
		return 0
	}
	bogota := time.FixedZone("COT", -5*3600)
	t := at.In(bogota)
	years := t.Year() - b.Year()
	if t.Month() < b.Month() || (t.Month() == b.Month() && t.Day() < b.Day()) {
		years--
	}
	return years
}
