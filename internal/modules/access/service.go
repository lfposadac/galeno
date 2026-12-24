// Package access decide quién puede hacer qué y dónde: roles por sede con
// vigencia, permisos por rol, administración de usuarios y sedes, y consulta
// de la bitácora para auditoría interna. Ver docs/roles.md.
package access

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

	"github.com/lfposadac/galeno/internal/modules/identity"
	"github.com/lfposadac/galeno/internal/platform/audit"
	"github.com/lfposadac/galeno/internal/platform/httpx"
)

type Service struct {
	db    *pgxpool.Pool
	users *identity.Service
	now   func() time.Time
}

func NewService(db *pgxpool.Pool, users *identity.Service, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{db: db, users: users, now: now}
}

var (
	ErrSelf      = httpx.Errf(http.StatusForbidden, "No puedes cambiar tus propios roles ni tu propia cuenta", "Pídeselo a otra persona con permiso de administración")
	ErrForbidden = httpx.Errf(http.StatusForbidden, "Sin permiso", "Tu rol no permite esta acción en esta sede")
)

// Assignment es un rol de una persona en una sede.
type Assignment struct {
	ID       string     `json:"id"`
	UserID   string     `json:"user_id"`
	SiteID   string     `json:"site_id"`
	SiteName string     `json:"site_name"`
	Role     Role       `json:"role"`
	StartsAt time.Time  `json:"starts_at"`
	EndsAt   *time.Time `json:"ends_at"`
	Active   bool       `json:"active"`
}

// Can dice si el usuario tiene el permiso ahora. siteID vacío solo vale para
// permisos de alcance Anywhere.
func (s *Service) Can(ctx context.Context, userID, siteID string, p Permission) (bool, error) {
	if p.Scope == AtSite && siteID == "" {
		return false, nil
	}
	var site any
	if p.Scope == AtSite {
		site = siteID
	}
	rows, err := s.db.Query(ctx, `SELECT a.role FROM access.role_assignments a JOIN platform.sites st ON st.id = a.site_id
		WHERE a.user_id = $1 AND ($2::uuid IS NULL OR a.site_id = $2) AND st.active
		  AND a.revoked_at IS NULL AND a.starts_at <= $3 AND (a.ends_at IS NULL OR a.ends_at > $3)`, userID, site, s.now())
	if err != nil {
		return false, err
	}
	roles, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return false, err
	}
	for _, r := range roles {
		if Role(r).has(p) {
			return true, nil
		}
	}
	return false, nil
}

// Denied deja constancia de un intento sin permiso (útil para detectar abuso).
func (s *Service) Denied(ctx context.Context, userID, siteID string, p Permission) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		return audit.Record(ctx, tx, audit.Event{ActorID: userID, Action: "access.denied", ResourceType: "permission",
			ResourceID: p.Name, SiteID: siteID, RequestID: httpx.RequestID(ctx)})
	})
}

const assignmentCols = `a.id, a.user_id, a.site_id, st.name, a.role, a.starts_at, a.ends_at,
	(a.revoked_at IS NULL AND a.starts_at <= $2 AND (a.ends_at IS NULL OR a.ends_at > $2) AND st.active)`

func scanAssignments(rows pgx.Rows) ([]Assignment, error) {
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Assignment, error) {
		var a Assignment
		err := r.Scan(&a.ID, &a.UserID, &a.SiteID, &a.SiteName, &a.Role, &a.StartsAt, &a.EndsAt, &a.Active)
		return a, err
	})
}

// Assignments lista los roles no revocados de un usuario (vigentes y futuros).
func (s *Service) Assignments(ctx context.Context, userID string) ([]Assignment, error) {
	rows, err := s.db.Query(ctx, `SELECT `+assignmentCols+` FROM access.role_assignments a
		JOIN platform.sites st ON st.id = a.site_id
		WHERE a.user_id = $1 AND a.revoked_at IS NULL ORDER BY st.name, a.role`, userID, s.now())
	if err != nil {
		return nil, err
	}
	return scanAssignments(rows)
}

// GrantInput es una asignación nueva. Sin StartsAt empieza ahora.
type GrantInput struct {
	Role     Role       `json:"role"`
	SiteID   string     `json:"site_id"`
	StartsAt *time.Time `json:"starts_at"`
	EndsAt   *time.Time `json:"ends_at"`
}

func (s *Service) Grant(ctx context.Context, actorID, userID string, in GrantInput) (Assignment, error) {
	if actorID == userID {
		return Assignment{}, ErrSelf
	}
	if !in.Role.valid() {
		return Assignment{}, httpx.Errf(http.StatusBadRequest, "Rol inválido", "Consulta GET /v1/roles")
	}
	if !httpx.ValidUUID(in.SiteID) {
		return Assignment{}, httpx.Errf(http.StatusBadRequest, "Sede inválida", "")
	}
	starts := s.now()
	if in.StartsAt != nil {
		starts = *in.StartsAt
	}
	if in.EndsAt != nil && !in.EndsAt.After(starts) {
		return Assignment{}, httpx.Errf(http.StatusBadRequest, "Vigencia inválida", "El fin debe ser posterior al inicio")
	}
	var out Assignment
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM identity.users WHERE id = $1)
			AND EXISTS(SELECT 1 FROM platform.sites WHERE id = $2 AND active)`, userID, in.SiteID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return httpx.Errf(http.StatusNotFound, "Usuario o sede no encontrados", "")
		}
		var id string
		err := tx.QueryRow(ctx, `INSERT INTO access.role_assignments (user_id, site_id, role, starts_at, ends_at, granted_by)
			VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`, userID, in.SiteID, in.Role, starts, in.EndsAt, nullable(actorID)).Scan(&id)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return httpx.Errf(http.StatusConflict, "Ese rol ya está asignado en esa sede", "")
		}
		if err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, audit.Event{ActorID: actorID, Action: "access.role_granted", ResourceType: "role_assignment",
			ResourceID: id, SiteID: in.SiteID, RequestID: httpx.RequestID(ctx)}); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+assignmentCols+` FROM access.role_assignments a
			JOIN platform.sites st ON st.id = a.site_id WHERE a.id = $1`, id, s.now())
		if err != nil {
			return err
		}
		list, err := scanAssignments(rows)
		if err == nil && len(list) == 1 {
			out = list[0]
		}
		return err
	})
	return out, err
}

// Revoke retira un rol. La fila queda, con quién y cuándo lo retiró.
func (s *Service) Revoke(ctx context.Context, actorID, userID, assignmentID string) error {
	if actorID == userID {
		return ErrSelf
	}
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var site string
		err := tx.QueryRow(ctx, `UPDATE access.role_assignments SET revoked_at = $3, revoked_by = $4
			WHERE id = $1 AND user_id = $2 AND revoked_at IS NULL RETURNING site_id`, assignmentID, userID, s.now(), nullable(actorID)).Scan(&site)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.Errf(http.StatusNotFound, "No encontrado", "")
		}
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{ActorID: actorID, Action: "access.role_revoked", ResourceType: "role_assignment",
			ResourceID: assignmentID, SiteID: site, RequestID: httpx.RequestID(ctx)})
	})
}

// SetActive activa o desactiva la cuenta de otra persona.
func (s *Service) SetActive(ctx context.Context, actorID, userID string, active bool) error {
	if actorID == userID {
		return ErrSelf
	}
	return s.users.SetActive(ctx, actorID, userID, active)
}

// Site es una sede de la institución.
type Site struct {
	ID               string `json:"id"`
	Code             string `json:"code"`
	Name             string `json:"name"`
	MunicipalityCode string `json:"municipality_code"`
	Active           bool   `json:"active"`
}

func (s *Service) Sites(ctx context.Context) ([]Site, error) {
	rows, err := s.db.Query(ctx, `SELECT id, code, name, municipality_code, active FROM platform.sites ORDER BY name`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Site, error) {
		var st Site
		err := r.Scan(&st.ID, &st.Code, &st.Name, &st.MunicipalityCode, &st.Active)
		return st, err
	})
}

var (
	siteCodeRe = regexp.MustCompile(`^[A-Z0-9-]{1,20}$`)
	divipolaRe = regexp.MustCompile(`^[0-9]{5}$`)
)

// NewSite son los datos de una sede nueva.
type NewSite struct {
	Code             string `json:"code"`
	Name             string `json:"name"`
	MunicipalityCode string `json:"municipality_code"`
}

func (n NewSite) validate() error {
	switch {
	case !siteCodeRe.MatchString(n.Code):
		return httpx.Errf(http.StatusBadRequest, "Código de sede inválido", "Mayúsculas, números y guiones, hasta 20 caracteres")
	case utf8.RuneCountInString(strings.TrimSpace(n.Name)) < 2 || utf8.RuneCountInString(n.Name) > 200:
		return httpx.Errf(http.StatusBadRequest, "Nombre de sede inválido", "Entre 2 y 200 caracteres")
	case !divipolaRe.MatchString(n.MunicipalityCode):
		return httpx.Errf(http.StatusBadRequest, "Municipio inválido", "Código DIVIPOLA de 5 dígitos")
	}
	return nil
}

func (s *Service) createSite(ctx context.Context, tx pgx.Tx, actorID string, n NewSite) (Site, error) {
	if err := n.validate(); err != nil {
		return Site{}, err
	}
	st := Site{Code: n.Code, Name: strings.TrimSpace(n.Name), MunicipalityCode: n.MunicipalityCode, Active: true}
	err := tx.QueryRow(ctx, `INSERT INTO platform.sites (code, name, municipality_code) VALUES ($1, $2, $3)
		ON CONFLICT (code) DO NOTHING RETURNING id`, st.Code, st.Name, st.MunicipalityCode).Scan(&st.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Site{}, httpx.Errf(http.StatusConflict, "Ya existe una sede con ese código", "")
	}
	if err != nil {
		return Site{}, err
	}
	return st, audit.Record(ctx, tx, audit.Event{ActorID: actorID, Action: "platform.site_created", ResourceType: "site",
		ResourceID: st.ID, SiteID: st.ID, RequestID: httpx.RequestID(ctx)})
}

func (s *Service) CreateSite(ctx context.Context, actorID string, n NewSite) (Site, error) {
	var out Site
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var err error
		out, err = s.createSite(ctx, tx, actorID, n)
		return err
	})
	return out, err
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// AuditEvents consulta la bitácora y deja constancia de la consulta.
func (s *Service) AuditEvents(ctx context.Context, actorID string, f audit.Filter) ([]audit.Entry, error) {
	var out []audit.Entry
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var err error
		if out, err = audit.List(ctx, tx, f); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{ActorID: actorID, Action: "audit.events_read", ResourceType: "audit_log",
			PatientID: f.PatientID, RequestID: httpx.RequestID(ctx)})
	})
	return out, err
}

// Organization identifica a la institución en una sede, para los documentos
// que salen del hospital.
type Organization struct {
	Name     string
	NIT      string
	NITDV    int
	SiteCode string
	SiteName string
}

func (s *Service) Organization(ctx context.Context, siteID string) (Organization, error) {
	var o Organization
	err := s.db.QueryRow(ctx, `SELECT i.name, i.nit, i.nit_dv, s.code, s.name FROM platform.institution i, platform.sites s WHERE s.id = $1`, siteID).
		Scan(&o.Name, &o.NIT, &o.NITDV, &o.SiteCode, &o.SiteName)
	return o, err
}

// Clinician es alguien que puede escribir en la historia clínica de una sede.
type Clinician struct {
	UserID   string `json:"user_id"`
	FullName string `json:"full_name"`
	Roles    []Role `json:"roles"`
}

// Clinicians lista a quienes tienen hoy en la sede un rol que escribe notas
// médicas o de enfermería: los candidatos a tratante o al equipo.
func (s *Service) Clinicians(ctx context.Context, siteID string) ([]Clinician, error) {
	var writers []string
	for _, r := range Roles() {
		if r.has(ClinicalWrite) || r.has(NursingWrite) {
			writers = append(writers, string(r))
		}
	}
	rows, err := s.db.Query(ctx, `SELECT u.id, u.full_name, array_agg(DISTINCT a.role ORDER BY a.role)
		FROM access.role_assignments a JOIN identity.users u ON u.id = a.user_id
		WHERE a.site_id = $1 AND a.role = ANY($2) AND u.active
		  AND a.revoked_at IS NULL AND a.starts_at <= $3 AND (a.ends_at IS NULL OR a.ends_at > $3)
		GROUP BY u.id, u.full_name ORDER BY u.full_name LIMIT 500`, siteID, writers, s.now())
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Clinician, error) {
		var c Clinician
		var roles []string
		err := r.Scan(&c.UserID, &c.FullName, &roles)
		for _, x := range roles {
			c.Roles = append(c.Roles, Role(x))
		}
		return c, err
	})
}
