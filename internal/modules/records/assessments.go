package records

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/lfposadac/galeno/internal/platform/httpx"
)

// AssessmentInput registra una escala: los valores van en el campo de su escala.
type AssessmentInput struct {
	Scale            string         `json:"scale"`
	MeasuredAt       time.Time      `json:"measured_at"`
	SOFA             *SOFAInput     `json:"sofa"`
	ApacheII         *ApacheIIInput `json:"apache2"`
	Supersedes       *string        `json:"supersedes"`
	CorrectionReason *string        `json:"correction_reason"`
}

// Assessment es una escala registrada con su puntaje.
type Assessment struct {
	ID               string          `json:"id"`
	EncounterID      string          `json:"encounter_id"`
	Scale            string          `json:"scale"`
	Version          string          `json:"version"`
	MeasuredAt       time.Time       `json:"measured_at"`
	Inputs           json.RawMessage `json:"inputs"`
	Components       map[string]int  `json:"components"`
	Total            int             `json:"total"`
	RecordedBy       string          `json:"recorded_by"`
	RecordedByName   string          `json:"recorded_by_name"`
	RecordedAt       time.Time       `json:"recorded_at"`
	Supersedes       *string         `json:"supersedes"`
	CorrectionReason *string         `json:"correction_reason"`
	SupersededBy     *string         `json:"superseded_by"`
}

// Assess calcula y guarda una escala en una atención abierta de urgencias u
// hospitalización. La escribe un médico del equipo.
func (s *Service) Assess(ctx context.Context, encounterID string, in AssessmentInput) (Assessment, error) {
	if !httpx.ValidUUID(encounterID) {
		return Assessment{}, errNotFound
	}
	pr, _ := httpx.PrincipalFrom(ctx)
	now := s.now()
	if in.MeasuredAt.IsZero() {
		return Assessment{}, bad("Falta la fecha y hora de la medición", "measured_at")
	}
	if in.MeasuredAt.After(now.Add(time.Minute)) {
		return Assessment{}, bad("La medición no puede ser futura", "")
	}
	var reason *string
	if in.CorrectionReason != nil {
		v := strings.TrimSpace(*in.CorrectionReason)
		reason = &v
		if !textBetween(v, 10, 500) {
			return Assessment{}, bad("Explica la corrección", "Entre 10 y 500 caracteres")
		}
	}
	if (in.Supersedes == nil) != (reason == nil) {
		return Assessment{}, bad("Una corrección lleva la escala que reemplaza y su motivo", "supersedes y correction_reason")
	}
	var id string
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		patientID, err := s.canWrite(ctx, tx, encounterID, "evolution")
		if err != nil {
			return err
		}
		var scope string
		var opened time.Time
		if err := tx.QueryRow(ctx, `SELECT scope, opened_at FROM encounters.encounters WHERE id = $1`, encounterID).Scan(&scope, &opened); err != nil {
			return err
		}
		if scope == "outpatient" {
			return httpx.Errf(http.StatusConflict, "Las escalas de riesgo son de urgencias y hospitalización", "")
		}
		if in.MeasuredAt.Before(opened.Add(-24 * time.Hour)) {
			return bad("La medición es anterior a la atención", "")
		}
		var inputs any
		var components map[string]int
		var total int
		var version string
		switch in.Scale {
		case "sofa":
			if in.SOFA == nil || in.ApacheII != nil {
				return bad("Envía los valores de la SOFA", "sofa")
			}
			if err := in.SOFA.validate(); err != nil {
				return err
			}
			components, total = SOFA(*in.SOFA)
			inputs, version = in.SOFA, SOFAVersion
		case "apache2":
			if in.ApacheII == nil || in.SOFA != nil {
				return bad("Envía los valores del APACHE II", "apache2")
			}
			if err := in.ApacheII.validate(); err != nil {
				return err
			}
			found, err := s.patients.Summaries(ctx, []string{patientID})
			if err != nil {
				return err
			}
			components, total = ApacheII(*in.ApacheII, ageAt(found[patientID].BirthDate, in.MeasuredAt))
			inputs, version = in.ApacheII, ApacheIIVersion
		default:
			return bad("Escala desconocida", "sofa o apache2")
		}
		if in.Supersedes != nil {
			var scale string
			var replaced bool
			err := tx.QueryRow(ctx, `SELECT a.scale, EXISTS (SELECT 1 FROM records.assessments n WHERE n.supersedes = a.id)
				FROM records.assessments a WHERE a.id = $1 AND a.encounter_id = $2 FOR UPDATE`, *in.Supersedes, encounterID).Scan(&scale, &replaced)
			if errors.Is(err, pgx.ErrNoRows) || (err == nil && scale != in.Scale) {
				return bad("La escala que se corrige no es de esta atención", "")
			}
			if err != nil {
				return err
			}
			if replaced {
				return httpx.Errf(http.StatusConflict, "Esa escala ya fue corregida", "Corrige la versión más reciente")
			}
		}
		rawIn, _ := json.Marshal(inputs)
		rawC, _ := json.Marshal(components)
		err = tx.QueryRow(ctx, `INSERT INTO records.assessments (encounter_id, patient_id, scale, version, measured_at, inputs, components, total,
			recorded_by, recorded_at, supersedes, correction_reason) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12) RETURNING id`,
			encounterID, patientID, in.Scale, version, in.MeasuredAt, rawIn, rawC, total, pr.UserID, now, in.Supersedes, reason).Scan(&id)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return httpx.Errf(http.StatusConflict, "Esa escala ya fue corregida", "Corrige la versión más reciente")
		}
		if err != nil {
			return err
		}
		action := "records.assessment"
		if in.Supersedes != nil {
			action = "records.assessment_correct"
		}
		return recordAs(ctx, tx, action, "assessment", id, patientID)
	})
	if err != nil {
		return Assessment{}, err
	}
	list, err := s.assessments(ctx, `a.id = $1`, id)
	if err != nil {
		return Assessment{}, err
	}
	return list[0], nil
}

func (s *Service) assessments(ctx context.Context, where string, arg string) ([]Assessment, error) {
	rows, err := s.db.Query(ctx, `SELECT a.id, a.encounter_id, a.scale, a.version, a.measured_at, a.inputs, a.components, a.total,
		a.recorded_by, u.full_name, a.recorded_at, a.supersedes, a.correction_reason,
		(SELECT n.id FROM records.assessments n WHERE n.supersedes = a.id)
		FROM records.assessments a JOIN identity.users u ON u.id = a.recorded_by WHERE `+where+`
		ORDER BY a.measured_at DESC, a.recorded_at DESC`, arg)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Assessment, error) {
		var a Assessment
		var comps []byte
		err := r.Scan(&a.ID, &a.EncounterID, &a.Scale, &a.Version, &a.MeasuredAt, &a.Inputs, &comps, &a.Total,
			&a.RecordedBy, &a.RecordedByName, &a.RecordedAt, &a.Supersedes, &a.CorrectionReason, &a.SupersededBy)
		if err == nil {
			err = json.Unmarshal(comps, &a.Components)
		}
		return a, err
	})
}

// Assessments lista las escalas de la atención, de la más reciente a la más
// antigua, con las mismas reglas de lectura que la historia.
func (s *Service) Assessments(ctx context.Context, encounterID string) ([]Assessment, error) {
	if !httpx.ValidUUID(encounterID) {
		return nil, errNotFound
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
	return s.assessments(ctx, `a.encounter_id = $1`, encounterID)
}
