// Package surgery maneja las cirugías: salas, programación con su equipo,
// estados (programada, en sala, cumplida, cancelada con motivo), descripción
// quirúrgica y registro de anestesia con los datos del anexo técnico 1 de la
// Resolución 2284 de 2023 (sustituido por la Resolución 1885 de 2024), e
// indicadores de productividad y ocupación de salas.
package surgery

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"
	_ "time/tzdata" // la hora de Colombia, aunque el sistema no tenga la base de zonas
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lfposadac/galeno/internal/modules/access"
	"github.com/lfposadac/galeno/internal/modules/encounters"
	"github.com/lfposadac/galeno/internal/modules/patients"
	"github.com/lfposadac/galeno/internal/platform/audit"
	"github.com/lfposadac/galeno/internal/platform/httpx"
)

// Bogota es la zona del tablero y de los informes: el día es el de Colombia.
var Bogota = func() *time.Location {
	l, err := time.LoadLocation("America/Bogota")
	if err != nil {
		panic(err)
	}
	return l
}()

// Encounters es lo que las cirugías necesitan de las atenciones.
type Encounters interface {
	Get(ctx context.Context, id string) (encounters.Encounter, error)
	HasCare(ctx context.Context, userID, patientID, siteID string) (encounters.Care, error)
	AddMember(ctx context.Context, encounterID, userID, role string) error
	PractitionerOf(ctx context.Context, userID string) (*encounters.Practitioner, error)
}

// Patients da nombre, documento, fecha de nacimiento y sexo.
type Patients interface {
	Summaries(ctx context.Context, ids []string) (map[string]patients.Summary, error)
}

// Checker dice si alguien tiene un permiso en la sede (módulo de acceso).
type Checker interface {
	Can(ctx context.Context, userID, siteID string, p access.Permission) (bool, error)
}

type Service struct {
	db         *pgxpool.Pool
	encounters Encounters
	patients   Patients
	access     Checker
	now        func() time.Time
}

func NewService(db *pgxpool.Pool, e Encounters, p Patients, a Checker, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{db: db, encounters: e, patients: p, access: a, now: now}
}

var (
	errNotFound = httpx.Errf(http.StatusNotFound, "No encontrado", "")
	errNoCare   = httpx.Errf(http.StatusForbidden, "Sin relación de cuidado con este paciente",
		"Debes estar en el equipo de una de sus atenciones en esta sede, o abrir un acceso de emergencia justificado")
	codeRe     = regexp.MustCompile(`^[A-Z0-9-]{1,20}$`)
	priorities = map[string]bool{"elective": true, "urgent": true, "emergency": true}
	teamRoles  = map[string]bool{"surgeon": true, "assistant": true, "anesthesiologist": true, "instrument": true, "circulating": true}
	techniques = map[string]bool{"local": true, "regional": true, "general": true}
	// Rol en el equipo de la atención que recibe cada rol quirúrgico.
	careRole = map[string]string{"surgeon": "consultant", "assistant": "consultant", "anesthesiologist": "consultant",
		"instrument": "support", "circulating": "nursing"}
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

func optText(p **string, lo, hi int, label string) error {
	if *p == nil {
		return nil
	}
	v := strings.TrimSpace(**p)
	if v == "" {
		*p = nil
		return nil
	}
	if !textBetween(v, lo, hi) {
		return bad(label+" inválido", "")
	}
	*p = &v
	return nil
}

// ---------- salas ----------

// Room es un quirófano de la sede.
type Room struct {
	ID          string `json:"id"`
	Code        string `json:"code"`
	Name        string `json:"name"`
	HoursPerDay int    `json:"hours_per_day"`
	Active      bool   `json:"active"`
}

type RoomInput struct {
	Code        string `json:"code"`
	Name        string `json:"name"`
	HoursPerDay int    `json:"hours_per_day"`
}

func (s *Service) Rooms(ctx context.Context) ([]Room, error) {
	rows, err := s.db.Query(ctx, `SELECT id, code, name, hours_per_day, active FROM surgery.rooms WHERE site_id = $1 ORDER BY active DESC, code`,
		principal(ctx).SiteID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Room])
}

func (s *Service) CreateRoom(ctx context.Context, in RoomInput) (Room, error) {
	in.Code, in.Name = strings.ToUpper(strings.TrimSpace(in.Code)), strings.TrimSpace(in.Name)
	if in.HoursPerDay == 0 {
		in.HoursPerDay = 12
	}
	switch {
	case !codeRe.MatchString(in.Code):
		return Room{}, bad("Código inválido", "Mayúsculas, números y guiones, hasta 20")
	case !textBetween(in.Name, 2, 120):
		return Room{}, bad("Escribe el nombre de la sala", "Entre 2 y 120 caracteres")
	case in.HoursPerDay < 1 || in.HoursPerDay > 24:
		return Room{}, bad("Horas de funcionamiento inválidas", "Entre 1 y 24")
	}
	pr := principal(ctx)
	r := Room{Code: in.Code, Name: in.Name, HoursPerDay: in.HoursPerDay, Active: true}
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `INSERT INTO surgery.rooms (site_id, code, name, hours_per_day, created_at) VALUES ($1, $2, $3, $4, $5) RETURNING id`,
			pr.SiteID, in.Code, in.Name, in.HoursPerDay, s.now()).Scan(&r.ID)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return conflict("Ya hay una sala con ese código", "")
		}
		if err != nil {
			return err
		}
		return record(ctx, tx, "surgery.room_create", "surgery_room", r.ID, "")
	})
	return r, err
}

// ---------- programación ----------

// TeamMember es una persona del equipo quirúrgico.
type TeamMember struct {
	UserID   string `json:"user_id"`
	FullName string `json:"full_name,omitempty"`
	Role     string `json:"role"`
	// Documento y registro, si están en sus datos profesionales.
	Document *string `json:"document,omitempty"`
	ReTHUS   *string `json:"rethus,omitempty"`
}

// ScheduleInput programa una cirugía en una atención abierta.
type ScheduleInput struct {
	EncounterID     string       `json:"encounter_id"`
	RoomID          string       `json:"room_id"`
	Priority        string       `json:"priority"`
	ScheduledStart  time.Time    `json:"scheduled_start"`
	DurationMinutes int          `json:"duration_minutes"`
	PreDiagnosis    string       `json:"pre_diagnosis"`
	Procedures      []string     `json:"procedures"`
	Team            []TeamMember `json:"team"`
}

// Procedure es un procedimiento CUPS de la cirugía.
type Procedure struct {
	Line        int    `json:"line"`
	Code        string `json:"code"`
	Description string `json:"description"`
	Version     string `json:"version"`
}

// Surgery es una cirugía con su estado.
type Surgery struct {
	ID              string       `json:"id"`
	EncounterID     string       `json:"encounter_id"`
	PatientID       string       `json:"patient_id"`
	PatientName     string       `json:"patient_name"`
	PatientDocument string       `json:"patient_document"`
	RoomID          string       `json:"room_id"`
	RoomCode        string       `json:"room_code"`
	Priority        string       `json:"priority"`
	ScheduledStart  time.Time    `json:"scheduled_start"`
	ScheduledEnd    time.Time    `json:"scheduled_end"`
	PreDiagnosis    string       `json:"pre_diagnosis"`
	Status          string       `json:"status"`
	StartedAt       *time.Time   `json:"started_at"`
	EndedAt         *time.Time   `json:"ended_at"`
	CancelledAt     *time.Time   `json:"cancelled_at"`
	CancelReason    *string      `json:"cancel_reason"`
	Procedures      []Procedure  `json:"procedures"`
	Team            []TeamMember `json:"team"`
}

func (in *ScheduleInput) validate(now time.Time) error {
	in.Priority = strings.TrimSpace(in.Priority)
	in.PreDiagnosis = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(in.PreDiagnosis), ".", ""))
	switch {
	case !httpx.ValidUUID(in.EncounterID):
		return bad("Atención inválida", "")
	case !httpx.ValidUUID(in.RoomID):
		return bad("Sala inválida", "")
	case !priorities[in.Priority]:
		return bad("Prioridad inválida", "elective, urgent o emergency")
	case in.ScheduledStart.IsZero():
		return bad("Falta la hora de inicio", "scheduled_start")
	case in.ScheduledStart.Before(now.Add(-24 * time.Hour)):
		return bad("La hora de inicio es de hace más de un día", "")
	case in.DurationMinutes < 15 || in.DurationMinutes > 24*60:
		return bad("Duración inválida", "Entre 15 minutos y 24 horas")
	case len(in.Procedures) < 1 || len(in.Procedures) > 10:
		return bad("Escribe los procedimientos", "Entre 1 y 10 códigos CUPS")
	}
	seen := map[string]bool{}
	for i, c := range in.Procedures {
		c = strings.ToUpper(strings.TrimSpace(c))
		if seen[c] {
			return bad("Procedimiento repetido: "+c, "")
		}
		seen[c] = true
		in.Procedures[i] = c
	}
	surgeons, anesthesiologists := 0, 0
	users := map[string]bool{}
	for _, m := range in.Team {
		if !httpx.ValidUUID(m.UserID) || !teamRoles[m.Role] {
			return bad("Equipo inválido", "surgeon, assistant, anesthesiologist, instrument o circulating")
		}
		if users[m.UserID] {
			return bad("Una persona tiene un solo rol en la cirugía", "")
		}
		users[m.UserID] = true
		switch m.Role {
		case "surgeon":
			surgeons++
		case "anesthesiologist":
			anesthesiologists++
		}
	}
	if surgeons != 1 {
		return bad("La cirugía lleva un cirujano principal", "")
	}
	if anesthesiologists > 1 {
		return bad("La cirugía lleva a lo sumo un anestesiólogo", "")
	}
	return nil
}

// Schedule programa la cirugía. El equipo queda en el equipo de la atención,
// que es la relación de cuidado para escribir la descripción y la anestesia.
func (s *Service) Schedule(ctx context.Context, in ScheduleInput) (Surgery, error) {
	if err := in.validate(s.now()); err != nil {
		return Surgery{}, err
	}
	pr := principal(ctx)
	e, err := s.encounters.Get(ctx, in.EncounterID)
	if err != nil || e.SiteID != pr.SiteID {
		return Surgery{}, bad("Atención inválida", "")
	}
	if e.Status != "open" {
		return Surgery{}, conflict("La atención no está abierta", "")
	}
	// Suma al equipo de la atención a quien no esté ya.
	in4 := map[string]bool{}
	for _, m := range e.CareTeam {
		in4[m.UserID] = true
	}
	for _, m := range in.Team {
		if in4[m.UserID] {
			continue
		}
		if err := s.encounters.AddMember(ctx, e.ID, m.UserID, careRole[m.Role]); err != nil {
			return Surgery{}, err
		}
	}
	end := in.ScheduledStart.Add(time.Duration(in.DurationMinutes) * time.Minute)
	var id string
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var active bool
		err := tx.QueryRow(ctx, `SELECT active FROM surgery.rooms WHERE id = $1 AND site_id = $2`, in.RoomID, pr.SiteID).Scan(&active)
		if errors.Is(err, pgx.ErrNoRows) {
			return bad("Sala inválida", "")
		}
		if err != nil {
			return err
		}
		if !active {
			return conflict("La sala está inactiva", "")
		}
		// Un cirujano o un anestesiólogo no está en dos cirugías a la vez.
		var busy string
		err = tx.QueryRow(ctx, `SELECT u.full_name FROM surgery.team t JOIN surgery.surgeries g ON g.id = t.surgery_id
			JOIN identity.users u ON u.id = t.user_id
			WHERE t.user_id = ANY($1) AND t.role IN ('surgeon', 'anesthesiologist') AND g.status <> 'cancelled'
			  AND tstzrange(g.scheduled_start, g.scheduled_end) && tstzrange($2, $3) LIMIT 1`,
			keyUsers(in.Team), in.ScheduledStart, end).Scan(&busy)
		if err == nil {
			return conflict("Esa persona ya tiene otra cirugía a esa hora: "+busy, "")
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		err = tx.QueryRow(ctx, `INSERT INTO surgery.surgeries (encounter_id, patient_id, site_id, room_id, priority, scheduled_start,
				scheduled_end, pre_diagnosis, created_by, created_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) RETURNING id`,
			e.ID, e.PatientID, pr.SiteID, in.RoomID, in.Priority, in.ScheduledStart, end, in.PreDiagnosis, pr.UserID, s.now()).Scan(&id)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) {
			switch {
			case pgErr.Code == "23P01":
				return conflict("La sala ya está ocupada a esa hora", "")
			case pgErr.Code == "23503" && strings.Contains(pgErr.ConstraintName, "pre_diagnosis"):
				return bad("Diagnóstico CIE-10 desconocido: "+in.PreDiagnosis, "")
			}
		}
		if err != nil {
			return err
		}
		for i, c := range in.Procedures {
			tag, err := tx.Exec(ctx, `INSERT INTO surgery.procedures (surgery_id, line, cups_code, cups_version)
				SELECT $1, $2, code, version FROM reference.cups WHERE code = $3`, id, i+1, c)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return bad("Código CUPS desconocido: "+c, "")
			}
		}
		for _, m := range in.Team {
			if _, err := tx.Exec(ctx, `INSERT INTO surgery.team (surgery_id, user_id, role) VALUES ($1, $2, $3)`, id, m.UserID, m.Role); err != nil {
				return err
			}
		}
		return record(ctx, tx, "surgery.schedule", "surgery", id, e.PatientID)
	})
	if err != nil {
		return Surgery{}, err
	}
	return s.load(ctx, id)
}

func keyUsers(team []TeamMember) []string {
	var out []string
	for _, m := range team {
		if m.Role == "surgeon" || m.Role == "anesthesiologist" {
			out = append(out, m.UserID)
		}
	}
	return out
}

const surgeryCols = `g.id, g.encounter_id, g.patient_id, g.room_id, r.code, g.priority, g.scheduled_start, g.scheduled_end, g.pre_diagnosis,
	g.status, g.started_at, g.ended_at, g.cancelled_at, g.cancel_reason`

func (s *Service) list(ctx context.Context, where string, args ...any) ([]Surgery, error) {
	rows, err := s.db.Query(ctx, `SELECT `+surgeryCols+` FROM surgery.surgeries g JOIN surgery.rooms r ON r.id = g.room_id
		WHERE `+where+` ORDER BY g.scheduled_start, r.code`, args...)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Surgery, error) {
		var g Surgery
		err := r.Scan(&g.ID, &g.EncounterID, &g.PatientID, &g.RoomID, &g.RoomCode, &g.Priority, &g.ScheduledStart, &g.ScheduledEnd,
			&g.PreDiagnosis, &g.Status, &g.StartedAt, &g.EndedAt, &g.CancelledAt, &g.CancelReason)
		return g, err
	})
	if err != nil || len(out) == 0 {
		return out, err
	}
	ids := make([]string, 0, len(out))
	pids := make([]string, 0, len(out))
	for _, g := range out {
		ids = append(ids, g.ID)
		pids = append(pids, g.PatientID)
	}
	procs := map[string][]Procedure{}
	rows, err = s.db.Query(ctx, `SELECT p.surgery_id, p.line, p.cups_code, c.description, p.cups_version FROM surgery.procedures p
		JOIN reference.cups c ON c.code = p.cups_code WHERE p.surgery_id = ANY($1) ORDER BY p.line`, ids)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var sid string
		var p Procedure
		if err := rows.Scan(&sid, &p.Line, &p.Code, &p.Description, &p.Version); err != nil {
			rows.Close()
			return nil, err
		}
		procs[sid] = append(procs[sid], p)
	}
	rows.Close()
	team := map[string][]TeamMember{}
	rows, err = s.db.Query(ctx, `SELECT t.surgery_id, t.user_id, u.full_name, t.role, p.rethus,
			CASE WHEN p.document_type IS NULL THEN NULL ELSE p.document_type || ' ' || p.document_number END
		FROM surgery.team t JOIN identity.users u ON u.id = t.user_id LEFT JOIN encounters.practitioners p ON p.user_id = t.user_id
		WHERE t.surgery_id = ANY($1)
		ORDER BY array_position(ARRAY['surgeon', 'assistant', 'anesthesiologist', 'instrument', 'circulating'], t.role), u.full_name`, ids)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var sid string
		var m TeamMember
		if err := rows.Scan(&sid, &m.UserID, &m.FullName, &m.Role, &m.ReTHUS, &m.Document); err != nil {
			rows.Close()
			return nil, err
		}
		team[sid] = append(team[sid], m)
	}
	rows.Close()
	found, err := s.patients.Summaries(ctx, pids)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Procedures, out[i].Team = procs[out[i].ID], team[out[i].ID]
		if p, ok := found[out[i].PatientID]; ok {
			out[i].PatientName, out[i].PatientDocument = p.FullName, p.DocumentType+" "+p.DocumentNumber
		}
	}
	return out, nil
}

func (s *Service) load(ctx context.Context, id string) (Surgery, error) {
	list, err := s.list(ctx, `g.id = $1 AND g.site_id = $2`, id, principal(ctx).SiteID)
	if err != nil {
		return Surgery{}, err
	}
	if len(list) == 0 {
		return Surgery{}, errNotFound
	}
	return list[0], nil
}

// Board es el tablero de cirugías de un día de la sede. Muestra quién se
// opera, dónde y con quién, sin datos de la descripción ni de la anestesia.
func (s *Service) Board(ctx context.Context, day string) ([]Surgery, error) {
	d, err := time.ParseInLocation(time.DateOnly, day, Bogota)
	if err != nil {
		return nil, bad("Fecha inválida", "AAAA-MM-DD")
	}
	pr := principal(ctx)
	out, err := s.list(ctx, `g.site_id = $1 AND g.scheduled_start >= $2 AND g.scheduled_start < $3`, pr.SiteID, d, d.AddDate(0, 0, 1))
	if err != nil {
		return nil, err
	}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error { return record(ctx, tx, "surgery.board", "surgery", "", "") })
	return out, err
}

// ---------- estados ----------

// locked bloquea la cirugía de la sede para cambiar su estado y dice el rol
// quirúrgico de quien actúa ("" si no está en el equipo).
func (s *Service) locked(ctx context.Context, tx pgx.Tx, id string) (status, patientID, encounterID, role string, started *time.Time, err error) {
	pr := principal(ctx)
	if !httpx.ValidUUID(id) {
		return "", "", "", "", nil, errNotFound
	}
	err = tx.QueryRow(ctx, `SELECT g.status, g.patient_id, g.encounter_id, g.started_at,
			coalesce((SELECT t.role FROM surgery.team t WHERE t.surgery_id = g.id AND t.user_id = $3), '')
		FROM surgery.surgeries g WHERE g.id = $1 AND g.site_id = $2 FOR UPDATE`, id, pr.SiteID, pr.UserID).
		Scan(&status, &patientID, &encounterID, &started, &role)
	if errors.Is(err, pgx.ErrNoRows) {
		err = errNotFound
	}
	return
}

// Start marca la entrada a sala. La marca alguien del equipo quirúrgico.
func (s *Service) Start(ctx context.Context, id string) (Surgery, error) {
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		status, patientID, _, role, _, err := s.locked(ctx, tx, id)
		if err != nil {
			return err
		}
		if role == "" {
			return httpx.Errf(http.StatusForbidden, "No estás en el equipo de esta cirugía", "")
		}
		if status != "scheduled" {
			return conflict("La cirugía no está programada", "")
		}
		if _, err := tx.Exec(ctx, `UPDATE surgery.surgeries SET status = 'in_progress', started_at = $2 WHERE id = $1`, id, s.now()); err != nil {
			return err
		}
		return record(ctx, tx, "surgery.start", "surgery", id, patientID)
	})
	if err != nil {
		return Surgery{}, err
	}
	return s.load(ctx, id)
}

// Cancel cancela una cirugía programada con su motivo. Lo hace admisiones o
// el cirujano de la cirugía.
func (s *Service) Cancel(ctx context.Context, id, reason string) (Surgery, error) {
	pr := principal(ctx)
	admissions, err := s.access.Can(ctx, pr.UserID, pr.SiteID, access.AdmissionsManage)
	if err != nil {
		return Surgery{}, err
	}
	reason = strings.TrimSpace(reason)
	if !textBetween(reason, 10, 500) {
		return Surgery{}, bad("Escribe el motivo de la cancelación", "Entre 10 y 500 caracteres")
	}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		status, patientID, _, role, _, err := s.locked(ctx, tx, id)
		if err != nil {
			return err
		}
		if !admissions && role != "surgeon" {
			return httpx.Errf(http.StatusForbidden, "Cancela admisiones o el cirujano de la cirugía", "")
		}
		if status != "scheduled" {
			return conflict("Solo se cancela una cirugía programada", "")
		}
		if _, err := tx.Exec(ctx, `UPDATE surgery.surgeries SET status = 'cancelled', cancelled_at = $2, cancelled_by = $3, cancel_reason = $4
			WHERE id = $1`, id, s.now(), principal(ctx).UserID, reason); err != nil {
			return err
		}
		return record(ctx, tx, "surgery.cancel", "surgery", id, patientID)
	})
	if err != nil {
		return Surgery{}, err
	}
	return s.load(ctx, id)
}

// ---------- descripción quirúrgica y anestesia ----------

// DescriptionInput es la descripción quirúrgica (numeral 4 del anexo).
type DescriptionInput struct {
	EndedAt          time.Time `json:"ended_at"`
	Description      string    `json:"description"`
	Findings         string    `json:"findings"`
	Complications    *string   `json:"complications"`
	Devices          *string   `json:"devices"`
	Medications      *string   `json:"medications"`
	Specimens        int       `json:"specimens"`
	SpecimensNote    *string   `json:"specimens_note"`
	PostDiagnosis    string    `json:"post_diagnosis"`
	Note             *string   `json:"note"`
	Condition        string    `json:"condition"`
	Supersedes       *string   `json:"supersedes"`
	CorrectionReason *string   `json:"correction_reason"`
}

// Description es una descripción quirúrgica registrada.
type Description struct {
	ID               string    `json:"id"`
	StartedAt        time.Time `json:"started_at"`
	EndedAt          time.Time `json:"ended_at"`
	Description      string    `json:"description"`
	Findings         string    `json:"findings"`
	Complications    *string   `json:"complications"`
	Devices          *string   `json:"devices"`
	Medications      *string   `json:"medications"`
	Specimens        int       `json:"specimens"`
	SpecimensNote    *string   `json:"specimens_note"`
	PostDiagnosis    string    `json:"post_diagnosis"`
	Note             *string   `json:"note"`
	Condition        string    `json:"condition"`
	RecordedBy       string    `json:"recorded_by"`
	RecordedByName   string    `json:"recorded_by_name"`
	RecordedAt       time.Time `json:"recorded_at"`
	Supersedes       *string   `json:"supersedes"`
	CorrectionReason *string   `json:"correction_reason"`
}

func (in *DescriptionInput) validate(started time.Time, now time.Time) error {
	in.PostDiagnosis = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(in.PostDiagnosis), ".", ""))
	for _, f := range []struct {
		p      **string
		lo, hi int
		label  string
	}{{&in.Complications, 3, 5000, "Complicaciones"}, {&in.Devices, 3, 2000, "Dispositivos"}, {&in.Medications, 3, 2000, "Medicamentos"},
		{&in.SpecimensNote, 3, 1000, "Registro de patología"}, {&in.Note, 3, 2000, "Nota aclaratoria"}, {&in.CorrectionReason, 10, 500, "Motivo de la corrección"}} {
		if err := optText(f.p, f.lo, f.hi, f.label); err != nil {
			return err
		}
	}
	switch {
	case in.EndedAt.IsZero() || !in.EndedAt.After(started):
		return bad("La hora de fin debe ser posterior al inicio", "ended_at")
	case in.EndedAt.After(now.Add(time.Minute)):
		return bad("La hora de fin no puede ser futura", "")
	case !textBetween(in.Description, 20, 10000):
		return bad("Describe el procedimiento", "Entre 20 y 10.000 caracteres")
	case !textBetween(in.Findings, 3, 5000):
		return bad("Escribe los hallazgos", "")
	case in.Specimens < 0 || in.Specimens > 50:
		return bad("Número de muestras inválido", "Entre 0 y 50")
	case (in.Specimens == 0) != (in.SpecimensNote == nil):
		return bad("Las muestras de patología van con su descripción", "specimens y specimens_note")
	case in.Condition != "alive" && in.Condition != "dead":
		return bad("Condición al salir inválida", "alive o dead")
	case (in.Supersedes == nil) != (in.CorrectionReason == nil):
		return bad("Una corrección lleva la descripción que reemplaza y su motivo", "")
	}
	in.Description, in.Findings = strings.TrimSpace(in.Description), strings.TrimSpace(in.Findings)
	return nil
}

// Complete cierra la cirugía con su descripción. La escribe el cirujano; una
// corrección posterior se envía a Describe.
func (s *Service) Complete(ctx context.Context, id string, in DescriptionInput) (Surgery, error) {
	if in.Supersedes != nil || in.CorrectionReason != nil {
		return Surgery{}, bad("Para corregir la descripción usa su propia ruta", "")
	}
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		status, patientID, _, role, started, err := s.locked(ctx, tx, id)
		if err != nil {
			return err
		}
		if role != "surgeon" {
			return httpx.Errf(http.StatusForbidden, "La descripción la escribe el cirujano", "")
		}
		if status != "in_progress" {
			return conflict("La cirugía no está en sala", "Marca la entrada a sala antes de terminarla")
		}
		if err := in.validate(*started, s.now()); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE surgery.surgeries SET status = 'completed', ended_at = $2 WHERE id = $1`, id, in.EndedAt); err != nil {
			return err
		}
		if err := s.insertDescription(ctx, tx, id, *started, in); err != nil {
			return err
		}
		return record(ctx, tx, "surgery.complete", "surgery", id, patientID)
	})
	if err != nil {
		return Surgery{}, err
	}
	return s.load(ctx, id)
}

func (s *Service) insertDescription(ctx context.Context, tx pgx.Tx, id string, started time.Time, in DescriptionInput) error {
	_, err := tx.Exec(ctx, `INSERT INTO surgery.descriptions (surgery_id, started_at, ended_at, description, findings, complications, devices,
			medications, specimens, specimens_note, post_diagnosis, note, condition, recorded_by, recorded_at, supersedes, correction_reason)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)`,
		id, started, in.EndedAt, in.Description, in.Findings, in.Complications, in.Devices, in.Medications, in.Specimens, in.SpecimensNote,
		in.PostDiagnosis, in.Note, in.Condition, principal(ctx).UserID, s.now(), in.Supersedes, in.CorrectionReason)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505":
			return conflict("Esa descripción ya fue corregida o ya existe", "Corrige la versión más reciente")
		case "23503":
			if strings.Contains(pgErr.ConstraintName, "post_diagnosis") {
				return bad("Diagnóstico CIE-10 desconocido: "+in.PostDiagnosis, "")
			}
			return bad("La descripción que se corrige no existe", "")
		}
	}
	return err
}

// Describe corrige la descripción vigente de una cirugía cumplida.
func (s *Service) Describe(ctx context.Context, id string, in DescriptionInput) (Description, error) {
	if in.Supersedes == nil {
		return Description{}, bad("Indica la descripción que se corrige", "supersedes")
	}
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		status, patientID, _, role, started, err := s.locked(ctx, tx, id)
		if err != nil {
			return err
		}
		if role != "surgeon" {
			return httpx.Errf(http.StatusForbidden, "La descripción la corrige el cirujano", "")
		}
		if status != "completed" {
			return conflict("La cirugía no está cumplida", "")
		}
		var current bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM surgery.descriptions d WHERE d.id = $1 AND d.surgery_id = $2
			AND NOT EXISTS (SELECT 1 FROM surgery.descriptions n WHERE n.supersedes = d.id))`, *in.Supersedes, id).Scan(&current); err != nil {
			return err
		}
		if !current {
			return conflict("Esa descripción ya fue corregida o no es de esta cirugía", "Corrige la versión más reciente")
		}
		if err := in.validate(*started, s.now()); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE surgery.surgeries SET ended_at = $2 WHERE id = $1`, id, in.EndedAt); err != nil {
			return err
		}
		if err := s.insertDescription(ctx, tx, id, *started, in); err != nil {
			return err
		}
		return record(ctx, tx, "surgery.description_correct", "surgery", id, patientID)
	})
	if err != nil {
		return Description{}, err
	}
	d, _, err := s.records(ctx, id)
	if err != nil || d == nil {
		return Description{}, err
	}
	return *d, nil
}

// AnesthesiaInput es el registro de anestesia (numeral 5 del anexo).
type AnesthesiaInput struct {
	Technique        string    `json:"technique"`
	ASAClass         *int      `json:"asa_class"`
	StartedAt        time.Time `json:"started_at"`
	EndedAt          time.Time `json:"ended_at"`
	Medications      string    `json:"medications"`
	Complications    *string   `json:"complications"`
	Condition        string    `json:"condition"`
	Supersedes       *string   `json:"supersedes"`
	CorrectionReason *string   `json:"correction_reason"`
}

// Anesthesia es un registro de anestesia.
type Anesthesia struct {
	ID               string    `json:"id"`
	Technique        string    `json:"technique"`
	ASAClass         *int      `json:"asa_class"`
	StartedAt        time.Time `json:"started_at"`
	EndedAt          time.Time `json:"ended_at"`
	Medications      string    `json:"medications"`
	Complications    *string   `json:"complications"`
	Condition        string    `json:"condition"`
	RecordedBy       string    `json:"recorded_by"`
	RecordedByName   string    `json:"recorded_by_name"`
	RecordedAt       time.Time `json:"recorded_at"`
	Supersedes       *string   `json:"supersedes"`
	CorrectionReason *string   `json:"correction_reason"`
}

// RecordAnesthesia guarda el registro de anestesia o su corrección. Lo
// escribe el anestesiólogo del equipo, con la cirugía en sala o cumplida.
func (s *Service) RecordAnesthesia(ctx context.Context, id string, in AnesthesiaInput) (Anesthesia, error) {
	if err := optText(&in.Complications, 3, 5000, "Complicaciones"); err != nil {
		return Anesthesia{}, err
	}
	if err := optText(&in.CorrectionReason, 10, 500, "Motivo de la corrección"); err != nil {
		return Anesthesia{}, err
	}
	now := s.now()
	switch {
	case !techniques[in.Technique]:
		return Anesthesia{}, bad("Técnica de anestesia inválida", "local, regional o general")
	case in.ASAClass != nil && (*in.ASAClass < 1 || *in.ASAClass > 6):
		return Anesthesia{}, bad("Clase ASA inválida", "Entre 1 y 6")
	case in.StartedAt.IsZero() || !in.EndedAt.After(in.StartedAt):
		return Anesthesia{}, bad("La hora de fin debe ser posterior al inicio", "")
	case in.EndedAt.After(now.Add(time.Minute)):
		return Anesthesia{}, bad("La hora de fin no puede ser futura", "")
	case !textBetween(in.Medications, 3, 5000):
		return Anesthesia{}, bad("Registra los medicamentos con su denominación común", "Incluidos los hemoderivados")
	case in.Condition != "alive" && in.Condition != "dead":
		return Anesthesia{}, bad("Condición al salir inválida", "alive o dead")
	case (in.Supersedes == nil) != (in.CorrectionReason == nil):
		return Anesthesia{}, bad("Una corrección lleva el registro que reemplaza y su motivo", "")
	}
	in.Medications = strings.TrimSpace(in.Medications)
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		status, patientID, _, role, started, err := s.locked(ctx, tx, id)
		if err != nil {
			return err
		}
		if role != "anesthesiologist" {
			return httpx.Errf(http.StatusForbidden, "El registro de anestesia lo escribe el anestesiólogo de la cirugía", "")
		}
		if status != "in_progress" && status != "completed" {
			return conflict("La cirugía no ha entrado a sala", "")
		}
		if in.StartedAt.Before(started.Add(-2 * time.Hour)) {
			return bad("La anestesia empieza mucho antes de la entrada a sala", "Hasta dos horas antes")
		}
		_, err = tx.Exec(ctx, `INSERT INTO surgery.anesthesia (surgery_id, technique, asa_class, started_at, ended_at, medications,
				complications, condition, recorded_by, recorded_at, supersedes, correction_reason)
			SELECT $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12
			WHERE $11::uuid IS NULL OR EXISTS (SELECT 1 FROM surgery.anesthesia a WHERE a.id = $11 AND a.surgery_id = $1)`,
			id, in.Technique, in.ASAClass, in.StartedAt, in.EndedAt, in.Medications, in.Complications, in.Condition,
			principal(ctx).UserID, now, in.Supersedes, in.CorrectionReason)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return conflict("Ya hay registro de anestesia", "Para cambiarlo, corrígelo con el motivo")
		}
		if err != nil {
			return err
		}
		action := "surgery.anesthesia"
		if in.Supersedes != nil {
			action = "surgery.anesthesia_correct"
		}
		return record(ctx, tx, action, "surgery", id, patientID)
	})
	if err != nil {
		return Anesthesia{}, err
	}
	_, a, err := s.records(ctx, id)
	if err != nil || a == nil {
		return Anesthesia{}, err
	}
	return *a, nil
}

// records lee la descripción y la anestesia vigentes de una cirugía.
func (s *Service) records(ctx context.Context, id string) (*Description, *Anesthesia, error) {
	var d Description
	err := s.db.QueryRow(ctx, `SELECT d.id, d.started_at, d.ended_at, d.description, d.findings, d.complications, d.devices, d.medications,
			d.specimens, d.specimens_note, d.post_diagnosis, d.note, d.condition, d.recorded_by, u.full_name, d.recorded_at, d.supersedes,
			d.correction_reason
		FROM surgery.descriptions d JOIN identity.users u ON u.id = d.recorded_by
		WHERE d.surgery_id = $1 AND NOT EXISTS (SELECT 1 FROM surgery.descriptions n WHERE n.supersedes = d.id)`, id).
		Scan(&d.ID, &d.StartedAt, &d.EndedAt, &d.Description, &d.Findings, &d.Complications, &d.Devices, &d.Medications, &d.Specimens,
			&d.SpecimensNote, &d.PostDiagnosis, &d.Note, &d.Condition, &d.RecordedBy, &d.RecordedByName, &d.RecordedAt, &d.Supersedes,
			&d.CorrectionReason)
	var desc *Description
	switch {
	case err == nil:
		desc = &d
	case !errors.Is(err, pgx.ErrNoRows):
		return nil, nil, err
	}
	var a Anesthesia
	err = s.db.QueryRow(ctx, `SELECT a.id, a.technique, a.asa_class, a.started_at, a.ended_at, a.medications, a.complications, a.condition,
			a.recorded_by, u.full_name, a.recorded_at, a.supersedes, a.correction_reason
		FROM surgery.anesthesia a JOIN identity.users u ON u.id = a.recorded_by
		WHERE a.surgery_id = $1 AND NOT EXISTS (SELECT 1 FROM surgery.anesthesia n WHERE n.supersedes = a.id)`, id).
		Scan(&a.ID, &a.Technique, &a.ASAClass, &a.StartedAt, &a.EndedAt, &a.Medications, &a.Complications, &a.Condition, &a.RecordedBy,
			&a.RecordedByName, &a.RecordedAt, &a.Supersedes, &a.CorrectionReason)
	var anes *Anesthesia
	switch {
	case err == nil:
		anes = &a
	case !errors.Is(err, pgx.ErrNoRows):
		return nil, nil, err
	}
	return desc, anes, nil
}

// Detail es la cirugía con su descripción y su anestesia vigentes, y los
// datos del paciente que piden los soportes.
type Detail struct {
	Surgery
	PatientBirthDate string       `json:"patient_birth_date"`
	PatientSex       string       `json:"patient_sex"`
	Description      *Description `json:"description"`
	Anesthesia       *Anesthesia  `json:"anesthesia"`
}

// readable pide relación de cuidado con el paciente y registra la lectura.
func (s *Service) readable(ctx context.Context, patientID, resourceID string) error {
	pr := principal(ctx)
	care, err := s.encounters.HasCare(ctx, pr.UserID, patientID, pr.SiteID)
	if err != nil {
		return err
	}
	action := map[encounters.Care]string{encounters.CareTeam: "surgery.read", encounters.EmergencyCare: "surgery.read_emergency"}[care]
	if action == "" {
		action = "surgery.read_denied"
	}
	if err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error { return record(ctx, tx, action, "surgery", resourceID, patientID) }); err != nil {
		return err
	}
	if care == encounters.NoCare {
		return errNoCare
	}
	return nil
}

// Get devuelve la cirugía con sus registros, con las reglas de la historia.
func (s *Service) Get(ctx context.Context, id string) (Detail, error) {
	if !httpx.ValidUUID(id) {
		return Detail{}, errNotFound
	}
	g, err := s.load(ctx, id)
	if err != nil {
		return Detail{}, err
	}
	if err := s.readable(ctx, g.PatientID, id); err != nil {
		return Detail{}, err
	}
	out := Detail{Surgery: g}
	if out.Description, out.Anesthesia, err = s.records(ctx, id); err != nil {
		return out, err
	}
	found, err := s.patients.Summaries(ctx, []string{g.PatientID})
	if err != nil {
		return out, err
	}
	out.PatientBirthDate, out.PatientSex = found[g.PatientID].BirthDate, found[g.PatientID].Sex
	return out, nil
}

// ForEncounter lista las cirugías de una atención, con las reglas de la historia.
func (s *Service) ForEncounter(ctx context.Context, encounterID string) ([]Surgery, error) {
	if !httpx.ValidUUID(encounterID) {
		return nil, errNotFound
	}
	pr := principal(ctx)
	e, err := s.encounters.Get(ctx, encounterID)
	if err != nil || e.SiteID != pr.SiteID {
		return nil, errNotFound
	}
	if err := s.readable(ctx, e.PatientID, ""); err != nil {
		return nil, err
	}
	return s.list(ctx, `g.encounter_id = $1`, encounterID)
}

// ---------- indicadores ----------

// RoomStats son los indicadores de una sala en el periodo.
type RoomStats struct {
	RoomID        string   `json:"room_id"`
	Code          string   `json:"code"`
	Name          string   `json:"name"`
	Scheduled     int      `json:"scheduled"`
	Completed     int      `json:"completed"`
	Cancelled     int      `json:"cancelled"`
	UsedMinutes   int      `json:"used_minutes"`
	AvailableMins int      `json:"available_minutes"`
	Occupancy     float64  `json:"occupancy"`
	OnTimeStarts  *float64 `json:"on_time_starts"`
}

// SurgeonStats es la productividad de un cirujano en el periodo.
type SurgeonStats struct {
	UserID    string `json:"user_id"`
	FullName  string `json:"full_name"`
	Completed int    `json:"completed"`
	Cancelled int    `json:"cancelled"`
	Minutes   int    `json:"minutes"`
}

// Report son los indicadores de cirugía de la sede, sin datos de pacientes.
type Report struct {
	SiteID   string         `json:"site_id"`
	From     string         `json:"from"`
	To       string         `json:"to"`
	Rooms    []RoomStats    `json:"rooms"`
	Surgeons []SurgeonStats `json:"surgeons"`
	// Cirugías canceladas sobre programadas en el periodo.
	CancellationRate *float64 `json:"cancellation_rate"`
}

// Un inicio es puntual si la entrada a sala es hasta 15 minutos después de
// la hora programada (convención de la institución, no una norma).

// Report calcula ocupación y productividad entre dos fechas (incluidas).
// Ocupación: minutos en sala de las cirugías cumplidas sobre los minutos de
// funcionamiento de la sala (horas por día por días del periodo, hasta hoy).
func (s *Service) Report(ctx context.Context, siteID, fromDay, toDay string) (Report, error) {
	if !httpx.ValidUUID(siteID) {
		return Report{}, bad("Falta la sede", "site_id")
	}
	from, err1 := time.ParseInLocation(time.DateOnly, fromDay, Bogota)
	to, err2 := time.ParseInLocation(time.DateOnly, toDay, Bogota)
	if err1 != nil || err2 != nil || to.Before(from) || to.Sub(from) > 366*24*time.Hour {
		return Report{}, bad("Periodo inválido", "from y to en AAAA-MM-DD, hasta un año")
	}
	end := to.AddDate(0, 0, 1)
	now := s.now().In(Bogota)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, Bogota).AddDate(0, 0, 1)
	days := int(end.Sub(from).Hours() / 24)
	if end.After(today) {
		days = int(today.Sub(from).Hours() / 24)
	}
	if days < 0 {
		days = 0
	}
	out := Report{SiteID: siteID, From: fromDay, To: toDay, Rooms: []RoomStats{}, Surgeons: []SurgeonStats{}}
	rows, err := s.db.Query(ctx, `SELECT r.id, r.code, r.name, r.hours_per_day,
			count(g.id), count(g.id) FILTER (WHERE g.status = 'completed'), count(g.id) FILTER (WHERE g.status = 'cancelled'),
			coalesce(sum(extract(epoch FROM g.ended_at - g.started_at) / 60) FILTER (WHERE g.status = 'completed'), 0)::int,
			count(g.id) FILTER (WHERE g.started_at IS NOT NULL),
			count(g.id) FILTER (WHERE g.started_at IS NOT NULL AND g.started_at <= g.scheduled_start + interval '15 minutes')
		FROM surgery.rooms r LEFT JOIN surgery.surgeries g ON g.room_id = r.id AND g.scheduled_start >= $2 AND g.scheduled_start < $3
		WHERE r.site_id = $1 GROUP BY r.id ORDER BY r.code`, siteID, from, end)
	if err != nil {
		return out, err
	}
	var all, cancelled int
	for rows.Next() {
		var r RoomStats
		var hours, started, onTime int
		if err := rows.Scan(&r.RoomID, &r.Code, &r.Name, &hours, &r.Scheduled, &r.Completed, &r.Cancelled, &r.UsedMinutes, &started, &onTime); err != nil {
			rows.Close()
			return out, err
		}
		r.AvailableMins = hours * 60 * days
		if r.AvailableMins > 0 {
			r.Occupancy = float64(int(float64(r.UsedMinutes)/float64(r.AvailableMins)*1000+0.5)) / 1000
		}
		if started > 0 {
			v := float64(int(float64(onTime)/float64(started)*1000+0.5)) / 1000
			r.OnTimeStarts = &v
		}
		all += r.Scheduled
		cancelled += r.Cancelled
		out.Rooms = append(out.Rooms, r)
	}
	rows.Close()
	if all > 0 {
		v := float64(int(float64(cancelled)/float64(all)*1000+0.5)) / 1000
		out.CancellationRate = &v
	}
	rows, err = s.db.Query(ctx, `SELECT t.user_id, u.full_name, count(*) FILTER (WHERE g.status = 'completed'),
			count(*) FILTER (WHERE g.status = 'cancelled'),
			coalesce(sum(extract(epoch FROM g.ended_at - g.started_at) / 60) FILTER (WHERE g.status = 'completed'), 0)::int
		FROM surgery.team t JOIN surgery.surgeries g ON g.id = t.surgery_id JOIN identity.users u ON u.id = t.user_id
		WHERE t.role = 'surgeon' AND g.site_id = $1 AND g.scheduled_start >= $2 AND g.scheduled_start < $3
		GROUP BY t.user_id, u.full_name ORDER BY 3 DESC, u.full_name`, siteID, from, end)
	if err != nil {
		return out, err
	}
	if out.Surgeons, err = pgx.CollectRows(rows, pgx.RowToStructByPos[SurgeonStats]); err != nil {
		return out, err
	}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		pr := principal(ctx)
		return audit.Record(ctx, tx, audit.Event{ActorID: pr.UserID, Action: "surgery.report", ResourceType: "surgery", SiteID: siteID,
			RequestID: httpx.RequestID(ctx)})
	})
	return out, err
}
