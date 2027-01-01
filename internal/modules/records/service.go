// Package records es la historia clínica: notas por atención (consulta,
// evolución, enfermería) con diagnósticos CIE-10. Una nota se escribe en
// borrador, la firma su autor y desde ahí no cambia: se corrige con una nota
// nueva que la reemplaza. Leer exige rol clínico y relación de cuidado, y cada
// lectura queda en la bitácora.
package records

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lfposadac/galeno/internal/modules/access"
	"github.com/lfposadac/galeno/internal/modules/encounters"
	"github.com/lfposadac/galeno/internal/platform/audit"
	"github.com/lfposadac/galeno/internal/platform/httpx"
)

type Service struct {
	db       *pgxpool.Pool
	access   *access.Service
	care     *encounters.Service
	patients encounters.Directory
	coverage Coverage
	now      func() time.Time
}

func NewService(db *pgxpool.Pool, acc *access.Service, care *encounters.Service, patients encounters.Directory, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	s := &Service{db: db, access: acc, care: care, patients: patients, now: now}
	if care != nil {
		care.AddCloseCheck(s.closeCheck)
	}
	return s
}

var (
	errNotFound = httpx.Errf(http.StatusNotFound, "No encontrado", "")
	errNoCare   = httpx.Errf(http.StatusForbidden, "Sin relación de cuidado con este paciente",
		"Debes estar en el equipo de una de sus atenciones en esta sede, o abrir un acceso de emergencia justificado")
	errNotAuthor = httpx.Errf(http.StatusForbidden, "Solo el autor modifica o firma su borrador", "")
)

func bad(title, detail string) error { return httpx.Errf(http.StatusBadRequest, title, detail) }

// Secciones permitidas en el contenido de una nota.
var sections = map[string]bool{
	"reason": true, "current_illness": true, "history": true, "review_of_systems": true,
	"physical_exam": true, "vital_signs": true, "analysis": true, "plan": true, "nursing_note": true,
}

// Diagnosis es un diagnóstico CIE-10 de una nota.
type Diagnosis struct {
	Code        string `json:"code"`
	Description string `json:"description,omitempty"`
	Role        string `json:"role"`
	Type        string `json:"type"`
}

// Input es lo que escribe el profesional.
type Input struct {
	Kind      string            `json:"kind"`
	Content   map[string]string `json:"content"`
	Diagnoses []Diagnosis       `json:"diagnoses"`
	// Modelo de historia (opcional) y sus campos; las fórmulas las calcula el servidor.
	Template *TemplateRef      `json:"template"`
	Fields   map[string]string `json:"fields"`
	// Solo en la epicrisis: condición al egreso e incapacidad.
	Discharge *Discharge `json:"discharge"`
}

func (in *Input) validate() error {
	if len(in.Content) == 0 && len(in.Fields) == 0 {
		return bad("La nota está vacía", "")
	}
	allowed, list := sections, "reason, current_illness, history, review_of_systems, physical_exam, vital_signs, analysis, plan o nursing_note"
	if in.Kind == "epicrisis" {
		allowed, list = epicrisisSections, epicrisisList
	}
	for k, v := range in.Content {
		if !allowed[k] {
			return bad("Sección desconocida: "+k, list)
		}
		if utf8.RuneCountInString(v) > 10000 {
			return bad("Sección demasiado larga: "+k, "Hasta 10.000 caracteres")
		}
	}
	principals := 0
	seen := map[string]bool{}
	for i := range in.Diagnoses {
		d := &in.Diagnoses[i]
		d.Code = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(d.Code), ".", ""))
		d.Description = ""
		if d.Role != "principal" && d.Role != "related" {
			return bad("Rol de diagnóstico inválido", "principal o related")
		}
		if d.Type != "presumptive" && d.Type != "confirmed_new" && d.Type != "confirmed_repeat" {
			return bad("Tipo de diagnóstico inválido", "presumptive, confirmed_new o confirmed_repeat")
		}
		if seen[d.Code] {
			return bad("Diagnóstico repetido: "+d.Code, "")
		}
		seen[d.Code] = true
		if d.Role == "principal" {
			principals++
		}
	}
	if principals > 1 {
		return bad("Solo un diagnóstico principal por nota", "")
	}
	if in.Kind == "nursing" && len(in.Diagnoses) > 0 {
		return bad("Las notas de enfermería no llevan diagnósticos médicos", "")
	}
	return in.validateDischarge()
}

// permissionFor es el permiso que exige escribir cada tipo de nota.
func permissionFor(kind string) (access.Permission, error) {
	switch kind {
	case "consultation", "evolution", "epicrisis":
		return access.ClinicalWrite, nil
	case "nursing":
		return access.NursingWrite, nil
	case "order":
		return access.ClinicalOrder, nil
	case "prescription":
		return access.ClinicalPrescribe, nil
	}
	return access.Permission{}, bad("Tipo de nota inválido", "consultation, evolution, nursing o epicrisis")
}

// Note es una nota de la historia.
type Note struct {
	ID           string            `json:"id"`
	EncounterID  string            `json:"encounter_id"`
	PatientID    string            `json:"patient_id"`
	AuthorID     string            `json:"author_id"`
	AuthorName   string            `json:"author_name"`
	Kind         string            `json:"kind"`
	Content      map[string]string `json:"content"`
	Diagnoses    []Diagnosis       `json:"diagnoses"`
	Status       string            `json:"status"`
	CreatedAt    time.Time         `json:"created_at"`
	SignedAt     *time.Time        `json:"signed_at"`
	Supersedes   *string           `json:"supersedes"`
	AmendReason  *string           `json:"amend_reason"`
	SupersededBy *string           `json:"superseded_by"`
	Template     *TemplateRef      `json:"template"`
	Fields       map[string]string `json:"fields"`
	Discharge    *Discharge        `json:"discharge"`
}

func record(ctx context.Context, tx pgx.Tx, action, noteID, patientID string) error {
	return recordAs(ctx, tx, action, "clinical_note", noteID, patientID)
}

func recordAs(ctx context.Context, tx pgx.Tx, action, resourceType, id, patientID string) error {
	pr, _ := httpx.PrincipalFrom(ctx)
	ev := audit.Event{ActorID: pr.UserID, Action: action, ResourceType: resourceType,
		PatientID: patientID, SiteID: pr.SiteID, RequestID: httpx.RequestID(ctx)}
	if id != "" {
		ev.ResourceID = id
	}
	return audit.Record(ctx, tx, ev)
}

// canWrite exige el permiso del tipo de nota en la sede y estar en el equipo
// de la atención (el acceso de emergencia permite leer, no escribir).
func (s *Service) canWrite(ctx context.Context, tx pgx.Tx, encounterID, kind string) (patientID string, err error) {
	pr, _ := httpx.PrincipalFrom(ctx)
	perm, err := permissionFor(kind)
	if err != nil {
		return "", err
	}
	ok, err := s.access.Can(ctx, pr.UserID, pr.SiteID, perm)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", access.ErrForbidden
	}
	var status string
	var member bool
	err = tx.QueryRow(ctx, `SELECT e.patient_id, e.status, EXISTS (SELECT 1 FROM encounters.care_team c
		WHERE c.encounter_id = e.id AND c.user_id = $2 AND c.removed_at IS NULL)
		FROM encounters.encounters e WHERE e.id = $1 AND e.site_id = $3`, encounterID, pr.UserID, pr.SiteID).Scan(&patientID, &status, &member)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", errNotFound
	}
	if err != nil {
		return "", err
	}
	if !member {
		return "", httpx.Errf(http.StatusForbidden, "No estás en el equipo de esta atención", "Pide a admisiones que te sume al equipo")
	}
	if status != "open" {
		return "", httpx.Errf(http.StatusConflict, "La atención está cerrada", "Una corrección sí se puede hacer sobre una nota firmada")
	}
	return patientID, nil
}

func saveDiagnoses(ctx context.Context, tx pgx.Tx, noteID string, ds []Diagnosis) error {
	if _, err := tx.Exec(ctx, `DELETE FROM records.diagnoses WHERE note_id = $1`, noteID); err != nil {
		return err
	}
	for _, d := range ds {
		_, err := tx.Exec(ctx, `INSERT INTO records.diagnoses (note_id, code, role, type) VALUES ($1, $2, $3, $4)`, noteID, d.Code, d.Role, d.Type)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			return bad("Código CIE-10 desconocido: "+d.Code, "Búscalo en /v1/reference/icd10")
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// Create escribe un borrador en una atención abierta.
func (s *Service) Create(ctx context.Context, encounterID string, in Input) (Note, error) {
	if err := in.validate(); err != nil {
		return Note{}, err
	}
	pr, _ := httpx.PrincipalFrom(ctx)
	var id string
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		patientID, err := s.canWrite(ctx, tx, encounterID, in.Kind)
		if err != nil {
			return err
		}
		if in.Kind == "epicrisis" {
			if err := epicrisisAllowed(ctx, tx, encounterID); err != nil {
				return err
			}
		}
		tcode, tver, fields, err := s.applyTemplate(ctx, tx, in.Kind, &in, s.now())
		if err != nil {
			return err
		}
		content, _ := json.Marshal(in.Content)
		err = tx.QueryRow(ctx, `INSERT INTO records.notes (encounter_id, patient_id, author_id, kind, content, created_at, template_code, template_version, fields)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING id`, encounterID, patientID, pr.UserID, in.Kind, content, s.now(), tcode, tver, fields).Scan(&id)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return errEpicrisisExists
		}
		if err != nil {
			return err
		}
		if err := saveDiagnoses(ctx, tx, id, in.Diagnoses); err != nil {
			return err
		}
		if err := saveDischarge(ctx, tx, id, in.Discharge); err != nil {
			return err
		}
		return record(ctx, tx, "records.create", id, patientID)
	})
	if err != nil {
		return Note{}, err
	}
	return s.load(ctx, id)
}

// draft bloquea un borrador del autor.
func (s *Service) draft(ctx context.Context, tx pgx.Tx, noteID string) (patientID, kind string, err error) {
	pr, _ := httpx.PrincipalFrom(ctx)
	var author, status string
	err = tx.QueryRow(ctx, `SELECT n.patient_id, n.kind, n.author_id, n.status FROM records.notes n
		JOIN encounters.encounters e ON e.id = n.encounter_id WHERE n.id = $1 AND e.site_id = $2 FOR UPDATE OF n`,
		noteID, pr.SiteID).Scan(&patientID, &kind, &author, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", errNotFound
	}
	if err != nil {
		return "", "", err
	}
	if author != pr.UserID {
		return "", "", errNotAuthor
	}
	if status != "draft" {
		return "", "", httpx.Errf(http.StatusConflict, "La nota ya está firmada", "Corrígela con POST /v1/notes/{id}/amend")
	}
	return patientID, kind, nil
}

// Update reemplaza el contenido de un borrador propio.
func (s *Service) Update(ctx context.Context, noteID string, in Input) (Note, error) {
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		patientID, kind, err := s.draft(ctx, tx, noteID)
		if err != nil {
			return err
		}
		in.Kind = kind
		if err := in.validate(); err != nil {
			return err
		}
		tcode, tver, fields, err := s.applyTemplate(ctx, tx, kind, &in, s.now())
		if err != nil {
			return err
		}
		content, _ := json.Marshal(in.Content)
		if _, err := tx.Exec(ctx, `UPDATE records.notes SET content = $2, template_code = $3, template_version = $4, fields = $5 WHERE id = $1`,
			noteID, content, tcode, tver, fields); err != nil {
			return err
		}
		if err := saveDiagnoses(ctx, tx, noteID, in.Diagnoses); err != nil {
			return err
		}
		if err := saveDischarge(ctx, tx, noteID, in.Discharge); err != nil {
			return err
		}
		return record(ctx, tx, "records.update_draft", noteID, patientID)
	})
	if err != nil {
		return Note{}, err
	}
	return s.load(ctx, noteID)
}

// Sign firma el borrador. Una nota de consulta exige diagnóstico principal.
func (s *Service) Sign(ctx context.Context, noteID string) (Note, error) {
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		patientID, kind, err := s.draft(ctx, tx, noteID)
		if err != nil {
			return err
		}
		if kind == "consultation" {
			var principal bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM records.diagnoses WHERE note_id = $1 AND role = 'principal')`, noteID).Scan(&principal); err != nil {
				return err
			}
			if !principal {
				return httpx.Errf(http.StatusConflict, "Falta el diagnóstico principal", "Una nota de consulta se firma con un diagnóstico principal CIE-10")
			}
		}
		if kind == "epicrisis" {
			if err := epicrisisComplete(ctx, tx, noteID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE records.notes SET status = 'signed', signed_at = $2 WHERE id = $1`, noteID, s.now()); err != nil {
			return err
		}
		return record(ctx, tx, "records.sign", noteID, patientID)
	})
	if err != nil {
		return Note{}, err
	}
	return s.load(ctx, noteID)
}

// Amend corrige una nota firmada con un borrador nuevo que la reemplaza. Lo
// puede hacer el autor o alguien del equipo con el mismo permiso, aunque la
// atención ya esté cerrada (dentro de la ventana de cuidado).
func (s *Service) Amend(ctx context.Context, noteID, reason string, in Input) (Note, error) {
	pr, _ := httpx.PrincipalFrom(ctx)
	reason = strings.TrimSpace(reason)
	if n := utf8.RuneCountInString(reason); n < 10 || n > 500 {
		return Note{}, bad("Explica la corrección", "Entre 10 y 500 caracteres")
	}
	var id string
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var encounterID, patientID, kind, status string
		err := tx.QueryRow(ctx, `SELECT n.encounter_id, n.patient_id, n.kind, n.status FROM records.notes n
			JOIN encounters.encounters e ON e.id = n.encounter_id WHERE n.id = $1 AND e.site_id = $2`, noteID, pr.SiteID).
			Scan(&encounterID, &patientID, &kind, &status)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		if status != "signed" {
			return httpx.Errf(http.StatusConflict, "Solo se corrigen notas firmadas", "Un borrador se edita directamente")
		}
		in.Kind = kind
		if err := in.validate(); err != nil {
			return err
		}
		perm, _ := permissionFor(kind)
		ok, err := s.access.Can(ctx, pr.UserID, pr.SiteID, perm)
		if err != nil {
			return err
		}
		care, err := s.care.HasCare(ctx, pr.UserID, patientID, pr.SiteID)
		if err != nil {
			return err
		}
		if !ok || care != encounters.CareTeam {
			return httpx.Errf(http.StatusForbidden, "No puedes corregir esta nota", "Debes tener el mismo permiso y estar en el equipo tratante")
		}
		tcode, tver, fields, err := s.applyTemplate(ctx, tx, kind, &in, s.now())
		if err != nil {
			return err
		}
		content, _ := json.Marshal(in.Content)
		err = tx.QueryRow(ctx, `INSERT INTO records.notes (encounter_id, patient_id, author_id, kind, content, supersedes, amend_reason, created_at, template_code, template_version, fields)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11) RETURNING id`, encounterID, patientID, pr.UserID, kind, content, noteID, reason, s.now(), tcode, tver, fields).Scan(&id)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return httpx.Errf(http.StatusConflict, "Esa nota ya fue corregida", "Corrige la versión más reciente")
		}
		if err != nil {
			return err
		}
		if err := saveDiagnoses(ctx, tx, id, in.Diagnoses); err != nil {
			return err
		}
		if err := saveDischarge(ctx, tx, id, in.Discharge); err != nil {
			return err
		}
		return record(ctx, tx, "records.amend", id, patientID)
	})
	if err != nil {
		return Note{}, err
	}
	return s.load(ctx, id)
}

const noteCols = `n.id, n.encounter_id, n.patient_id, n.author_id, u.full_name, n.kind, n.content, n.status, n.created_at,
	n.signed_at, n.supersedes, n.amend_reason, (SELECT r.id FROM records.notes r WHERE r.supersedes = n.id),
	n.template_code, n.template_version, n.fields`

func (s *Service) scanNotes(ctx context.Context, rows pgx.Rows) ([]Note, error) {
	notes, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Note, error) {
		var n Note
		var content, fields []byte
		var tcode *string
		var tver *int
		err := r.Scan(&n.ID, &n.EncounterID, &n.PatientID, &n.AuthorID, &n.AuthorName, &n.Kind, &content, &n.Status, &n.CreatedAt,
			&n.SignedAt, &n.Supersedes, &n.AmendReason, &n.SupersededBy, &tcode, &tver, &fields)
		if err == nil {
			err = json.Unmarshal(content, &n.Content)
		}
		if err == nil && tcode != nil {
			n.Template = &TemplateRef{Code: *tcode, Version: *tver}
			err = json.Unmarshal(fields, &n.Fields)
		}
		return n, err
	})
	if err != nil {
		return nil, err
	}
	for i := range notes {
		drows, err := s.db.Query(ctx, `SELECT d.code, i.description, d.role, d.type FROM records.diagnoses d
			JOIN reference.icd10 i ON i.code = d.code WHERE d.note_id = $1 ORDER BY d.role DESC, d.code`, notes[i].ID)
		if err != nil {
			return nil, err
		}
		if notes[i].Diagnoses, err = pgx.CollectRows(drows, pgx.RowToStructByPos[Diagnosis]); err != nil {
			return nil, err
		}
		if notes[i].Kind == "epicrisis" {
			if notes[i].Discharge, err = loadDischarge(ctx, s.db, notes[i].ID); err != nil {
				return nil, err
			}
		}
	}
	return notes, nil
}

func (s *Service) load(ctx context.Context, id string) (Note, error) {
	rows, err := s.db.Query(ctx, `SELECT `+noteCols+` FROM records.notes n JOIN identity.users u ON u.id = n.author_id WHERE n.id = $1`, id)
	if err != nil {
		return Note{}, err
	}
	notes, err := s.scanNotes(ctx, rows)
	if err != nil {
		return Note{}, err
	}
	if len(notes) == 0 {
		return Note{}, errNotFound
	}
	return notes[0], nil
}

// readable verifica la relación de cuidado y registra la lectura. Leer con
// acceso de emergencia queda marcado aparte.
func (s *Service) readable(ctx context.Context, tx pgx.Tx, patientID, noteID string) error {
	pr, _ := httpx.PrincipalFrom(ctx)
	care, err := s.care.HasCare(ctx, pr.UserID, patientID, pr.SiteID)
	if err != nil {
		return err
	}
	switch care {
	case encounters.CareTeam:
		return record(ctx, tx, "records.read", noteID, patientID)
	case encounters.EmergencyCare:
		return record(ctx, tx, "records.read_emergency", noteID, patientID)
	}
	if err := record(ctx, tx, "records.read_denied", noteID, patientID); err != nil {
		return err
	}
	return errNoCare
}

// Get lee una nota. Los borradores solo los ve su autor.
func (s *Service) Get(ctx context.Context, noteID string) (Note, error) {
	n, err := s.load(ctx, noteID)
	if err != nil {
		return Note{}, err
	}
	pr, _ := httpx.PrincipalFrom(ctx)
	if n.Status == "draft" && n.AuthorID != pr.UserID {
		return Note{}, errNotFound
	}
	err = s.inTx(ctx, func(tx pgx.Tx) error { return s.readable(ctx, tx, n.PatientID, n.ID) })
	if err != nil {
		return Note{}, err
	}
	return n, nil
}

// inTx confirma la transacción aunque haya un error de usuario, para que el
// intento denegado quede registrado.
func (s *Service) inTx(ctx context.Context, fn func(tx pgx.Tx) error) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	ferr := fn(tx)
	var userErr *httpx.Error
	if ferr != nil && !errors.As(ferr, &userErr) {
		return ferr
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	return ferr
}

// Record devuelve la historia del paciente en toda la institución: notas
// firmadas (las corregidas indican su reemplazo) y los borradores propios.
func (s *Service) Record(ctx context.Context, patientID string) ([]Note, error) {
	found, err := s.patients.Summaries(ctx, []string{patientID})
	if err != nil {
		return nil, err
	}
	if _, ok := found[patientID]; !ok {
		return nil, errNotFound
	}
	if err := s.inTx(ctx, func(tx pgx.Tx) error { return s.readable(ctx, tx, patientID, "") }); err != nil {
		return nil, err
	}
	pr, _ := httpx.PrincipalFrom(ctx)
	rows, err := s.db.Query(ctx, `SELECT `+noteCols+` FROM records.notes n JOIN identity.users u ON u.id = n.author_id
		WHERE n.patient_id = $1 AND (n.status = 'signed' OR n.author_id = $2) ORDER BY n.created_at DESC LIMIT 500`, patientID, pr.UserID)
	if err != nil {
		return nil, err
	}
	return s.scanNotes(ctx, rows)
}

// SearchICD10 busca por código o descripción (sin tildes).
func (s *Service) SearchICD10(ctx context.Context, q string) ([]Diagnosis, error) {
	q = strings.TrimSpace(q)
	if utf8.RuneCountInString(q) < 2 {
		return nil, bad("Búsqueda muy corta", "Al menos 2 caracteres")
	}
	like := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q)
	rows, err := s.db.Query(ctx, `SELECT code, description, '', '' FROM reference.icd10
		WHERE code LIKE upper(replace($1, '.', '')) || '%'
		   OR lower(public.unaccent('public.unaccent', description)) LIKE '%' || lower(public.unaccent('public.unaccent', $1)) || '%'
		ORDER BY code LIMIT 20`, like)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Diagnosis])
}

// CurrentSigned devuelve las notas firmadas vigentes de una atención: las que
// fueron corregidas se reemplazan por su corrección. Es un acceso de sistema
// para documentos que salen del hospital; quien los arma registra el acceso.
func (s *Service) CurrentSigned(ctx context.Context, encounterID string) ([]Note, error) {
	rows, err := s.db.Query(ctx, `SELECT `+noteCols+` FROM records.notes n JOIN identity.users u ON u.id = n.author_id
		WHERE n.encounter_id = $1 AND n.status = 'signed'
		  AND NOT EXISTS (SELECT 1 FROM records.notes r WHERE r.supersedes = n.id AND r.status = 'signed')
		ORDER BY n.signed_at, n.id`, encounterID)
	if err != nil {
		return nil, err
	}
	return s.scanNotes(ctx, rows)
}
