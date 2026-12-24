package access

import (
	"log/slog"
	"net/http"
	"strconv"

	"github.com/lfposadac/galeno/internal/modules/identity"
	"github.com/lfposadac/galeno/internal/platform/audit"
	"github.com/lfposadac/galeno/internal/platform/httpx"
)

// Authenticator exige sesión (lo implementa el módulo de identidad).
type Authenticator interface {
	Authed(next http.HandlerFunc) http.HandlerFunc
}

// Module expone roles, sedes, usuarios y auditoría por HTTP, y el middleware
// Require que usan los demás módulos para pedir permisos.
type Module struct {
	svc  *Service
	auth Authenticator
	log  *slog.Logger
}

func New(svc *Service, auth Authenticator, log *slog.Logger) *Module {
	return &Module{svc: svc, auth: auth, log: log}
}

func (m *Module) Routes() []httpx.Route {
	return []httpx.Route{
		{Method: "GET", Path: "/v1/roles", Handler: m.auth.Authed(m.roles)},
		{Method: "GET", Path: "/v1/me/roles", Handler: m.auth.Authed(m.myRoles)},
		{Method: "GET", Path: "/v1/sites", Handler: m.auth.Authed(m.sites)},
		{Method: "POST", Path: "/v1/sites", Handler: m.Require(SitesManage, m.createSite)},
		{Method: "GET", Path: "/v1/users", Handler: m.Require(UsersManage, m.listUsers)},
		{Method: "POST", Path: "/v1/users", Handler: m.Require(UsersManage, m.createUser)},
		{Method: "GET", Path: "/v1/users/{id}", Handler: m.Require(UsersManage, m.getUser)},
		{Method: "PATCH", Path: "/v1/users/{id}", Handler: m.Require(UsersManage, m.updateUser)},
		{Method: "GET", Path: "/v1/users/{id}/roles", Handler: m.Require(UsersManage, m.userRoles)},
		{Method: "POST", Path: "/v1/users/{id}/roles", Handler: m.Require(UsersManage, m.grant)},
		{Method: "DELETE", Path: "/v1/users/{id}/roles/{assignment}", Handler: m.Require(UsersManage, m.revoke)},
		{Method: "GET", Path: "/v1/clinicians", Handler: m.Require(AdmissionsManage, m.clinicians)},
		{Method: "GET", Path: "/v1/audit/events", Handler: m.Require(AuditRead, m.auditEvents)},
		{Method: "GET", Path: "/v1/audit/verify", Handler: m.Require(AuditRead, m.auditVerify)},
	}
}

// Require exige sesión y el permiso. Los permisos por sede leen la sede de la
// cabecera X-Site-ID; el servidor verifica que el usuario tenga ese rol allí.
func (m *Module) Require(p Permission, next http.HandlerFunc) http.HandlerFunc {
	return m.auth.Authed(func(w http.ResponseWriter, r *http.Request) {
		pr, _ := httpx.PrincipalFrom(r.Context())
		site := ""
		if p.Scope == AtSite {
			site = r.Header.Get("X-Site-ID")
			if !httpx.ValidUUID(site) {
				httpx.WriteProblem(w, r, http.StatusBadRequest, "Falta la sede", "Envía la sede en la cabecera X-Site-ID")
				return
			}
		}
		ok, err := m.svc.Can(r.Context(), pr.UserID, site, p)
		if err != nil {
			httpx.Fail(w, r, m.log, err)
			return
		}
		if !ok {
			if err := m.svc.Denied(r.Context(), pr.UserID, site, p); err != nil {
				m.log.ErrorContext(r.Context(), "no se pudo registrar el acceso denegado", "err", err)
			}
			httpx.Fail(w, r, m.log, ErrForbidden)
			return
		}
		pr.SiteID = site
		next(w, r.WithContext(httpx.WithPrincipal(r.Context(), pr)))
	})
}

type roleInfo struct {
	Role        Role     `json:"role"`
	Permissions []string `json:"permissions"`
}

func (m *Module) roles(w http.ResponseWriter, _ *http.Request) {
	out := make([]roleInfo, 0, len(Roles()))
	for _, r := range Roles() {
		info := roleInfo{Role: r, Permissions: []string{}}
		for _, p := range Grants(r) {
			info.Permissions = append(info.Permissions, p.Name)
		}
		out = append(out, info)
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (m *Module) myRoles(w http.ResponseWriter, r *http.Request) {
	pr, _ := httpx.PrincipalFrom(r.Context())
	out, err := m.svc.Assignments(r.Context(), pr.UserID)
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (m *Module) sites(w http.ResponseWriter, r *http.Request) {
	out, err := m.svc.Sites(r.Context())
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (m *Module) createSite(w http.ResponseWriter, r *http.Request) {
	var in NewSite
	if err := httpx.Decode(r, &in); err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	pr, _ := httpx.PrincipalFrom(r.Context())
	out, err := m.svc.CreateSite(r.Context(), pr.UserID, in)
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}

// page lee limit y offset con límites razonables.
func page(r *http.Request) (int, int) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}

// clinicians lista a quienes pueden atender en la sede de la petición.
func (m *Module) clinicians(w http.ResponseWriter, r *http.Request) {
	pr, _ := httpx.PrincipalFrom(r.Context())
	out, err := m.svc.Clinicians(r.Context(), pr.SiteID)
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	if out == nil {
		out = []Clinician{}
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (m *Module) listUsers(w http.ResponseWriter, r *http.Request) {
	limit, offset := page(r)
	items, total, err := m.svc.users.ListUsers(r.Context(), limit, offset)
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items, "total": total, "limit": limit, "offset": offset})
}

func (m *Module) createUser(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email    string `json:"email"`
		FullName string `json:"full_name"`
		Password string `json:"password"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	pr, _ := httpx.PrincipalFrom(r.Context())
	id, err := m.svc.users.CreateUser(r.Context(), identity.NewUser{Email: in.Email, FullName: in.FullName, Password: in.Password}, pr.UserID)
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]string{"id": id})
}

func (m *Module) getUser(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	u, err := m.svc.users.UserByID(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, u)
}

func (m *Module) updateUser(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	var in struct {
		Active *bool `json:"active"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	if in.Active == nil {
		httpx.Fail(w, r, m.log, httpx.Errf(http.StatusBadRequest, "Nada que cambiar", "Envía active"))
		return
	}
	pr, _ := httpx.PrincipalFrom(r.Context())
	if err := m.svc.SetActive(r.Context(), pr.UserID, id, *in.Active); err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (m *Module) userRoles(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	out, err := m.svc.Assignments(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (m *Module) grant(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	var in GrantInput
	if err := httpx.Decode(r, &in); err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	pr, _ := httpx.PrincipalFrom(r.Context())
	out, err := m.svc.Grant(r.Context(), pr.UserID, id, in)
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}

func (m *Module) revoke(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	assignment, err := httpx.PathID(r, "assignment")
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	pr, _ := httpx.PrincipalFrom(r.Context())
	if err := m.svc.Revoke(r.Context(), pr.UserID, id, assignment); err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// auditEvents lista la bitácora. Leer la bitácora también queda en la bitácora.
func (m *Module) auditEvents(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := audit.Filter{ActorID: q.Get("actor_id"), PatientID: q.Get("patient_id"), Action: q.Get("action")}
	for _, v := range []string{f.ActorID, f.PatientID} {
		if v != "" && !httpx.ValidUUID(v) {
			httpx.Fail(w, r, m.log, httpx.Errf(http.StatusBadRequest, "Filtro inválido", "actor_id y patient_id son UUID"))
			return
		}
	}
	f.BeforeSeq, _ = strconv.ParseInt(q.Get("before_seq"), 10, 64)
	f.Limit, _ = strconv.Atoi(q.Get("limit"))
	pr, _ := httpx.PrincipalFrom(r.Context())
	out, err := m.svc.AuditEvents(r.Context(), pr.UserID, f)
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (m *Module) auditVerify(w http.ResponseWriter, r *http.Request) {
	broken, err := audit.Verify(r.Context(), m.svc.db)
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	out := map[string]any{"intact": broken == 0, "broken_seq": nil}
	if broken != 0 {
		out["broken_seq"] = broken
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}
