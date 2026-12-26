// Package coverage guarda el aseguramiento del paciente: las entidades
// responsables de pago y las afiliaciones con su vigencia y su tipo de usuario
// del RIPS. La facturación pregunta aquí quién paga una atención en su fecha.
package coverage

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

	"github.com/lfposadac/galeno/internal/modules/patients"
	"github.com/lfposadac/galeno/internal/platform/audit"
	"github.com/lfposadac/galeno/internal/platform/httpx"
)

// Patients es lo que el aseguramiento necesita del índice de pacientes.
type Patients interface {
	ForExport(ctx context.Context, id string) (patients.Patient, error)
}

type Service struct {
	db       *pgxpool.Pool
	patients Patients
	now      func() time.Time
}

func NewService(db *pgxpool.Pool, p Patients, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{db: db, patients: p, now: now}
}

// UserType es una fila de la tabla RIPSTipoUsuarioVersion2.
type UserType struct {
	Code       string `json:"code"`
	Name       string `json:"name"`
	NeedsPayer bool   `json:"needs_payer"`
	Version    string `json:"version"`
	Source     string `json:"source"`
}

// Payer es una entidad responsable de pago.
type Payer struct {
	ID     string `json:"id"`
	Code   string `json:"code"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Active bool   `json:"active"`
}

// PayerInput es lo que se registra de un pagador.
type PayerInput struct {
	Code string `json:"code"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

// PayerRef es el pagador dentro de una afiliación.
type PayerRef struct {
	ID   string `json:"id"`
	Code string `json:"code"`
	Name string `json:"name"`
}

// Affiliation es la afiliación del paciente en un periodo.
type Affiliation struct {
	ID           string    `json:"id"`
	PatientID    string    `json:"patient_id"`
	Payer        *PayerRef `json:"payer"`
	UserType     string    `json:"user_type"`
	UserTypeName string    `json:"user_type_name"`
	ValidFrom    string    `json:"valid_from"`
	ValidTo      *string   `json:"valid_to"`
}

// AffiliationInput registra una afiliación nueva (un ingreso o un traslado).
type AffiliationInput struct {
	PayerID   *string `json:"payer_id"`
	UserType  string  `json:"user_type"`
	ValidFrom string  `json:"valid_from"`
}

var (
	payerCodeRe = regexp.MustCompile(`^[A-Z0-9-]{3,12}$`)
	userTypeRe  = regexp.MustCompile(`^[0-9]{2}$`)
	kinds       = map[string]bool{"eps": true, "adapted": true, "arl": true, "soat": true, "voluntary": true, "territorial": true, "other": true}
)

func bad(field, detail string) error {
	return httpx.Errf(http.StatusBadRequest, "Dato inválido: "+field, detail)
}

var errNotFound = httpx.Errf(http.StatusNotFound, "No encontrado", "")

func record(ctx context.Context, tx pgx.Tx, actor, action, resourceType, resourceID, patientID string) error {
	pr, _ := httpx.PrincipalFrom(ctx)
	return audit.Record(ctx, tx, audit.Event{ActorID: actor, Action: action, ResourceType: resourceType,
		ResourceID: resourceID, PatientID: patientID, SiteID: pr.SiteID, RequestID: httpx.RequestID(ctx)})
}

// UserTypes devuelve la tabla de tipos de usuario.
func (s *Service) UserTypes(ctx context.Context) ([]UserType, error) {
	rows, err := s.db.Query(ctx, `SELECT code, name, needs_payer, version, source FROM reference.user_types ORDER BY code`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[UserType])
}

// Payers lista los pagadores, primero los activos.
func (s *Service) Payers(ctx context.Context) ([]Payer, error) {
	rows, err := s.db.Query(ctx, `SELECT id, code, name, kind, active FROM coverage.payers ORDER BY active DESC, name`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Payer])
}

func (in *PayerInput) normalize() error {
	in.Code = strings.ToUpper(strings.TrimSpace(in.Code))
	in.Name = strings.TrimSpace(in.Name)
	in.Kind = strings.TrimSpace(in.Kind)
	if !payerCodeRe.MatchString(in.Code) {
		return bad("código", "El código de la entidad ante la Superintendencia de Salud: 3 a 12 letras, números o guiones")
	}
	if n := utf8.RuneCountInString(in.Name); n < 3 || n > 120 {
		return bad("nombre", "Entre 3 y 120 caracteres")
	}
	if !kinds[in.Kind] {
		return bad("tipo", "eps, adapted, arl, soat, voluntary, territorial u other")
	}
	return nil
}

// CreatePayer registra una entidad responsable de pago.
func (s *Service) CreatePayer(ctx context.Context, actor string, in PayerInput) (Payer, error) {
	if err := in.normalize(); err != nil {
		return Payer{}, err
	}
	var out Payer
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `INSERT INTO coverage.payers (code, name, kind, created_by) VALUES ($1, $2, $3, $4)
			RETURNING id, code, name, kind, active`, in.Code, in.Name, in.Kind, actor).
			Scan(&out.ID, &out.Code, &out.Name, &out.Kind, &out.Active)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return httpx.Errf(http.StatusConflict, "Ya existe un pagador con ese código", "")
		}
		if err != nil {
			return err
		}
		return record(ctx, tx, actor, "coverage.payer_create", "payer", out.ID, "")
	})
	return out, err
}

// SetPayerActive activa o desactiva un pagador. Uno inactivo sigue en las
// afiliaciones que ya tenía, pero no recibe afiliaciones nuevas.
func (s *Service) SetPayerActive(ctx context.Context, actor, id string, active bool) (Payer, error) {
	var out Payer
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `UPDATE coverage.payers SET active = $2 WHERE id = $1 RETURNING id, code, name, kind, active`, id, active).
			Scan(&out.ID, &out.Code, &out.Name, &out.Kind, &out.Active)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		return record(ctx, tx, actor, "coverage.payer_update", "payer", id, "")
	})
	return out, err
}

const affCols = `a.id, a.patient_id, p.id, p.code, p.name, a.user_type, t.name,
	to_char(a.valid_from, 'YYYY-MM-DD'), to_char(a.valid_to, 'YYYY-MM-DD')`

const affFrom = ` FROM coverage.affiliations a
	JOIN reference.user_types t ON t.code = a.user_type
	LEFT JOIN coverage.payers p ON p.id = a.payer_id`

func scanAffiliation(r pgx.Row) (Affiliation, error) {
	var a Affiliation
	var payerID, payerCode, payerName *string
	err := r.Scan(&a.ID, &a.PatientID, &payerID, &payerCode, &payerName, &a.UserType, &a.UserTypeName, &a.ValidFrom, &a.ValidTo)
	if payerID != nil {
		a.Payer = &PayerRef{ID: *payerID, Code: *payerCode, Name: *payerName}
	}
	return a, err
}

// Affiliations devuelve la historia de afiliación del paciente, la más
// reciente primero. La lectura queda en la bitácora.
func (s *Service) Affiliations(ctx context.Context, actor, patientID string) ([]Affiliation, error) {
	if _, err := s.patients.ForExport(ctx, patientID); err != nil {
		return nil, err
	}
	var out []Affiliation
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+affCols+affFrom+` WHERE a.patient_id = $1 ORDER BY a.valid_from DESC`, patientID)
		if err != nil {
			return err
		}
		if out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Affiliation, error) { return scanAffiliation(r) }); err != nil {
			return err
		}
		return record(ctx, tx, actor, "coverage.read", "patient", patientID, patientID)
	})
	return out, err
}

// RecordAffiliation registra la afiliación que empieza en valid_from. Si había
// una abierta o que llegaba más allá de esa fecha, la cierra el día anterior:
// así un traslado de EPS es un solo paso y nunca quedan dos vigentes.
func (s *Service) RecordAffiliation(ctx context.Context, actor, patientID string, in AffiliationInput) (Affiliation, error) {
	in.UserType = strings.TrimSpace(in.UserType)
	if !userTypeRe.MatchString(in.UserType) {
		return Affiliation{}, bad("tipo de usuario", "Código de dos dígitos de la tabla RIPSTipoUsuarioVersion2")
	}
	from, err := time.Parse(time.DateOnly, in.ValidFrom)
	if err != nil {
		return Affiliation{}, bad("vigente desde", "Formato AAAA-MM-DD")
	}
	if in.PayerID != nil && !httpx.ValidUUID(*in.PayerID) {
		return Affiliation{}, bad("pagador", "No existe")
	}
	p, err := s.patients.ForExport(ctx, patientID)
	if err != nil {
		return Affiliation{}, err
	}
	if birth, err := time.Parse(time.DateOnly, p.BirthDate); err == nil && from.Before(birth) {
		return Affiliation{}, bad("vigente desde", "No puede ser anterior al nacimiento")
	}
	if from.After(s.now().AddDate(1, 0, 0)) {
		return Affiliation{}, bad("vigente desde", "Hasta un año hacia adelante")
	}

	var out Affiliation
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		// Una afiliación a la vez por paciente, aunque todavía no tenga ninguna.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('coverage:' || $1, 0))`, patientID); err != nil {
			return err
		}
		var needsPayer bool
		err := tx.QueryRow(ctx, `SELECT needs_payer FROM reference.user_types WHERE code = $1`, in.UserType).Scan(&needsPayer)
		if errors.Is(err, pgx.ErrNoRows) {
			return bad("tipo de usuario", "No está en la tabla RIPSTipoUsuarioVersion2")
		}
		if err != nil {
			return err
		}
		switch {
		case needsPayer && in.PayerID == nil:
			return bad("pagador", "Este tipo de usuario lo paga una entidad: elige cuál")
		case !needsPayer && in.PayerID != nil:
			return bad("pagador", "Un paciente particular o no afiliado no tiene pagador")
		case in.PayerID != nil:
			var active bool
			err := tx.QueryRow(ctx, `SELECT active FROM coverage.payers WHERE id = $1`, *in.PayerID).Scan(&active)
			if errors.Is(err, pgx.ErrNoRows) {
				return bad("pagador", "No existe")
			}
			if err != nil {
				return err
			}
			if !active {
				return bad("pagador", "Está inactivo")
			}
		}

		var lastID string
		var lastFrom time.Time
		var lastTo *time.Time
		err = tx.QueryRow(ctx, `SELECT id, valid_from, valid_to FROM coverage.affiliations
			WHERE patient_id = $1 ORDER BY valid_from DESC LIMIT 1`, patientID).Scan(&lastID, &lastFrom, &lastTo)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
		case err != nil:
			return err
		case !from.After(lastFrom):
			return httpx.Errf(http.StatusConflict, "Ya hay una afiliación desde esa fecha o una posterior",
				"Una afiliación nueva empieza después de la última registrada")
		case lastTo == nil || !lastTo.Before(from):
			if _, err := tx.Exec(ctx, `UPDATE coverage.affiliations SET valid_to = $2::date - 1 WHERE id = $1`, lastID, in.ValidFrom); err != nil {
				return err
			}
		}

		var id string
		if err := tx.QueryRow(ctx, `INSERT INTO coverage.affiliations (patient_id, payer_id, user_type, valid_from, recorded_by)
			VALUES ($1, $2, $3, $4, $5) RETURNING id`, patientID, in.PayerID, in.UserType, in.ValidFrom, actor).Scan(&id); err != nil {
			return err
		}
		if out, err = scanAffiliation(tx.QueryRow(ctx, `SELECT `+affCols+affFrom+` WHERE a.id = $1`, id)); err != nil {
			return err
		}
		return record(ctx, tx, actor, "coverage.record", "affiliation", id, patientID)
	})
	return out, err
}

// On devuelve la afiliación vigente del paciente en una fecha, para la
// facturación y el RIPS. No audita: lo hace quien arma el documento.
func (s *Service) On(ctx context.Context, patientID string, day time.Time) (Affiliation, bool, error) {
	a, err := scanAffiliation(s.db.QueryRow(ctx, `SELECT `+affCols+affFrom+`
		WHERE a.patient_id = $1 AND a.valid_from <= $2 AND (a.valid_to IS NULL OR a.valid_to >= $2)`,
		patientID, day.Format(time.DateOnly)))
	if errors.Is(err, pgx.ErrNoRows) {
		return a, false, nil
	}
	return a, err == nil, err
}
