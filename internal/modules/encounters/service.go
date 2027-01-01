// Package encounters registra las atenciones (consulta externa, urgencias,
// hospitalización), su equipo tratante y el acceso de emergencia. De aquí
// sale la relación de cuidado: quién puede leer la historia de qué paciente.
package encounters

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lfposadac/galeno/internal/modules/access"
	"github.com/lfposadac/galeno/internal/modules/patients"
	"github.com/lfposadac/galeno/internal/platform/audit"
	"github.com/lfposadac/galeno/internal/platform/httpx"
	"github.com/lfposadac/galeno/internal/platform/outbox"
)

// TopicClosed es el evento de atención cerrada; de él sale el RDA.
const TopicClosed = "encounters.closed"

const (
	// Quien atendió puede seguir leyendo la historia un tiempo después del
	// cierre (resultados pendientes, epicrisis, seguimiento).
	CareWindowAfterClose = 72 * time.Hour
	// Un acceso de emergencia dura lo justo para atender la urgencia.
	EmergencyAccessTTL = 2 * time.Hour
)

type Service struct {
	db       *pgxpool.Pool
	access   *access.Service
	patients Directory
	now      func() time.Time
	checks   []CloseCheck
}

// CloseCheck revisa, dentro de la transacción del cierre, que la atención se
// pueda cerrar; un error lo impide. Lo registran otros módulos (la historia
// exige la epicrisis firmada en hospitalización) sin que este lea sus tablas.
type CloseCheck func(ctx context.Context, tx pgx.Tx, encounterID, scope string) error

// AddCloseCheck agrega una revisión al cierre. Se llama al armar los servicios.
func (s *Service) AddCloseCheck(c CloseCheck) { s.checks = append(s.checks, c) }

func NewService(db *pgxpool.Pool, acc *access.Service, patients Directory, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{db: db, access: acc, patients: patients, now: now}
}

// View devuelve una atención a quien puede verla: en la sede de la petición y
// con relación de cuidado con el paciente, o con admisiones en la sede. A los
// demás les responde como si no existiera.
func (s *Service) View(ctx context.Context, id string) (Encounter, error) {
	pr, _ := httpx.PrincipalFrom(ctx)
	e, err := s.Get(ctx, id)
	if err != nil {
		return e, err
	}
	if e.SiteID != pr.SiteID {
		return Encounter{}, errNotFound
	}
	care, err := s.HasCare(ctx, pr.UserID, e.PatientID, pr.SiteID)
	if err != nil || care != NoCare {
		return e, err
	}
	ok, err := s.access.Can(ctx, pr.UserID, pr.SiteID, access.AdmissionsManage)
	if err != nil {
		return Encounter{}, err
	}
	if !ok {
		return Encounter{}, errNotFound
	}
	return e, nil
}

var errNotFound = httpx.Errf(http.StatusNotFound, "No encontrado", "")

func bad(title, detail string) error { return httpx.Errf(http.StatusBadRequest, title, detail) }

func record(ctx context.Context, tx pgx.Tx, e audit.Event) error {
	pr, _ := httpx.PrincipalFrom(ctx)
	e.ActorID, e.RequestID = pr.UserID, httpx.RequestID(ctx)
	if e.SiteID == "" {
		e.SiteID = pr.SiteID
	}
	return audit.Record(ctx, tx, e)
}

// Practitioner son los datos profesionales de una persona del personal.
type Practitioner struct {
	UserID     string  `json:"user_id"`
	Profession string  `json:"profession"`
	ReTHUS     *string `json:"rethus"`
	Specialty  *string `json:"specialty"`
	// Documento de identidad: lo piden la descripción quirúrgica, el registro
	// de anestesia y la epicrisis (Res. 2284 de 2023, anexo técnico 1).
	DocumentType   *string `json:"document_type"`
	DocumentNumber *string `json:"document_number"`
}

var (
	professions = map[string]bool{"medicine": true, "nursing": true, "nursing_assistant": true, "bacteriology": true,
		"pharmaceutical_chemistry": true, "pharmacy_regent": true, "other": true}
	rethusRe   = regexp.MustCompile(`^[A-Z0-9-]{4,30}$`)
	staffDocs  = map[string]bool{"CC": true, "CE": true, "PA": true, "PE": true, "PT": true, "DE": true, "CD": true}
	staffDocRe = regexp.MustCompile(`^[A-Z0-9-]{3,20}$`)
)

func (s *Service) SavePractitioner(ctx context.Context, in Practitioner) (Practitioner, error) {
	if !professions[in.Profession] {
		return in, bad("Profesión inválida", "medicine, nursing, nursing_assistant, bacteriology, pharmaceutical_chemistry, pharmacy_regent u other")
	}
	if in.ReTHUS != nil {
		v := strings.ToUpper(strings.TrimSpace(*in.ReTHUS))
		if !rethusRe.MatchString(v) {
			return in, bad("Registro ReTHUS inválido", "Letras, números o guiones (4 a 30)")
		}
		in.ReTHUS = &v
	}
	if in.Specialty != nil {
		v := strings.TrimSpace(*in.Specialty)
		if n := utf8.RuneCountInString(v); n < 2 || n > 120 {
			return in, bad("Especialidad inválida", "Entre 2 y 120 caracteres")
		}
		in.Specialty = &v
	}
	if (in.DocumentType == nil) != (in.DocumentNumber == nil) {
		return in, bad("El documento va con su tipo y su número", "document_type y document_number")
	}
	if in.DocumentType != nil {
		t, n := strings.ToUpper(strings.TrimSpace(*in.DocumentType)), strings.ToUpper(strings.TrimSpace(*in.DocumentNumber))
		if !staffDocs[t] || !staffDocRe.MatchString(n) {
			return in, bad("Documento inválido", "CC, CE, PA, PE, PT, DE o CD y un número de 3 a 20 caracteres")
		}
		in.DocumentType, in.DocumentNumber = &t, &n
	}
	pr, _ := httpx.PrincipalFrom(ctx)
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `INSERT INTO encounters.practitioners (user_id, profession, rethus, specialty, document_type, document_number, updated_by)
			SELECT id, $2, $3, $4, $6, $7, $5 FROM identity.users WHERE id = $1
			ON CONFLICT (user_id) DO UPDATE SET profession = $2, rethus = $3, specialty = $4, document_type = $6, document_number = $7,
				updated_by = $5, updated_at = now()`,
			in.UserID, in.Profession, in.ReTHUS, in.Specialty, pr.UserID, in.DocumentType, in.DocumentNumber)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errNotFound
		}
		return record(ctx, tx, audit.Event{Action: "encounters.practitioner_saved", ResourceType: "user", ResourceID: in.UserID})
	})
	return in, err
}

// Member es una persona del equipo tratante.
type Member struct {
	UserID   string `json:"user_id"`
	FullName string `json:"full_name"`
	Role     string `json:"role"`
}

// PatientRef identifica al paciente en las listas de trabajo.
type PatientRef struct {
	DocumentType   string `json:"document_type"`
	DocumentNumber string `json:"document_number"`
	FullName       string `json:"full_name"`
	// Edad y sexo van en la banda del paciente: cambian decisiones clínicas.
	BirthDate string `json:"birth_date"`
	Sex       string `json:"sex"`
	HasPhoto  bool   `json:"has_photo"`
}

// Directory es lo que la atención necesita del módulo de pacientes.
type Directory interface {
	Summaries(ctx context.Context, ids []string) (map[string]patients.Summary, error)
}

// Encounter es una atención.
type Encounter struct {
	ID string `json:"id"`
	// AdmissionNumber es el número único de ingreso: CODIGO-SEDE-AAAA-NNNNNN.
	AdmissionNumber string     `json:"admission_number"`
	PatientID       string     `json:"patient_id"`
	Patient         PatientRef `json:"patient"`
	SiteID          string     `json:"site_id"`
	Scope           string     `json:"scope"`
	Service         string     `json:"service"`
	Status          string     `json:"status"`
	OpenedAt        time.Time  `json:"opened_at"`
	ClosedAt        *time.Time `json:"closed_at"`
	// AttendedAt es el inicio de la consulta médica tras el triage (urgencias).
	AttendedAt *time.Time `json:"attended_at"`
	CareTeam   []Member   `json:"care_team"`
}

var scopes = map[string]bool{"outpatient": true, "emergency": true, "inpatient": true}

// OpenInput abre una atención con su profesional tratante.
type OpenInput struct {
	PatientID   string `json:"patient_id"`
	Scope       string `json:"scope"`
	Service     string `json:"service"`
	AttendingID string `json:"attending_id"`
}

// Open abre la atención en la sede de la petición. El tratante debe poder
// escribir historia clínica en esa sede.
func (s *Service) Open(ctx context.Context, in OpenInput) (Encounter, error) {
	pr, _ := httpx.PrincipalFrom(ctx)
	in.Service = strings.TrimSpace(in.Service)
	switch {
	case !httpx.ValidUUID(in.PatientID) || !httpx.ValidUUID(in.AttendingID):
		return Encounter{}, bad("Paciente o profesional inválido", "")
	case !scopes[in.Scope]:
		return Encounter{}, bad("Ámbito inválido", "outpatient, emergency o inpatient")
	case utf8.RuneCountInString(in.Service) < 2 || utf8.RuneCountInString(in.Service) > 120:
		return Encounter{}, bad("Servicio inválido", "Por ejemplo: Medicina general")
	}
	ok, err := s.access.Can(ctx, in.AttendingID, pr.SiteID, access.ClinicalWrite)
	if err != nil {
		return Encounter{}, err
	}
	if !ok {
		return Encounter{}, httpx.Errf(http.StatusConflict, "El profesional no puede atender en esta sede", "Necesita un rol clínico vigente en la sede")
	}
	found, err := s.patients.Summaries(ctx, []string{in.PatientID})
	if err != nil {
		return Encounter{}, err
	}
	if _, ok := found[in.PatientID]; !ok {
		return Encounter{}, httpx.Errf(http.StatusNotFound, "Paciente no encontrado", "")
	}
	var id string
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		number, err := nextAdmission(ctx, tx, pr.SiteID, s.now())
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `INSERT INTO encounters.encounters (patient_id, site_id, scope, service, opened_by, opened_at, admission_number)
			VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id`,
			in.PatientID, pr.SiteID, in.Scope, in.Service, pr.UserID, s.now(), number).Scan(&id)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO encounters.care_team (encounter_id, user_id, role, added_by, added_at) VALUES ($1, $2, 'attending', $3, $4)`,
			id, in.AttendingID, pr.UserID, s.now()); err != nil {
			return err
		}
		return record(ctx, tx, audit.Event{Action: "encounters.open", ResourceType: "encounter", ResourceID: id, PatientID: in.PatientID})
	})
	if err != nil {
		return Encounter{}, err
	}
	return s.Get(ctx, id)
}

// nextAdmission toma el siguiente número de ingreso de la sede. El contador se
// bloquea hasta que termina la transacción: si la atención no se crea, el
// número no se gasta, y dos admisiones a la vez nunca reciben el mismo.
func nextAdmission(ctx context.Context, tx pgx.Tx, siteID string, at time.Time) (string, error) {
	var number string
	err := tx.QueryRow(ctx, `WITH c AS (
			INSERT INTO encounters.admission_counters (site_id, year, last)
			VALUES ($1, extract(year FROM $2::timestamptz AT TIME ZONE 'America/Bogota')::int, 1)
			ON CONFLICT (site_id, year) DO UPDATE SET last = encounters.admission_counters.last + 1
			RETURNING year, last)
		SELECT s.code || '-' || c.year || '-' || lpad(c.last::text, greatest(6, length(c.last::text)), '0')
		FROM c JOIN platform.sites s ON s.id = $1`, siteID, at).Scan(&number)
	return number, err
}

var admissionNumber = regexp.MustCompile(`^[A-Z0-9-]{1,20}-[0-9]{4}-[0-9]{6,}$`)

// ByAdmission busca la atención por su número de ingreso (el que lleva la
// manilla) en la sede de la petición, con las mismas reglas que View.
func (s *Service) ByAdmission(ctx context.Context, number string) (Encounter, error) {
	pr, _ := httpx.PrincipalFrom(ctx)
	if !admissionNumber.MatchString(number) {
		return Encounter{}, bad("Número de ingreso inválido", "Formato: CODIGO-SEDE-AAAA-NNNNNN")
	}
	var id string
	err := s.db.QueryRow(ctx, `SELECT id FROM encounters.encounters WHERE site_id = $1 AND admission_number = $2`,
		pr.SiteID, number).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Encounter{}, errNotFound
	}
	if err != nil {
		return Encounter{}, err
	}
	return s.View(ctx, id)
}

// Admission es lo mínimo de una atención para procesos administrativos
// (facturación): sin equipo ni nada clínico.
type Admission struct {
	ID              string
	AdmissionNumber string
	PatientID       string
	Scope           string
}

// AdmissionAt busca una atención de la sede por número de ingreso, sin
// exigir relación de cuidado: solo devuelve identificadores.
func (s *Service) AdmissionAt(ctx context.Context, number string) (Admission, error) {
	pr, _ := httpx.PrincipalFrom(ctx)
	if !admissionNumber.MatchString(number) {
		return Admission{}, bad("Número de ingreso inválido", "Formato: CODIGO-SEDE-AAAA-NNNNNN")
	}
	var a Admission
	err := s.db.QueryRow(ctx, `SELECT id, admission_number, patient_id, scope FROM encounters.encounters
		WHERE site_id = $1 AND admission_number = $2`, pr.SiteID, number).Scan(&a.ID, &a.AdmissionNumber, &a.PatientID, &a.Scope)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, errNotFound
	}
	return a, err
}

// Get devuelve la atención con su equipo vigente.
func (s *Service) Get(ctx context.Context, id string) (Encounter, error) {
	var e Encounter
	err := s.db.QueryRow(ctx, `SELECT id, admission_number, patient_id, site_id, scope, service, status, opened_at, closed_at,
		attended_at FROM encounters.encounters WHERE id = $1`, id).
		Scan(&e.ID, &e.AdmissionNumber, &e.PatientID, &e.SiteID, &e.Scope, &e.Service, &e.Status, &e.OpenedAt, &e.ClosedAt,
			&e.AttendedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return e, errNotFound
	}
	if err != nil {
		return e, err
	}
	rows, err := s.db.Query(ctx, `SELECT c.user_id, u.full_name, c.role FROM encounters.care_team c
		JOIN identity.users u ON u.id = c.user_id WHERE c.encounter_id = $1 AND c.removed_at IS NULL ORDER BY c.added_at`, id)
	if err != nil {
		return e, err
	}
	if e.CareTeam, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Member]); err != nil {
		return e, err
	}
	found, err := s.patients.Summaries(ctx, []string{e.PatientID})
	if p, ok := found[e.PatientID]; ok {
		e.Patient = PatientRef{DocumentType: p.DocumentType, DocumentNumber: p.DocumentNumber, FullName: p.FullName,
			BirthDate: p.BirthDate, Sex: p.Sex, HasPhoto: p.HasPhoto}
	}
	return e, err
}

// List devuelve las atenciones abiertas de la sede (para admisiones), o las
// del usuario si mine es true.
func (s *Service) List(ctx context.Context, siteID, userID string, mine bool) ([]Encounter, error) {
	query := `SELECT e.id FROM encounters.encounters e WHERE e.site_id = $1 AND e.status = 'open' ORDER BY e.opened_at`
	args := []any{siteID}
	if mine {
		query = `SELECT e.id FROM encounters.encounters e JOIN encounters.care_team c ON c.encounter_id = e.id AND c.removed_at IS NULL
			WHERE e.site_id = $1 AND e.status = 'open' AND c.user_id = $2 ORDER BY e.opened_at`
		args = append(args, userID)
	}
	rows, err := s.db.Query(ctx, query+` LIMIT 200`, args...)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	out := make([]Encounter, 0, len(ids))
	for _, id := range ids {
		e, err := s.Get(ctx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}

var memberRoles = map[string]bool{"attending": true, "consultant": true, "nursing": true, "support": true}

// AddMember suma a alguien al equipo de una atención abierta. Debe tener en
// la sede un rol que le permita leer pacientes.
func (s *Service) AddMember(ctx context.Context, encounterID, userID, role string) error {
	if !memberRoles[role] {
		return bad("Rol en el equipo inválido", "attending, consultant, nursing o support")
	}
	if !httpx.ValidUUID(userID) {
		return bad("Usuario inválido", "")
	}
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var site, patient, status string
		err := tx.QueryRow(ctx, `SELECT site_id, patient_id, status FROM encounters.encounters WHERE id = $1 FOR UPDATE`, encounterID).Scan(&site, &patient, &status)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		pr, _ := httpx.PrincipalFrom(ctx)
		if site != pr.SiteID {
			return errNotFound
		}
		if status != "open" {
			return httpx.Errf(http.StatusConflict, "La atención no está abierta", "")
		}
		ok, err := s.access.Can(ctx, userID, site, access.PatientsRead)
		if err != nil {
			return err
		}
		if !ok {
			return httpx.Errf(http.StatusConflict, "Esa persona no tiene un rol asistencial en esta sede", "")
		}
		_, err = tx.Exec(ctx, `INSERT INTO encounters.care_team (encounter_id, user_id, role, added_by, added_at) VALUES ($1, $2, $3, $4, $5)`,
			encounterID, userID, role, pr.UserID, s.now())
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return httpx.Errf(http.StatusConflict, "Ya está en el equipo", "")
		}
		if err != nil {
			return err
		}
		return record(ctx, tx, audit.Event{Action: "encounters.member_added", ResourceType: "encounter", ResourceID: encounterID, PatientID: patient})
	})
}

func (s *Service) RemoveMember(ctx context.Context, encounterID, userID string) error {
	pr, _ := httpx.PrincipalFrom(ctx)
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var patient string
		err := tx.QueryRow(ctx, `UPDATE encounters.care_team c SET removed_at = $3, removed_by = $4
			FROM encounters.encounters e WHERE e.id = c.encounter_id AND c.encounter_id = $1 AND c.user_id = $2
			AND c.removed_at IS NULL AND c.role <> 'attending' AND e.site_id = $5 RETURNING e.patient_id`,
			encounterID, userID, s.now(), pr.UserID, pr.SiteID).Scan(&patient)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.Errf(http.StatusNotFound, "No encontrado", "El tratante no se retira: se cierra la atención")
		}
		if err != nil {
			return err
		}
		return record(ctx, tx, audit.Event{Action: "encounters.member_removed", ResourceType: "encounter", ResourceID: encounterID, PatientID: patient})
	})
}

// Close cierra la atención. Solo su profesional tratante puede hacerlo.
func (s *Service) Close(ctx context.Context, encounterID string) (Encounter, error) {
	pr, _ := httpx.PrincipalFrom(ctx)
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var patient, scope string
		err := tx.QueryRow(ctx, `UPDATE encounters.encounters e SET status = 'closed', closed_at = $2, closed_by = $3
			WHERE e.id = $1 AND e.status = 'open' AND e.site_id = $4 AND EXISTS (SELECT 1 FROM encounters.care_team c
			  WHERE c.encounter_id = e.id AND c.user_id = $3 AND c.role = 'attending' AND c.removed_at IS NULL)
			RETURNING patient_id, scope`, encounterID, s.now(), pr.UserID, pr.SiteID).Scan(&patient, &scope)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.Errf(http.StatusConflict, "No puedes cerrar esta atención", "Debe estar abierta y ser tuya como tratante")
		}
		if err != nil {
			return err
		}
		for _, check := range s.checks {
			if err := check(ctx, tx, encounterID, scope); err != nil {
				return err
			}
		}
		// El Resumen Digital de Atención (Res. 1888 de 2025) sale por el outbox.
		if err := outbox.Enqueue(ctx, tx, TopicClosed, encounterID, s.now()); err != nil {
			return err
		}
		return record(ctx, tx, audit.Event{Action: "encounters.close", ResourceType: "encounter", ResourceID: encounterID, PatientID: patient})
	})
	if err != nil {
		return Encounter{}, err
	}
	return s.Get(ctx, encounterID)
}

// Care es el motivo por el que alguien puede ver la historia de un paciente.
type Care string

const (
	NoCare        Care = ""
	CareTeam      Care = "care_team"
	EmergencyCare Care = "emergency_access"
)

// HasCare dice si el usuario tiene relación de cuidado con el paciente en la
// sede: está en el equipo de una atención abierta (o cerrada hace menos de
// 72 horas) o tiene un acceso de emergencia vigente.
func (s *Service) HasCare(ctx context.Context, userID, patientID, siteID string) (Care, error) {
	var team, emergency bool
	err := s.db.QueryRow(ctx, `SELECT
		EXISTS (SELECT 1 FROM encounters.encounters e JOIN encounters.care_team c ON c.encounter_id = e.id
			WHERE e.patient_id = $2 AND e.site_id = $3 AND c.user_id = $1 AND c.removed_at IS NULL
			  AND (e.status = 'open' OR (e.status = 'closed' AND e.closed_at > $5))),
		EXISTS (SELECT 1 FROM encounters.emergency_access a
			WHERE a.user_id = $1 AND a.patient_id = $2 AND a.site_id = $3 AND a.expires_at > $4)`,
		userID, patientID, siteID, s.now(), s.now().Add(-CareWindowAfterClose)).Scan(&team, &emergency)
	switch {
	case err != nil:
		return NoCare, err
	case team:
		return CareTeam, nil
	case emergency:
		return EmergencyCare, nil
	}
	return NoCare, nil
}

// Emergency es un acceso de emergencia.
type Emergency struct {
	ID         string     `json:"id"`
	UserID     string     `json:"user_id"`
	PatientID  string     `json:"patient_id"`
	SiteID     string     `json:"site_id"`
	Reason     string     `json:"reason"`
	GrantedAt  time.Time  `json:"granted_at"`
	ExpiresAt  time.Time  `json:"expires_at"`
	ReviewedAt *time.Time `json:"reviewed_at"`
	Justified  *bool      `json:"justified"`
	ReviewNote *string    `json:"review_note"`
}

// BreakGlass abre un acceso de emergencia de dos horas con justificación.
func (s *Service) BreakGlass(ctx context.Context, patientID, reason string) (Emergency, error) {
	pr, _ := httpx.PrincipalFrom(ctx)
	reason = strings.TrimSpace(reason)
	if n := utf8.RuneCountInString(reason); n < 20 || n > 500 {
		return Emergency{}, bad("Justificación insuficiente", "Explica la urgencia en 20 a 500 caracteres; auditoría interna la revisará")
	}
	found, err := s.patients.Summaries(ctx, []string{patientID})
	if err != nil {
		return Emergency{}, err
	}
	if _, ok := found[patientID]; !ok {
		return Emergency{}, errNotFound
	}
	out := Emergency{UserID: pr.UserID, PatientID: patientID, SiteID: pr.SiteID, Reason: reason, GrantedAt: s.now(), ExpiresAt: s.now().Add(EmergencyAccessTTL)}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `INSERT INTO encounters.emergency_access (user_id, patient_id, site_id, reason, granted_at, expires_at)
			VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`,
			pr.UserID, patientID, pr.SiteID, reason, out.GrantedAt, out.ExpiresAt).Scan(&out.ID)
		if err != nil {
			return err
		}
		return record(ctx, tx, audit.Event{Action: "records.emergency_access", ResourceType: "patient", ResourceID: out.ID,
			PatientID: patientID, Reason: reason})
	})
	return out, err
}

// Pending lista los accesos de emergencia sin revisar, los más antiguos primero.
func (s *Service) Pending(ctx context.Context) ([]Emergency, error) {
	rows, err := s.db.Query(ctx, `SELECT id, user_id, patient_id, site_id, reason, granted_at, expires_at, reviewed_at, justified, review_note
		FROM encounters.emergency_access WHERE reviewed_at IS NULL ORDER BY granted_at LIMIT 200`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Emergency])
}

// Review deja la conclusión de auditoría interna. Nadie revisa su propio acceso.
func (s *Service) Review(ctx context.Context, id string, justified bool, note string) error {
	pr, _ := httpx.PrincipalFrom(ctx)
	note = strings.TrimSpace(note)
	if n := utf8.RuneCountInString(note); n < 5 || n > 500 {
		return bad("Nota de revisión inválida", "Entre 5 y 500 caracteres")
	}
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var owner, patient string
		err := tx.QueryRow(ctx, `SELECT user_id, patient_id FROM encounters.emergency_access WHERE id = $1 AND reviewed_at IS NULL FOR UPDATE`, id).Scan(&owner, &patient)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		if owner == pr.UserID {
			return httpx.Errf(http.StatusForbidden, "No puedes revisar tu propio acceso de emergencia", "")
		}
		if _, err := tx.Exec(ctx, `UPDATE encounters.emergency_access SET reviewed_at = $2, reviewed_by = $3, justified = $4, review_note = $5 WHERE id = $1`,
			id, s.now(), pr.UserID, justified, note); err != nil {
			return err
		}
		return record(ctx, tx, audit.Event{Action: "records.emergency_reviewed", ResourceType: "emergency_access", ResourceID: id, PatientID: patient})
	})
}

// PractitionerOf devuelve los datos profesionales de una persona, o nil si no
// los tiene registrados.
func (s *Service) PractitionerOf(ctx context.Context, userID string) (*Practitioner, error) {
	var p Practitioner
	err := s.db.QueryRow(ctx, `SELECT user_id, profession, rethus, specialty, document_type, document_number
		FROM encounters.practitioners WHERE user_id = $1`, userID).
		Scan(&p.UserID, &p.Profession, &p.ReTHUS, &p.Specialty, &p.DocumentType, &p.DocumentNumber)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}
