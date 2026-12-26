package coverage

import (
	"log/slog"
	"net/http"

	"github.com/lfposadac/galeno/internal/modules/access"
	"github.com/lfposadac/galeno/internal/platform/httpx"
)

// Guard pide permisos (lo implementa el módulo de acceso).
type Guard interface {
	Require(p access.Permission, next http.HandlerFunc) http.HandlerFunc
}

type Module struct {
	svc   *Service
	guard Guard
	log   *slog.Logger
}

func New(svc *Service, guard Guard, log *slog.Logger) *Module {
	return &Module{svc: svc, guard: guard, log: log}
}

// Routes: admisiones registra la afiliación; facturación, los pagadores.
func (m *Module) Routes() []httpx.Route {
	return []httpx.Route{
		{Method: "GET", Path: "/v1/reference/user-types", Handler: m.guard.Require(access.PatientsRead, m.userTypes)},
		{Method: "GET", Path: "/v1/payers", Handler: m.guard.Require(access.PatientsRead, m.payers)},
		{Method: "POST", Path: "/v1/payers", Handler: m.guard.Require(access.BillingManage, m.createPayer)},
		{Method: "PUT", Path: "/v1/payers/{id}", Handler: m.guard.Require(access.BillingManage, m.updatePayer)},
		{Method: "GET", Path: "/v1/patients/{id}/affiliations", Handler: m.guard.Require(access.PatientsRead, m.affiliations)},
		{Method: "POST", Path: "/v1/patients/{id}/affiliations", Handler: m.guard.Require(access.PatientsRegister, m.recordAffiliation)},
	}
}

func actor(r *http.Request) string {
	p, _ := httpx.PrincipalFrom(r.Context())
	return p.UserID
}

func (m *Module) userTypes(w http.ResponseWriter, r *http.Request) {
	out, err := m.svc.UserTypes(r.Context())
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (m *Module) payers(w http.ResponseWriter, r *http.Request) {
	out, err := m.svc.Payers(r.Context())
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	if out == nil {
		out = []Payer{}
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (m *Module) createPayer(w http.ResponseWriter, r *http.Request) {
	var in PayerInput
	if err := httpx.Decode(r, &in); err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	out, err := m.svc.CreatePayer(r.Context(), actor(r), in)
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}

func (m *Module) updatePayer(w http.ResponseWriter, r *http.Request) {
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
		httpx.Fail(w, r, m.log, bad("active", "true para activarlo, false para desactivarlo"))
		return
	}
	out, err := m.svc.SetPayerActive(r.Context(), actor(r), id, *in.Active)
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (m *Module) affiliations(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	if err == nil {
		var out []Affiliation
		if out, err = m.svc.Affiliations(r.Context(), actor(r), id); err == nil {
			if out == nil {
				out = []Affiliation{}
			}
			httpx.WriteJSON(w, http.StatusOK, out)
			return
		}
	}
	httpx.Fail(w, r, m.log, err)
}

func (m *Module) recordAffiliation(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	var in AffiliationInput
	if err := httpx.Decode(r, &in); err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	out, err := m.svc.RecordAffiliation(r.Context(), actor(r), id, in)
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}
