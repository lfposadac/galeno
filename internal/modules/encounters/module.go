package encounters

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

func (m *Module) Routes() []httpx.Route {
	g := m.guard.Require
	return []httpx.Route{
		{Method: "PUT", Path: "/v1/practitioners/{id}", Handler: g(access.StaffManage, m.savePractitioner)},
		{Method: "POST", Path: "/v1/encounters", Handler: g(access.AdmissionsManage, m.open)},
		{Method: "GET", Path: "/v1/encounters", Handler: g(access.AdmissionsManage, m.list(false))},
		{Method: "GET", Path: "/v1/encounters/mine", Handler: g(access.PatientsRead, m.list(true))},
		{Method: "GET", Path: "/v1/encounters/{id}", Handler: g(access.PatientsRead, m.view)},
		{Method: "GET", Path: "/v1/admissions/{number}", Handler: g(access.PatientsRead, m.byAdmission)},
		{Method: "POST", Path: "/v1/encounters/{id}/care-team", Handler: g(access.AdmissionsManage, m.addMember)},
		{Method: "DELETE", Path: "/v1/encounters/{id}/care-team/{user}", Handler: g(access.AdmissionsManage, m.removeMember)},
		{Method: "POST", Path: "/v1/encounters/{id}/close", Handler: g(access.ClinicalWrite, m.close)},
		{Method: "POST", Path: "/v1/patients/{id}/emergency-access", Handler: g(access.ClinicalRead, m.breakGlass)},
		{Method: "GET", Path: "/v1/emergency-access", Handler: g(access.AuditRead, m.pending)},
		{Method: "POST", Path: "/v1/emergency-access/{id}/review", Handler: g(access.AuditRead, m.review)},
	}
}

func (m *Module) fail(w http.ResponseWriter, r *http.Request, err error) {
	httpx.Fail(w, r, m.log, err)
}

func (m *Module) savePractitioner(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		m.fail(w, r, err)
		return
	}
	var in Practitioner
	if err := httpx.Decode(r, &in); err != nil {
		m.fail(w, r, err)
		return
	}
	in.UserID = id
	out, err := m.svc.SavePractitioner(r.Context(), in)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (m *Module) view(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		m.fail(w, r, err)
		return
	}
	out, err := m.svc.View(r.Context(), id)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (m *Module) byAdmission(w http.ResponseWriter, r *http.Request) {
	out, err := m.svc.ByAdmission(r.Context(), r.PathValue("number"))
	if err != nil {
		m.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (m *Module) open(w http.ResponseWriter, r *http.Request) {
	var in OpenInput
	if err := httpx.Decode(r, &in); err != nil {
		m.fail(w, r, err)
		return
	}
	out, err := m.svc.Open(r.Context(), in)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}

func (m *Module) list(mine bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		pr, _ := httpx.PrincipalFrom(r.Context())
		out, err := m.svc.List(r.Context(), pr.SiteID, pr.UserID, mine)
		if err != nil {
			m.fail(w, r, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, out)
	}
}

func (m *Module) addMember(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		m.fail(w, r, err)
		return
	}
	var in struct {
		UserID string `json:"user_id"`
		Role   string `json:"role"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		m.fail(w, r, err)
		return
	}
	if err := m.svc.AddMember(r.Context(), id, in.UserID, in.Role); err != nil {
		m.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (m *Module) removeMember(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		m.fail(w, r, err)
		return
	}
	user, err := httpx.PathID(r, "user")
	if err != nil {
		m.fail(w, r, err)
		return
	}
	if err := m.svc.RemoveMember(r.Context(), id, user); err != nil {
		m.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (m *Module) close(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		m.fail(w, r, err)
		return
	}
	out, err := m.svc.Close(r.Context(), id)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (m *Module) breakGlass(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		m.fail(w, r, err)
		return
	}
	var in struct {
		Reason string `json:"reason"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		m.fail(w, r, err)
		return
	}
	out, err := m.svc.BreakGlass(r.Context(), id, in.Reason)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}

func (m *Module) pending(w http.ResponseWriter, r *http.Request) {
	out, err := m.svc.Pending(r.Context())
	if err != nil {
		m.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (m *Module) review(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		m.fail(w, r, err)
		return
	}
	var in struct {
		Justified *bool  `json:"justified"`
		Note      string `json:"note"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		m.fail(w, r, err)
		return
	}
	if in.Justified == nil {
		m.fail(w, r, bad("Falta la conclusión", "justified: true o false"))
		return
	}
	if err := m.svc.Review(r.Context(), id, *in.Justified, in.Note); err != nil {
		m.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
