package encounters

import (
	"context"
	"errors"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/lfposadac/galeno/internal/modules/access"
	"github.com/lfposadac/galeno/internal/platform/audit"
	"github.com/lfposadac/galeno/internal/platform/httpx"
)

// Triage de urgencias según la Resolución 5596 de 2015 (docs/normativa.md):
// cinco categorías de mayor a menor riesgo. La I es atención inmediata y la II
// no debe pasar de 30 minutos (art. 5); para la III, IV y V la institución
// fija tiempos promedio por sede (art. 6.4). Los momentos que se guardan
// (ingreso, triage, consulta médica) son los que pide la Resolución 373 de 2026.

// TriageIIMaxWait es el tiempo máximo de atención del triage II (art. 5.2).
const TriageIIMaxWait = 30 * time.Minute

// Vitals son los signos vitales tomados al clasificar; todos opcionales.
type Vitals struct {
	HeartRate    *int     `json:"heart_rate"`
	RespRate     *int     `json:"resp_rate"`
	Systolic     *int     `json:"systolic_mmhg"`
	Diastolic    *int     `json:"diastolic_mmhg"`
	TemperatureC *float64 `json:"temperature_c"`
	SpO2         *int     `json:"spo2"`
	Pain         *int     `json:"pain"`
	Glasgow      *int     `json:"glasgow"`
}

// Triage es una clasificación. Una reclasificación apunta a la anterior.
type Triage struct {
	ID             string    `json:"id"`
	EncounterID    string    `json:"encounter_id"`
	Level          int       `json:"level"`
	Reason         string    `json:"reason"`
	Vitals         Vitals    `json:"vitals"`
	ClassifiedBy   string    `json:"classified_by"`
	ClassifierName string    `json:"classified_by_name"`
	ClassifiedAt   time.Time `json:"classified_at"`
	Supersedes     *string   `json:"supersedes"`
}

// TriageInput es lo que se registra al clasificar.
type TriageInput struct {
	Level  int    `json:"level"`
	Reason string `json:"reason"`
	Vitals Vitals `json:"vitals"`
}

type vitalRange struct {
	name     string
	value    *int
	min, max int
}

func validateTriage(in *TriageInput) error {
	in.Reason = strings.TrimSpace(in.Reason)
	if in.Level < 1 || in.Level > 5 {
		return bad("Categoría de triage inválida", "De I a V (Resolución 5596 de 2015)")
	}
	if n := utf8.RuneCountInString(in.Reason); n < 3 || n > 500 {
		return bad("Escribe el motivo de consulta", "Entre 3 y 500 caracteres")
	}
	v := in.Vitals
	for _, r := range []vitalRange{
		{"Frecuencia cardiaca", v.HeartRate, 20, 250}, {"Frecuencia respiratoria", v.RespRate, 4, 80},
		{"Presión sistólica", v.Systolic, 40, 300}, {"Presión diastólica", v.Diastolic, 20, 200},
		{"Saturación de oxígeno", v.SpO2, 50, 100}, {"Dolor", v.Pain, 0, 10}, {"Glasgow", v.Glasgow, 3, 15},
	} {
		if r.value != nil && (*r.value < r.min || *r.value > r.max) {
			return bad(r.name+" fuera de rango", "")
		}
	}
	if t := v.TemperatureC; t != nil {
		if math.IsNaN(*t) || *t < 30 || *t > 45 {
			return bad("Temperatura fuera de rango", "Entre 30 y 45 °C")
		}
		r := math.Round(*t*10) / 10
		v.TemperatureC = &r
	}
	if v.Systolic != nil && v.Diastolic != nil && *v.Diastolic >= *v.Systolic {
		return bad("La presión diastólica debe ser menor que la sistólica", "")
	}
	in.Vitals = v
	return nil
}

// Classify registra el triage de una atención de urgencias abierta y aún no
// atendida, en la sede de la petición. Quien clasifica entra al equipo de la
// atención (rol triage): queda con relación de cuidado y en la bitácora.
func (s *Service) Classify(ctx context.Context, encounterID string, in TriageInput) (Triage, error) {
	if err := validateTriage(&in); err != nil {
		return Triage{}, err
	}
	pr, _ := httpx.PrincipalFrom(ctx)
	var id string
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var patient, scope, status string
		var attended *time.Time
		err := tx.QueryRow(ctx, `SELECT patient_id, scope, status, attended_at FROM encounters.encounters
			WHERE id = $1 AND site_id = $2 FOR UPDATE`, encounterID, pr.SiteID).Scan(&patient, &scope, &status, &attended)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		switch {
		case scope != "emergency":
			return httpx.Errf(http.StatusConflict, "El triage es solo para urgencias", "")
		case status != "open":
			return httpx.Errf(http.StatusConflict, "La atención no está abierta", "")
		case attended != nil:
			return httpx.Errf(http.StatusConflict, "El paciente ya está en consulta médica", "El triage se reclasifica mientras espera")
		}
		var previous *string
		err = tx.QueryRow(ctx, `SELECT t.id FROM encounters.triage t WHERE t.encounter_id = $1
			AND NOT EXISTS (SELECT 1 FROM encounters.triage n WHERE n.supersedes = t.id)`, encounterID).Scan(&previous)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		v := in.Vitals
		err = tx.QueryRow(ctx, `INSERT INTO encounters.triage (encounter_id, level, reason, heart_rate, resp_rate, systolic_mmhg,
			diastolic_mmhg, temperature_c, spo2, pain, glasgow, classified_by, classified_at, supersedes)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14) RETURNING id`,
			encounterID, in.Level, in.Reason, v.HeartRate, v.RespRate, v.Systolic, v.Diastolic, v.TemperatureC, v.SpO2, v.Pain,
			v.Glasgow, pr.UserID, s.now(), previous).Scan(&id)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO encounters.care_team (encounter_id, user_id, role, added_by, added_at)
			SELECT $1, $2, 'triage', $2, $3 WHERE NOT EXISTS (SELECT 1 FROM encounters.care_team
			WHERE encounter_id = $1 AND user_id = $2 AND removed_at IS NULL)`, encounterID, pr.UserID, s.now()); err != nil {
			return err
		}
		action := "encounters.triage"
		if previous != nil {
			action = "encounters.retriage"
		}
		return record(ctx, tx, audit.Event{Action: action, ResourceType: "triage", ResourceID: id, PatientID: patient})
	})
	if err != nil {
		return Triage{}, err
	}
	return s.triageByID(ctx, id)
}

const triageCols = `t.id, t.encounter_id, t.level, t.reason, t.heart_rate, t.resp_rate, t.systolic_mmhg, t.diastolic_mmhg,
	t.temperature_c::float8, t.spo2, t.pain, t.glasgow, t.classified_by, u.full_name, t.classified_at, t.supersedes`

const triageFrom = ` FROM encounters.triage t JOIN identity.users u ON u.id = t.classified_by`

func scanTriage(row pgx.Row) (Triage, error) {
	var t Triage
	v := &t.Vitals
	var hr, rr, sys, dia, spo2, pain, gcs *int16
	err := row.Scan(&t.ID, &t.EncounterID, &t.Level, &t.Reason, &hr, &rr, &sys, &dia, &v.TemperatureC, &spo2, &pain, &gcs,
		&t.ClassifiedBy, &t.ClassifierName, &t.ClassifiedAt, &t.Supersedes)
	widen := func(p *int16) *int {
		if p == nil {
			return nil
		}
		x := int(*p)
		return &x
	}
	v.HeartRate, v.RespRate, v.Systolic, v.Diastolic = widen(hr), widen(rr), widen(sys), widen(dia)
	v.SpO2, v.Pain, v.Glasgow = widen(spo2), widen(pain), widen(gcs)
	return t, err
}

func (s *Service) triageByID(ctx context.Context, id string) (Triage, error) {
	return scanTriage(s.db.QueryRow(ctx, `SELECT `+triageCols+triageFrom+` WHERE t.id = $1`, id))
}

// TriageHistory devuelve las clasificaciones de una atención, la más reciente
// primero. Es historia clínica: pide relación de cuidado y queda en la bitácora.
func (s *Service) TriageHistory(ctx context.Context, encounterID string) ([]Triage, error) {
	e, err := s.View(ctx, encounterID)
	if err != nil {
		return nil, err
	}
	pr, _ := httpx.PrincipalFrom(ctx)
	care, err := s.HasCare(ctx, pr.UserID, e.PatientID, pr.SiteID)
	if err != nil {
		return nil, err
	}
	action := map[Care]string{CareTeam: "encounters.triage_read", EmergencyCare: "encounters.triage_read_emergency"}[care]
	if action == "" {
		if err := s.auditOnly(ctx, "encounters.triage_read_denied", encounterID, e.PatientID); err != nil {
			return nil, err
		}
		return nil, httpx.Errf(http.StatusForbidden, "No tienes relación de cuidado con este paciente", "")
	}
	if err := s.auditOnly(ctx, action, encounterID, e.PatientID); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+triageCols+triageFrom+` WHERE t.encounter_id = $1 ORDER BY t.classified_at DESC`, encounterID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Triage, error) { return scanTriage(r) })
}

func (s *Service) auditOnly(ctx context.Context, action, encounterID, patientID string) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		return record(ctx, tx, audit.Event{Action: action, ResourceType: "encounter", ResourceID: encounterID, PatientID: patientID})
	})
}

// Attend marca el inicio de la consulta médica tras el triage (Res. 373 de
// 2026). Lo hace un profesional que escribe historia clínica y está en el
// equipo de la atención; si no lo está, entra como interconsultante.
func (s *Service) Attend(ctx context.Context, encounterID string) (Encounter, error) {
	pr, _ := httpx.PrincipalFrom(ctx)
	ok, err := s.access.Can(ctx, pr.UserID, pr.SiteID, access.ClinicalWrite)
	if err != nil {
		return Encounter{}, err
	}
	if !ok {
		return Encounter{}, access.ErrForbidden
	}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var patient, scope, status string
		var attended *time.Time
		var triaged bool
		err := tx.QueryRow(ctx, `SELECT patient_id, scope, status, attended_at,
			EXISTS (SELECT 1 FROM encounters.triage t WHERE t.encounter_id = e.id)
			FROM encounters.encounters e WHERE id = $1 AND site_id = $2 FOR UPDATE`, encounterID, pr.SiteID).
			Scan(&patient, &scope, &status, &attended, &triaged)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		switch {
		case scope != "emergency" || status != "open":
			return httpx.Errf(http.StatusConflict, "Solo una atención de urgencias abierta", "")
		case !triaged:
			return httpx.Errf(http.StatusConflict, "Primero se clasifica en triage", "")
		case attended != nil:
			return httpx.Errf(http.StatusConflict, "La consulta ya comenzó", "")
		}
		if _, err := tx.Exec(ctx, `UPDATE encounters.encounters SET attended_at = $2, attended_by = $3 WHERE id = $1`,
			encounterID, s.now(), pr.UserID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO encounters.care_team (encounter_id, user_id, role, added_by, added_at)
			SELECT $1, $2, 'consultant', $2, $3 WHERE NOT EXISTS (SELECT 1 FROM encounters.care_team
			WHERE encounter_id = $1 AND user_id = $2 AND removed_at IS NULL)`, encounterID, pr.UserID, s.now()); err != nil {
			return err
		}
		return record(ctx, tx, audit.Event{Action: "encounters.attend", ResourceType: "encounter", ResourceID: encounterID, PatientID: patient})
	})
	if err != nil {
		return Encounter{}, err
	}
	return s.Get(ctx, encounterID)
}

// Targets son los tiempos de atención por categoría, en minutos. I y II los
// fija la resolución; III, IV y V la institución (null si aún no los fijó).
type Targets struct {
	SiteID    string     `json:"site_id"`
	Level3    *int       `json:"level3_minutes"`
	Level4    *int       `json:"level4_minutes"`
	Level5    *int       `json:"level5_minutes"`
	UpdatedAt *time.Time `json:"updated_at"`
}

func (t Targets) forLevel(level int) *time.Duration {
	var m *int
	switch level {
	case 1:
		d := time.Duration(0)
		return &d
	case 2:
		d := TriageIIMaxWait
		return &d
	case 3:
		m = t.Level3
	case 4:
		m = t.Level4
	case 5:
		m = t.Level5
	}
	if m == nil {
		return nil
	}
	d := time.Duration(*m) * time.Minute
	return &d
}

func (s *Service) Targets(ctx context.Context, siteID string) (Targets, error) {
	t := Targets{SiteID: siteID}
	var l3, l4, l5 int16
	err := s.db.QueryRow(ctx, `SELECT level3_minutes, level4_minutes, level5_minutes, updated_at
		FROM encounters.triage_targets WHERE site_id = $1`, siteID).Scan(&l3, &l4, &l5, &t.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, nil
	}
	a, b, c := int(l3), int(l4), int(l5)
	t.Level3, t.Level4, t.Level5 = &a, &b, &c
	return t, err
}

// SiteTargets devuelve los tiempos de una sede para quien administra sedes,
// que no trabaja en una sede en particular.
func (s *Service) SiteTargets(ctx context.Context, siteID string) (Targets, error) {
	if !httpx.ValidUUID(siteID) {
		return Targets{}, errNotFound
	}
	var exists bool
	if err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM platform.sites WHERE id = $1)`, siteID).Scan(&exists); err != nil {
		return Targets{}, err
	}
	if !exists {
		return Targets{}, errNotFound
	}
	return s.Targets(ctx, siteID)
}

// SetTargets fija los tiempos promedio de la sede para III, IV y V.
func (s *Service) SetTargets(ctx context.Context, in Targets) (Targets, error) {
	pr, _ := httpx.PrincipalFrom(ctx)
	if !httpx.ValidUUID(in.SiteID) {
		return Targets{}, errNotFound
	}
	if in.Level3 == nil || in.Level4 == nil || in.Level5 == nil {
		return Targets{}, bad("Faltan tiempos", "Para las categorías III, IV y V")
	}
	for _, m := range []int{*in.Level3, *in.Level4, *in.Level5} {
		if m < 1 || m > 1440 {
			return Targets{}, bad("Tiempo fuera de rango", "Entre 1 y 1440 minutos")
		}
	}
	if *in.Level3 > *in.Level4 || *in.Level4 > *in.Level5 {
		return Targets{}, bad("Los tiempos van de menor a mayor", "III ≤ IV ≤ V: a menor riesgo, más espera")
	}
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO encounters.triage_targets (site_id, level3_minutes, level4_minutes, level5_minutes,
			updated_by, updated_at) VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT (site_id) DO UPDATE SET level3_minutes = $2,
			level4_minutes = $3, level5_minutes = $4, updated_by = $5, updated_at = $6`,
			in.SiteID, *in.Level3, *in.Level4, *in.Level5, pr.UserID, s.now()); err != nil {
			return err
		}
		return record(ctx, tx, audit.Event{Action: "encounters.triage_targets", ResourceType: "site", ResourceID: in.SiteID,
			SiteID: in.SiteID})
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" {
		return Targets{}, httpx.Errf(http.StatusNotFound, "Sede no encontrada", "")
	}
	if err != nil {
		return Targets{}, err
	}
	return s.Targets(ctx, in.SiteID)
}

// Waiting es un paciente en la sala de espera de urgencias. No lleva el
// motivo ni los signos vitales: eso es historia clínica y se lee con relación
// de cuidado. Sí la categoría y los tiempos, que el tablero necesita.
type Waiting struct {
	EncounterID     string     `json:"encounter_id"`
	AdmissionNumber string     `json:"admission_number"`
	Patient         PatientRef `json:"patient"`
	ArrivedAt       time.Time  `json:"arrived_at"`
	Level           *int       `json:"level"`
	ClassifiedAt    *time.Time `json:"classified_at"`
	// WaitingMinutes cuenta desde el triage (o desde el ingreso, sin triage).
	WaitingMinutes int  `json:"waiting_minutes"`
	TargetMinutes  *int `json:"target_minutes"`
	Overdue        bool `json:"overdue"`
}

// Queue devuelve las atenciones de urgencias abiertas de la sede que aún no
// están en consulta médica: primero las que faltan por clasificar, luego por
// categoría y tiempo de espera.
func (s *Service) Queue(ctx context.Context) ([]Waiting, error) {
	pr, _ := httpx.PrincipalFrom(ctx)
	targets, err := s.Targets(ctx, pr.SiteID)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT e.id, e.admission_number, e.patient_id, e.opened_at, t.level, t.classified_at
		FROM encounters.encounters e
		LEFT JOIN LATERAL (SELECT level, classified_at FROM encounters.triage WHERE encounter_id = e.id
			ORDER BY classified_at DESC LIMIT 1) t ON true
		WHERE e.site_id = $1 AND e.scope = 'emergency' AND e.status = 'open' AND e.attended_at IS NULL`, pr.SiteID)
	if err != nil {
		return nil, err
	}
	out := []Waiting{}
	var ids []string
	patientOf := map[string]string{}
	now := s.now()
	for rows.Next() {
		var w Waiting
		var patient string
		var level *int16
		if err := rows.Scan(&w.EncounterID, &w.AdmissionNumber, &patient, &w.ArrivedAt, &level, &w.ClassifiedAt); err != nil {
			rows.Close()
			return nil, err
		}
		since := w.ArrivedAt
		if level != nil {
			l := int(*level)
			w.Level = &l
			since = *w.ClassifiedAt
			if d := targets.forLevel(l); d != nil {
				m := int(d.Minutes())
				w.TargetMinutes = &m
				w.Overdue = now.Sub(since) > *d
			}
		}
		w.WaitingMinutes = int(now.Sub(since).Minutes())
		patientOf[w.EncounterID] = patient
		ids = append(ids, patient)
		out = append(out, w)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	found, err := s.patients.Summaries(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i := range out {
		p := found[patientOf[out[i].EncounterID]]
		out[i].Patient = PatientRef{DocumentType: p.DocumentType, DocumentNumber: p.DocumentNumber, FullName: p.FullName,
			BirthDate: p.BirthDate, Sex: p.Sex, HasPhoto: p.HasPhoto}
	}
	sortQueue(out)
	if err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		return record(ctx, tx, audit.Event{Action: "encounters.emergency_queue", ResourceType: "site", ResourceID: pr.SiteID})
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// sortQueue: sin clasificar primero (hay que clasificarlos ya), luego de
// mayor a menor riesgo y, en cada categoría, quien más ha esperado.
func sortQueue(q []Waiting) {
	sort.SliceStable(q, func(i, j int) bool {
		li, lj := 0, 0
		if q[i].Level != nil {
			li = *q[i].Level
		}
		if q[j].Level != nil {
			lj = *q[j].Level
		}
		if li != lj {
			return li < lj
		}
		return q[i].WaitingMinutes > q[j].WaitingMinutes
	})
}

// LevelTimes son los tiempos medidos de una categoría en un periodo.
type LevelTimes struct {
	Level int `json:"level"`
	Count int `json:"count"`
	// Promedios en minutos: del ingreso al triage y del triage a la consulta.
	ArrivalToTriage   *float64 `json:"arrival_to_triage_minutes"`
	TriageToAttention *float64 `json:"triage_to_attention_minutes"`
	// WithinTarget es la proporción atendida dentro del tiempo de la categoría (null si no tiene tiempo fijado).
	WithinTarget *float64 `json:"within_target"`
}

// Times mide los tiempos de urgencias de la sede entre dos fechas (ingresos
// en ese rango), con la última clasificación de cada atención.
func (s *Service) Times(ctx context.Context, siteID string, from, to time.Time) ([]LevelTimes, error) {
	if !httpx.ValidUUID(siteID) {
		return nil, bad("Falta la sede", "site_id")
	}
	if !to.After(from) || to.Sub(from) > 366*24*time.Hour {
		return nil, bad("Periodo inválido", "Hasta un año")
	}
	targets, err := s.Targets(ctx, siteID)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `WITH last AS (
			SELECT DISTINCT ON (t.encounter_id) t.encounter_id, t.level, t.classified_at,
			  (SELECT min(classified_at) FROM encounters.triage f WHERE f.encounter_id = t.encounter_id) AS first_at
			FROM encounters.triage t ORDER BY t.encounter_id, t.classified_at DESC)
		SELECT l.level, e.opened_at, l.first_at, l.classified_at, e.attended_at
		FROM encounters.encounters e JOIN last l ON l.encounter_id = e.id
		WHERE e.site_id = $1 AND e.scope = 'emergency' AND e.opened_at >= $2 AND e.opened_at < $3`, siteID, from, to)
	if err != nil {
		return nil, err
	}
	type acc struct {
		n, attended, within, measured int
		arrival, attention            float64
	}
	by := map[int]*acc{}
	for rows.Next() {
		var level int16
		var opened, firstAt, lastAt time.Time
		var attended *time.Time
		if err := rows.Scan(&level, &opened, &firstAt, &lastAt, &attended); err != nil {
			rows.Close()
			return nil, err
		}
		a := by[int(level)]
		if a == nil {
			a = &acc{}
			by[int(level)] = a
		}
		a.n++
		a.arrival += firstAt.Sub(opened).Minutes()
		if attended != nil {
			wait := attended.Sub(lastAt)
			a.attended++
			a.attention += wait.Minutes()
			if d := targets.forLevel(int(level)); d != nil {
				a.measured++
				if wait <= *d {
					a.within++
				}
			}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	round := func(x float64) *float64 { r := math.Round(x*10) / 10; return &r }
	out := make([]LevelTimes, 0, 5)
	for level := 1; level <= 5; level++ {
		lt := LevelTimes{Level: level}
		if a := by[level]; a != nil {
			lt.Count = a.n
			lt.ArrivalToTriage = round(a.arrival / float64(a.n))
			if a.attended > 0 {
				lt.TriageToAttention = round(a.attention / float64(a.attended))
			}
			if a.measured > 0 {
				r := math.Round(float64(a.within)/float64(a.measured)*100) / 100
				lt.WithinTarget = &r
			}
		}
		out = append(out, lt)
	}
	return out, nil
}
