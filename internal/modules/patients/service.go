// Package patients es el índice maestro de pacientes: identificación con los
// tipos de documento de SISPRO, datos demográficos con historia de cambios y
// autorizaciones de tratamiento de datos (Ley 1581 de 2012). Cada lectura,
// búsqueda y cambio queda en la bitácora con el paciente afectado.
package patients

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lfposadac/galeno/internal/platform/audit"
	"github.com/lfposadac/galeno/internal/platform/httpx"
)

type Service struct {
	db  *pgxpool.Pool
	now func() time.Time
}

func NewService(db *pgxpool.Pool, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{db: db, now: now}
}

// Patient son los datos demográficos. Los campos opcionales van como punteros.
type Patient struct {
	ID               string    `json:"id"`
	DocumentType     string    `json:"document_type"`
	DocumentNumber   string    `json:"document_number"`
	FirstName        string    `json:"first_name"`
	MiddleName       *string   `json:"middle_name"`
	FirstSurname     string    `json:"first_surname"`
	SecondSurname    *string   `json:"second_surname"`
	BirthDate        string    `json:"birth_date"`
	Sex              string    `json:"sex"`
	CountryCode      string    `json:"country_code"`
	MunicipalityCode *string   `json:"municipality_code"`
	Address          *string   `json:"address"`
	Phone            *string   `json:"phone"`
	Email            *string   `json:"email"`
	UpdatedAt        time.Time `json:"updated_at"`
	HasPhoto         bool      `json:"has_photo"`
}

// Input es lo que se registra o actualiza.
type Input struct {
	DocumentType     string  `json:"document_type"`
	DocumentNumber   string  `json:"document_number"`
	FirstName        string  `json:"first_name"`
	MiddleName       *string `json:"middle_name"`
	FirstSurname     string  `json:"first_surname"`
	SecondSurname    *string `json:"second_surname"`
	BirthDate        string  `json:"birth_date"`
	Sex              string  `json:"sex"`
	CountryCode      string  `json:"country_code"`
	MunicipalityCode *string `json:"municipality_code"`
	Address          *string `json:"address"`
	Phone            *string `json:"phone"`
	Email            *string `json:"email"`
}

var (
	docNumberRe = regexp.MustCompile(`^[A-Z0-9-]{4,20}$`)
	digitsRe    = regexp.MustCompile(`^[0-9]+$`)
	countryRe   = regexp.MustCompile(`^[0-9]{3}$`)
	divipolaRe  = regexp.MustCompile(`^[0-9]{5}$`)
	phoneRe     = regexp.MustCompile(`^[0-9+ ()-]{7,20}$`)
	emailRe     = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
)

func bad(field, detail string) error {
	return httpx.Errf(http.StatusBadRequest, "Dato inválido: "+field, detail)
}

func trimPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := strings.TrimSpace(*p)
	if v == "" {
		return nil
	}
	return &v
}

// normalize limpia espacios, pasa el documento a mayúsculas y valida contra
// las reglas de RIPS (Documento técnico 1 de la Res. 948 de 2026).
func (in *Input) normalize(today time.Time) error {
	in.DocumentType = strings.ToUpper(strings.TrimSpace(in.DocumentType))
	in.DocumentNumber = strings.ToUpper(strings.TrimSpace(in.DocumentNumber))
	in.FirstName, in.FirstSurname = strings.TrimSpace(in.FirstName), strings.TrimSpace(in.FirstSurname)
	in.MiddleName, in.SecondSurname = trimPtr(in.MiddleName), trimPtr(in.SecondSurname)
	in.MunicipalityCode, in.Address, in.Phone = trimPtr(in.MunicipalityCode), trimPtr(in.Address), trimPtr(in.Phone)
	if in.Email = trimPtr(in.Email); in.Email != nil {
		e := strings.ToLower(*in.Email)
		in.Email = &e
	}
	if in.CountryCode = strings.TrimSpace(in.CountryCode); in.CountryCode == "" {
		in.CountryCode = "170"
	}
	in.Sex = strings.ToUpper(strings.TrimSpace(in.Sex))

	if !docNumberRe.MatchString(in.DocumentNumber) {
		return bad("número de documento", "Entre 4 y 20 letras, números o guiones")
	}
	for _, n := range []struct {
		field string
		v     *string
	}{{"primer nombre", &in.FirstName}, {"primer apellido", &in.FirstSurname}, {"segundo nombre", in.MiddleName}, {"segundo apellido", in.SecondSurname}} {
		if n.v != nil && (utf8.RuneCountInString(*n.v) < 1 || utf8.RuneCountInString(*n.v) > 60) {
			return bad(n.field, "Entre 1 y 60 caracteres")
		}
	}
	birth, err := time.Parse(time.DateOnly, in.BirthDate)
	if err != nil || birth.Year() < 1900 || birth.After(today) {
		return bad("fecha de nacimiento", "Formato AAAA-MM-DD, no futura")
	}
	if in.Sex != "M" && in.Sex != "F" && in.Sex != "I" {
		return bad("sexo", "M, F o I (indeterminado), como en RIPS")
	}
	if !countryRe.MatchString(in.CountryCode) {
		return bad("país", "Código ISO 3166-1 numérico de 3 dígitos (170 es Colombia)")
	}
	if in.MunicipalityCode != nil && !divipolaRe.MatchString(*in.MunicipalityCode) {
		return bad("municipio", "Código DIVIPOLA de 5 dígitos")
	}
	if in.CountryCode == "170" && in.MunicipalityCode == nil {
		return bad("municipio", "Obligatorio cuando el paciente reside en Colombia")
	}
	if in.Address != nil && utf8.RuneCountInString(*in.Address) > 200 {
		return bad("dirección", "Hasta 200 caracteres")
	}
	if in.Phone != nil && !phoneRe.MatchString(*in.Phone) {
		return bad("teléfono", "Entre 7 y 20 dígitos, espacios, +, paréntesis o guiones")
	}
	if in.Email != nil && (len(*in.Email) > 254 || !emailRe.MatchString(*in.Email)) {
		return bad("correo", "")
	}
	return nil
}

// checkDocumentType confirma que el tipo exista en la tabla de referencia y,
// si es numérico, que el número solo tenga dígitos.
func checkDocumentType(ctx context.Context, tx pgx.Tx, in Input) error {
	var numeric bool
	err := tx.QueryRow(ctx, `SELECT numeric FROM reference.document_types WHERE code = $1`, in.DocumentType).Scan(&numeric)
	if errors.Is(err, pgx.ErrNoRows) {
		return bad("tipo de documento", "Usa un código de la tabla TipoIdPISIS (CC, TI, RC, CE, PA…)")
	}
	if err != nil {
		return err
	}
	if numeric && !digitsRe.MatchString(in.DocumentNumber) {
		return bad("número de documento", "Este tipo de documento solo lleva dígitos")
	}
	return nil
}

const cols = `id, document_type, document_number, first_name, middle_name, first_surname, second_surname,
	to_char(birth_date, 'YYYY-MM-DD'), sex, country_code, municipality_code, address, phone, email, updated_at,
	EXISTS (SELECT 1 FROM patients.photos ph WHERE ph.patient_id = patients.id)`

func scan(r pgx.Row) (Patient, error) {
	var p Patient
	err := r.Scan(&p.ID, &p.DocumentType, &p.DocumentNumber, &p.FirstName, &p.MiddleName, &p.FirstSurname, &p.SecondSurname,
		&p.BirthDate, &p.Sex, &p.CountryCode, &p.MunicipalityCode, &p.Address, &p.Phone, &p.Email, &p.UpdatedAt, &p.HasPhoto)
	return p, err
}

func record(ctx context.Context, tx pgx.Tx, actor, action, patientID string) error {
	pr, _ := httpx.PrincipalFrom(ctx)
	return audit.Record(ctx, tx, audit.Event{ActorID: actor, Action: action, ResourceType: "patient",
		ResourceID: patientID, PatientID: patientID, SiteID: pr.SiteID, RequestID: httpx.RequestID(ctx)})
}

var errDuplicate = httpx.Errf(http.StatusConflict, "Ya existe un paciente con ese documento", "Búscalo por tipo y número de documento")

// Register crea al paciente.
func (s *Service) Register(ctx context.Context, actor string, in Input) (Patient, error) {
	if err := in.normalize(s.now()); err != nil {
		return Patient{}, err
	}
	var out Patient
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := checkDocumentType(ctx, tx, in); err != nil {
			return err
		}
		var err error
		out, err = scan(tx.QueryRow(ctx, `INSERT INTO patients.patients (document_type, document_number, first_name, middle_name,
			first_surname, second_surname, birth_date, sex, country_code, municipality_code, address, phone, email, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14) RETURNING `+cols,
			in.DocumentType, in.DocumentNumber, in.FirstName, in.MiddleName, in.FirstSurname, in.SecondSurname, in.BirthDate,
			in.Sex, in.CountryCode, in.MunicipalityCode, in.Address, in.Phone, in.Email, actor))
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return errDuplicate
		}
		if err != nil {
			return err
		}
		return record(ctx, tx, actor, "patients.register", out.ID)
	})
	return out, err
}

// Get lee un paciente y deja constancia de quién lo leyó.
func (s *Service) Get(ctx context.Context, actor, id string) (Patient, error) {
	var out Patient
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var err error
		out, err = scan(tx.QueryRow(ctx, `SELECT `+cols+` FROM patients.patients WHERE id = $1`, id))
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.Errf(http.StatusNotFound, "No encontrado", "")
		}
		if err != nil {
			return err
		}
		return record(ctx, tx, actor, "patients.read", id)
	})
	return out, err
}

// Update reemplaza los datos demográficos y guarda la versión anterior.
func (s *Service) Update(ctx context.Context, actor, id string, in Input) (Patient, error) {
	if err := in.normalize(s.now()); err != nil {
		return Patient{}, err
	}
	var out Patient
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := checkDocumentType(ctx, tx, in); err != nil {
			return err
		}
		prev, err := scan(tx.QueryRow(ctx, `SELECT `+cols+` FROM patients.patients WHERE id = $1 FOR UPDATE`, id))
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.Errf(http.StatusNotFound, "No encontrado", "")
		}
		if err != nil {
			return err
		}
		snapshot, err := json.Marshal(prev)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO patients.history (patient_id, previous, changed_by) VALUES ($1, $2, $3)`, id, snapshot, actor); err != nil {
			return err
		}
		out, err = scan(tx.QueryRow(ctx, `UPDATE patients.patients SET document_type = $2, document_number = $3, first_name = $4,
			middle_name = $5, first_surname = $6, second_surname = $7, birth_date = $8, sex = $9, country_code = $10,
			municipality_code = $11, address = $12, phone = $13, email = $14, updated_at = $15 WHERE id = $1 RETURNING `+cols,
			id, in.DocumentType, in.DocumentNumber, in.FirstName, in.MiddleName, in.FirstSurname, in.SecondSurname, in.BirthDate,
			in.Sex, in.CountryCode, in.MunicipalityCode, in.Address, in.Phone, in.Email, s.now()))
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return errDuplicate
		}
		if err != nil {
			return err
		}
		return record(ctx, tx, actor, "patients.update", id)
	})
	return out, err
}

// Summary es lo que devuelve una búsqueda: lo justo para elegir al paciente.
type Summary struct {
	ID             string `json:"id"`
	DocumentType   string `json:"document_type"`
	DocumentNumber string `json:"document_number"`
	FullName       string `json:"full_name"`
	BirthDate      string `json:"birth_date"`
	Sex            string `json:"sex"`
	HasPhoto       bool   `json:"has_photo"`
}

// Search busca por documento exacto o por nombre (sin tildes, desde el
// comienzo del nombre completo, mínimo 3 letras). Máximo 20 resultados.
// La búsqueda queda en la bitácora, sin el texto buscado.
func (s *Service) Search(ctx context.Context, actor, docType, docNumber, name string) ([]Summary, error) {
	docType, docNumber = strings.ToUpper(strings.TrimSpace(docType)), strings.ToUpper(strings.TrimSpace(docNumber))
	name = strings.TrimSpace(name)
	var where string
	var arg []any
	switch {
	case docType != "" && docNumber != "":
		where, arg = `document_type = $1 AND document_number = $2`, []any{docType, docNumber}
	case utf8.RuneCountInString(name) >= 3:
		where = `patients.search_name(first_name, middle_name, first_surname, second_surname)
			LIKE lower(public.unaccent('public.unaccent', $1)) || '%'`
		arg = []any{strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(name)}
	default:
		return nil, httpx.Errf(http.StatusBadRequest, "Búsqueda incompleta", "Envía tipo y número de documento, o al menos 3 letras del nombre")
	}
	var out []Summary
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, document_type, document_number,
			concat_ws(' ', first_name, middle_name, first_surname, second_surname), to_char(birth_date, 'YYYY-MM-DD'), sex,
			EXISTS (SELECT 1 FROM patients.photos ph WHERE ph.patient_id = patients.id)
			FROM patients.patients WHERE `+where+` ORDER BY first_surname, first_name LIMIT 20`, arg...)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Summary, error) {
			var p Summary
			err := r.Scan(&p.ID, &p.DocumentType, &p.DocumentNumber, &p.FullName, &p.BirthDate, &p.Sex, &p.HasPhoto)
			return p, err
		})
		if err != nil {
			return err
		}
		pr, _ := httpx.PrincipalFrom(ctx)
		return audit.Record(ctx, tx, audit.Event{ActorID: actor, Action: "patients.search", ResourceType: "patient",
			SiteID: pr.SiteID, RequestID: httpx.RequestID(ctx)})
	})
	return out, err
}

// Consent registra que el paciente autorizó o negó un uso de sus datos.
type Consent struct {
	ID         string    `json:"id"`
	Purpose    string    `json:"purpose"`
	Granted    bool      `json:"granted"`
	RecordedAt time.Time `json:"recorded_at"`
}

var purposes = map[string]bool{"care": true, "interoperability": true, "contact": true, "research": true, "photo": true}

func (s *Service) RecordConsent(ctx context.Context, actor, patientID, purpose string, granted bool) (Consent, error) {
	if !purposes[purpose] {
		return Consent{}, bad("finalidad", "care, interoperability, contact, research o photo")
	}
	out := Consent{Purpose: purpose, Granted: granted}
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `INSERT INTO patients.data_consents (patient_id, purpose, granted, recorded_by)
			SELECT id, $2, $3, $4 FROM patients.patients WHERE id = $1 RETURNING id, recorded_at`,
			patientID, purpose, granted, actor).Scan(&out.ID, &out.RecordedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.Errf(http.StatusNotFound, "No encontrado", "")
		}
		if err != nil {
			return err
		}
		if purpose == "photo" && !granted {
			// Sin autorización no se guarda la foto: revocarla la borra.
			tag, err := tx.Exec(ctx, `DELETE FROM patients.photos WHERE patient_id = $1`, patientID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() > 0 {
				if err := record(ctx, tx, actor, "patients.photo_delete", patientID); err != nil {
					return err
				}
			}
		}
		return record(ctx, tx, actor, "patients.consent", patientID)
	})
	return out, err
}

// Consents devuelve la decisión vigente (la más reciente) por finalidad.
func (s *Service) Consents(ctx context.Context, patientID string) ([]Consent, error) {
	rows, err := s.db.Query(ctx, `SELECT DISTINCT ON (purpose) id, purpose, granted, recorded_at
		FROM patients.data_consents WHERE patient_id = $1 ORDER BY purpose, recorded_at DESC, id`, patientID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Consent, error) {
		var c Consent
		err := r.Scan(&c.ID, &c.Purpose, &c.Granted, &c.RecordedAt)
		return c, err
	})
}

// ForExport devuelve los datos demográficos para un documento que sale del
// hospital (RDA, RIPS). No audita: lo hace quien arma y envía el documento.
func (s *Service) ForExport(ctx context.Context, id string) (Patient, error) {
	p, err := scan(s.db.QueryRow(ctx, `SELECT `+cols+` FROM patients.patients WHERE id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return p, httpx.Errf(http.StatusNotFound, "No encontrado", "")
	}
	return p, err
}

// Summaries devuelve el resumen de varios pacientes por id, para listas de
// trabajo (atenciones abiertas). Los ids que no existen no aparecen.
func (s *Service) Summaries(ctx context.Context, ids []string) (map[string]Summary, error) {
	out := map[string]Summary{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.db.Query(ctx, `SELECT id, document_type, document_number,
		concat_ws(' ', first_name, middle_name, first_surname, second_surname), to_char(birth_date, 'YYYY-MM-DD'), sex,
			EXISTS (SELECT 1 FROM patients.photos ph WHERE ph.patient_id = patients.id)
		FROM patients.patients WHERE id = ANY($1::uuid[])`, ids)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Summary, error) {
		var p Summary
		err := r.Scan(&p.ID, &p.DocumentType, &p.DocumentNumber, &p.FullName, &p.BirthDate, &p.Sex, &p.HasPhoto)
		return p, err
	})
	for _, p := range list {
		out[p.ID] = p
	}
	return out, err
}
