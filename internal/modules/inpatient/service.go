// Package inpatient maneja las camas de la sede y quién las ocupa: unidades
// con su tipo de cuidado y complejidad, estados de la cama (disponible, en
// desinfección, en mantenimiento), asignación y traslados con su historia, y
// el censo diario.
package inpatient

import (
	"context"
	"errors"
	"math"
	"net/http"
	"regexp"
	"strings"
	"time"
	_ "time/tzdata" // la hora de Colombia, aunque el sistema no tenga la base de zonas
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lfposadac/galeno/internal/modules/encounters"
	"github.com/lfposadac/galeno/internal/modules/patients"
	"github.com/lfposadac/galeno/internal/platform/audit"
	"github.com/lfposadac/galeno/internal/platform/httpx"
)

// Bogota es la zona del censo: el día es el de Colombia.
var Bogota = func() *time.Location {
	l, err := time.LoadLocation("America/Bogota")
	if err != nil {
		panic(err)
	}
	return l
}()

// Encounters es lo que las camas necesitan de las atenciones.
type Encounters interface {
	Get(ctx context.Context, id string) (encounters.Encounter, error)
	View(ctx context.Context, id string) (encounters.Encounter, error)
}

// Patients da nombre y documento para el mapa de camas.
type Patients interface {
	Summaries(ctx context.Context, ids []string) (map[string]patients.Summary, error)
}

type Service struct {
	db         *pgxpool.Pool
	encounters Encounters
	patients   Patients
	now        func() time.Time
}

func NewService(db *pgxpool.Pool, e Encounters, p Patients, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{db: db, encounters: e, patients: p, now: now}
}

var (
	errNotFound = httpx.Errf(http.StatusNotFound, "No encontrado", "")
	codeRe      = regexp.MustCompile(`^[A-Z0-9-]{1,20}$`)
	careTypes   = map[string]bool{
		"adult": true, "pediatric": true, "obstetric": true, "neonatal_basic": true,
		"intermediate_adult": true, "intensive_adult": true, "intermediate_pediatric": true, "intensive_pediatric": true,
		"intermediate_neonatal": true, "intensive_neonatal": true, "mental_health": true, "emergency_observation": true,
	}
	complexities = map[string]bool{"low": true, "medium": true, "high": true}
	bedStates    = map[string]bool{"available": true, "cleaning": true, "maintenance": true}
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

func isUnique(err error, constraint string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505" && (constraint == "" || pgErr.ConstraintName == constraint)
}

// ---------- unidades ----------

// Ward es una unidad de la sede: un piso de hospitalización, una UCI, la
// observación de urgencias.
type Ward struct {
	ID         string `json:"id"`
	Code       string `json:"code"`
	Name       string `json:"name"`
	CareType   string `json:"care_type"`
	Complexity string `json:"complexity"`
	Active     bool   `json:"active"`
}

type WardInput struct {
	Code       string `json:"code"`
	Name       string `json:"name"`
	CareType   string `json:"care_type"`
	Complexity string `json:"complexity"`
}

func (s *Service) Wards(ctx context.Context) ([]Ward, error) {
	rows, err := s.db.Query(ctx, `SELECT id, code, name, care_type, complexity, active FROM inpatient.wards
		WHERE site_id = $1 ORDER BY active DESC, code`, principal(ctx).SiteID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Ward])
}

func (s *Service) CreateWard(ctx context.Context, in WardInput) (Ward, error) {
	in.Code = strings.ToUpper(strings.TrimSpace(in.Code))
	in.Name = strings.TrimSpace(in.Name)
	switch {
	case !codeRe.MatchString(in.Code):
		return Ward{}, bad("Código inválido", "Mayúsculas, números y guiones, hasta 20")
	case utf8.RuneCountInString(in.Name) < 2 || utf8.RuneCountInString(in.Name) > 120:
		return Ward{}, bad("Escribe el nombre de la unidad", "Entre 2 y 120 caracteres")
	case !careTypes[in.CareType]:
		return Ward{}, bad("Tipo de cuidado inválido", "")
	case !complexities[in.Complexity]:
		return Ward{}, bad("Complejidad inválida", "low, medium o high")
	}
	pr := principal(ctx)
	w := Ward{Code: in.Code, Name: in.Name, CareType: in.CareType, Complexity: in.Complexity, Active: true}
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `INSERT INTO inpatient.wards (site_id, code, name, care_type, complexity, created_at)
			VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`, pr.SiteID, in.Code, in.Name, in.CareType, in.Complexity, s.now()).Scan(&w.ID)
		if isUnique(err, "") {
			return conflict("Ya existe una unidad con ese código en la sede", "")
		}
		if err != nil {
			return err
		}
		return record(ctx, tx, "inpatient.ward_create", "ward", w.ID, "")
	})
	return w, err
}

// ---------- camas ----------

// Occupant es quien ocupa una cama: datos para ubicarlo, nada clínico.
type Occupant struct {
	EncounterID     string    `json:"encounter_id"`
	AdmissionNumber string    `json:"admission_number"`
	PatientID       string    `json:"patient_id"`
	FullName        string    `json:"full_name"`
	DocumentType    string    `json:"document_type"`
	DocumentNumber  string    `json:"document_number"`
	Since           time.Time `json:"since"`
}

// Bed es una cama con su estado; State es "occupied" mientras tenga una
// estancia abierta.
type Bed struct {
	ID             string    `json:"id"`
	WardID         string    `json:"ward_id"`
	Code           string    `json:"code"`
	Room           *string   `json:"room"`
	State          string    `json:"state"`
	StateChangedAt time.Time `json:"state_changed_at"`
	Active         bool      `json:"active"`
	Occupant       *Occupant `json:"occupant"`
}

type BedInput struct {
	WardID string  `json:"ward_id"`
	Code   string  `json:"code"`
	Room   *string `json:"room"`
}

func (s *Service) CreateBed(ctx context.Context, in BedInput) (Bed, error) {
	in.Code = strings.ToUpper(strings.TrimSpace(in.Code))
	if in.Room != nil {
		r := strings.TrimSpace(*in.Room)
		in.Room = &r
		if r == "" {
			in.Room = nil
		} else if utf8.RuneCountInString(r) > 40 {
			return Bed{}, bad("Habitación demasiado larga", "Hasta 40 caracteres")
		}
	}
	if !codeRe.MatchString(in.Code) {
		return Bed{}, bad("Código inválido", "Mayúsculas, números y guiones, hasta 20")
	}
	if !httpx.ValidUUID(in.WardID) {
		return Bed{}, bad("Elige la unidad", "ward_id")
	}
	pr := principal(ctx)
	now := s.now()
	b := Bed{WardID: in.WardID, Code: in.Code, Room: in.Room, State: "available", StateChangedAt: now, Active: true}
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM inpatient.wards WHERE id = $1 AND site_id = $2 AND active)`,
			in.WardID, pr.SiteID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return bad("Esa unidad no existe en la sede", "")
		}
		err := tx.QueryRow(ctx, `INSERT INTO inpatient.beds (site_id, ward_id, code, room, state_changed_at)
			VALUES ($1, $2, $3, $4, $5) RETURNING id`, pr.SiteID, in.WardID, in.Code, in.Room, now).Scan(&b.ID)
		if isUnique(err, "") {
			return conflict("Ya existe una cama con ese código en la sede", "")
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO inpatient.bed_states (bed_id, state, note, changed_by, changed_at)
			VALUES ($1, 'available', 'Cama nueva', $2, $3)`, b.ID, pr.UserID, now); err != nil {
			return err
		}
		return record(ctx, tx, "inpatient.bed_create", "bed", b.ID, "")
	})
	return b, err
}

// Beds es el mapa de camas de la sede: estado de cada una y quién la ocupa.
// Muestra nombres, así que la consulta queda en la bitácora.
func (s *Service) Beds(ctx context.Context) ([]Bed, error) {
	pr := principal(ctx)
	rows, err := s.db.Query(ctx, `SELECT b.id, b.ward_id, b.code, b.room, b.state, b.state_changed_at, b.active,
			st.encounter_id, e.admission_number, st.patient_id, st.started_at
		FROM inpatient.beds b
		JOIN inpatient.wards w ON w.id = b.ward_id
		LEFT JOIN inpatient.stays st ON st.bed_id = b.id AND st.ended_at IS NULL
		LEFT JOIN encounters.encounters e ON e.id = st.encounter_id
		WHERE b.site_id = $1 ORDER BY w.code, b.code`, pr.SiteID)
	if err != nil {
		return nil, err
	}
	out := []Bed{}
	var patientIDs []string
	for rows.Next() {
		var b Bed
		var enc, number, patient *string
		var since *time.Time
		if err := rows.Scan(&b.ID, &b.WardID, &b.Code, &b.Room, &b.State, &b.StateChangedAt, &b.Active, &enc, &number, &patient, &since); err != nil {
			rows.Close()
			return nil, err
		}
		if enc != nil {
			b.State = "occupied"
			b.Occupant = &Occupant{EncounterID: *enc, AdmissionNumber: *number, PatientID: *patient, Since: *since}
			patientIDs = append(patientIDs, *patient)
		}
		out = append(out, b)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(patientIDs) > 0 {
		found, err := s.patients.Summaries(ctx, patientIDs)
		if err != nil {
			return nil, err
		}
		for i := range out {
			o := out[i].Occupant
			if o == nil {
				continue
			}
			p := found[o.PatientID]
			o.FullName, o.DocumentType, o.DocumentNumber = p.FullName, p.DocumentType, p.DocumentNumber
		}
	}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error { return record(ctx, tx, "inpatient.bed_map", "site", pr.SiteID, "") })
	return out, err
}

type StateInput struct {
	State string  `json:"state"`
	Note  *string `json:"note"`
}

// SetState cambia el estado de una cama libre: desinfección al quedar libre,
// mantenimiento cuando no se puede usar, disponible cuando está lista.
func (s *Service) SetState(ctx context.Context, bedID string, in StateInput) (Bed, error) {
	if !bedStates[in.State] {
		return Bed{}, bad("Estado inválido", "available, cleaning o maintenance")
	}
	if in.Note != nil {
		n := strings.TrimSpace(*in.Note)
		in.Note = &n
		if n == "" {
			in.Note = nil
		} else if utf8.RuneCountInString(n) > 300 {
			return Bed{}, bad("Nota demasiado larga", "Hasta 300 caracteres")
		}
	}
	if !httpx.ValidUUID(bedID) {
		return Bed{}, errNotFound
	}
	pr := principal(ctx)
	now := s.now()
	var b Bed
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT id, ward_id, code, room, state, active FROM inpatient.beds
			WHERE id = $1 AND site_id = $2 FOR UPDATE`, bedID, pr.SiteID).Scan(&b.ID, &b.WardID, &b.Code, &b.Room, &b.State, &b.Active)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		var occupied bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM inpatient.stays WHERE bed_id = $1 AND ended_at IS NULL)`, bedID).
			Scan(&occupied); err != nil {
			return err
		}
		if occupied {
			return conflict("La cama está ocupada", "Primero se traslada o egresa al paciente")
		}
		if b.State == in.State {
			return conflict("La cama ya está en ese estado", "")
		}
		if _, err := tx.Exec(ctx, `UPDATE inpatient.beds SET state = $2, state_changed_at = $3 WHERE id = $1`, bedID, in.State, now); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO inpatient.bed_states (bed_id, state, note, changed_by, changed_at)
			VALUES ($1, $2, $3, $4, $5)`, bedID, in.State, in.Note, pr.UserID, now); err != nil {
			return err
		}
		b.State, b.StateChangedAt = in.State, now
		return record(ctx, tx, "inpatient.bed_state", "bed", bedID, "")
	})
	return b, err
}

// ---------- asignación y traslados ----------

type AssignInput struct {
	BedID  string  `json:"bed_id"`
	Reason *string `json:"reason"`
}

// Stay es el paso de un paciente por una cama.
type Stay struct {
	ID             string     `json:"id"`
	BedID          string     `json:"bed_id"`
	BedCode        string     `json:"bed_code"`
	Room           *string    `json:"room"`
	WardName       string     `json:"ward_name"`
	StartedAt      time.Time  `json:"started_at"`
	StartedByName  string     `json:"started_by_name"`
	TransferReason *string    `json:"transfer_reason"`
	EndedAt        *time.Time `json:"ended_at"`
	EndReason      *string    `json:"end_reason"`
}

// Assign ubica al paciente de una atención en una cama. Si ya tenía cama es
// un traslado: pide el motivo, cierra la estancia anterior y esa cama pasa a
// desinfección.
func (s *Service) Assign(ctx context.Context, encounterID string, in AssignInput) ([]Stay, error) {
	var reason *string
	if in.Reason != nil {
		if r := strings.TrimSpace(*in.Reason); r != "" {
			reason = &r
		}
	}
	if reason != nil && (utf8.RuneCountInString(*reason) < 3 || utf8.RuneCountInString(*reason) > 300) {
		return nil, bad("Motivo del traslado inválido", "Entre 3 y 300 caracteres")
	}
	if !httpx.ValidUUID(in.BedID) {
		return nil, bad("Elige la cama", "bed_id")
	}
	if !httpx.ValidUUID(encounterID) {
		return nil, errNotFound
	}
	pr := principal(ctx)
	e, err := s.encounters.Get(ctx, encounterID)
	if err != nil {
		return nil, err
	}
	if e.SiteID != pr.SiteID {
		return nil, errNotFound
	}
	if e.Status != "open" {
		return nil, conflict("La atención no está abierta", "")
	}
	if e.Scope != "inpatient" && e.Scope != "emergency" {
		return nil, conflict("Solo hospitalización y urgencias usan cama", "")
	}
	now := s.now()
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var state string
		var active bool
		err := tx.QueryRow(ctx, `SELECT state, active FROM inpatient.beds WHERE id = $1 AND site_id = $2 FOR UPDATE`, in.BedID, pr.SiteID).
			Scan(&state, &active)
		if errors.Is(err, pgx.ErrNoRows) {
			return bad("Esa cama no existe en la sede", "")
		}
		if err != nil {
			return err
		}
		if !active {
			return conflict("La cama está inactiva", "")
		}
		var currentID, currentBed *string
		err = tx.QueryRow(ctx, `SELECT id, bed_id FROM inpatient.stays WHERE encounter_id = $1 AND ended_at IS NULL FOR UPDATE`, encounterID).
			Scan(&currentID, &currentBed)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if currentBed != nil && *currentBed == in.BedID {
			return conflict("El paciente ya está en esa cama", "")
		}
		if state != "available" {
			return conflict("La cama no está disponible", "Está en desinfección o en mantenimiento")
		}
		action := "inpatient.bed_assign"
		if currentID != nil {
			if reason == nil {
				return bad("Escribe el motivo del traslado", "El paciente ya tiene cama")
			}
			if _, err := tx.Exec(ctx, `UPDATE inpatient.stays SET ended_at = $2, ended_by = $3, end_reason = 'transfer' WHERE id = $1`,
				*currentID, now, pr.UserID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE inpatient.beds SET state = 'cleaning', state_changed_at = $2 WHERE id = $1`, *currentBed, now); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO inpatient.bed_states (bed_id, state, note, changed_by, changed_at)
				VALUES ($1, 'cleaning', 'Traslado', $2, $3)`, *currentBed, pr.UserID, now); err != nil {
				return err
			}
			action = "inpatient.transfer"
		} else {
			reason = nil // la primera cama no es un traslado
		}
		var stayID string
		err = tx.QueryRow(ctx, `INSERT INTO inpatient.stays (encounter_id, patient_id, site_id, bed_id, started_at, started_by, transfer_reason)
			VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id`, encounterID, e.PatientID, pr.SiteID, in.BedID, now, pr.UserID, reason).Scan(&stayID)
		if isUnique(err, "stays_open_bed") {
			return conflict("La cama está ocupada", "")
		}
		if err != nil {
			return err
		}
		return record(ctx, tx, action, "stay", stayID, e.PatientID)
	})
	if err != nil {
		return nil, err
	}
	return s.stays(ctx, encounterID)
}

// Stays es la historia de camas de una atención, a quien puede ver la atención.
func (s *Service) Stays(ctx context.Context, encounterID string) ([]Stay, error) {
	e, err := s.encounters.View(ctx, encounterID)
	if err != nil {
		return nil, err
	}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error { return record(ctx, tx, "inpatient.stays_read", "encounter", e.ID, e.PatientID) })
	if err != nil {
		return nil, err
	}
	return s.stays(ctx, encounterID)
}

func (s *Service) stays(ctx context.Context, encounterID string) ([]Stay, error) {
	rows, err := s.db.Query(ctx, `SELECT st.id, st.bed_id, b.code, b.room, w.name, st.started_at, u.full_name, st.transfer_reason,
			st.ended_at, st.end_reason
		FROM inpatient.stays st
		JOIN inpatient.beds b ON b.id = st.bed_id
		JOIN inpatient.wards w ON w.id = b.ward_id
		JOIN identity.users u ON u.id = st.started_by
		WHERE st.encounter_id = $1 ORDER BY st.started_at DESC`, encounterID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Stay])
}

// ---------- censo ----------

// CensusRow es el censo de una unidad en un día de Colombia.
type CensusRow struct {
	WardID       string   `json:"ward_id"`
	WardCode     string   `json:"ward_code"`
	WardName     string   `json:"ward_name"`
	CareType     string   `json:"care_type"`
	Beds         int      `json:"beds"`
	Admissions   int      `json:"admissions"`
	TransfersIn  int      `json:"transfers_in"`
	TransfersOut int      `json:"transfers_out"`
	Discharges   int      `json:"discharges"`
	Census       int      `json:"census"`
	Occupancy    *float64 `json:"occupancy"`
}

// Census cuenta, por unidad, los ingresos a cama, los traslados, los egresos
// y los pacientes en cama al cierre del día (o ahora, si el día es hoy).
func (s *Service) Census(ctx context.Context, day string) ([]CensusRow, error) {
	d, err := time.ParseInLocation(time.DateOnly, day, Bogota)
	if err != nil {
		return nil, bad("Fecha inválida", "AAAA-MM-DD")
	}
	from, to := d, d.AddDate(0, 0, 1)
	now := s.now()
	if from.After(now) {
		return nil, bad("Fecha futura", "El censo es de hoy o de días pasados")
	}
	cut := to
	if cut.After(now) {
		cut = now
	}
	rows, err := s.db.Query(ctx, `SELECT w.id, w.code, w.name, w.care_type,
			(SELECT count(*) FROM inpatient.beds b WHERE b.ward_id = w.id AND b.active),
			count(*) FILTER (WHERE st.started_at >= $2 AND st.started_at < $3 AND st.transfer_reason IS NULL),
			count(*) FILTER (WHERE st.started_at >= $2 AND st.started_at < $3 AND st.transfer_reason IS NOT NULL),
			count(*) FILTER (WHERE st.ended_at >= $2 AND st.ended_at < $3 AND st.end_reason = 'transfer'),
			count(*) FILTER (WHERE st.ended_at >= $2 AND st.ended_at < $3 AND st.end_reason = 'discharge'),
			count(*) FILTER (WHERE st.started_at < $4 AND (st.ended_at IS NULL OR st.ended_at >= $4))
		FROM inpatient.wards w
		LEFT JOIN inpatient.beds b ON b.ward_id = w.id
		LEFT JOIN inpatient.stays st ON st.bed_id = b.id AND st.started_at < $3 AND (st.ended_at IS NULL OR st.ended_at >= $2)
		WHERE w.site_id = $1 AND w.active
		GROUP BY w.id ORDER BY w.code`, principal(ctx).SiteID, from, to, cut)
	if err != nil {
		return nil, err
	}
	out := []CensusRow{}
	for rows.Next() {
		var c CensusRow
		if err := rows.Scan(&c.WardID, &c.WardCode, &c.WardName, &c.CareType, &c.Beds, &c.Admissions, &c.TransfersIn,
			&c.TransfersOut, &c.Discharges, &c.Census); err != nil {
			rows.Close()
			return nil, err
		}
		if c.Beds > 0 {
			o := math.Round(float64(c.Census)/float64(c.Beds)*100) / 100
			c.Occupancy = &o
		}
		out = append(out, c)
	}
	rows.Close()
	return out, rows.Err()
}
