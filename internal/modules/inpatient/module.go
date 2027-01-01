package inpatient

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

// Routes: admisiones configura unidades y camas, asigna, traslada y cambia
// estados; quien lee pacientes en la sede ve el mapa de camas para ubicarlos.
func (m *Module) Routes() []httpx.Route {
	g := m.guard.Require
	read, admit := access.PatientsRead, access.AdmissionsManage
	return []httpx.Route{
		{Method: "GET", Path: "/v1/wards", Handler: g(read, m.wards)},
		{Method: "POST", Path: "/v1/wards", Handler: g(admit, m.createWard)},
		{Method: "GET", Path: "/v1/beds", Handler: g(read, m.beds)},
		{Method: "POST", Path: "/v1/beds", Handler: g(admit, m.createBed)},
		{Method: "POST", Path: "/v1/beds/{id}/state", Handler: g(admit, m.setState)},
		{Method: "PUT", Path: "/v1/encounters/{id}/bed", Handler: g(admit, m.assign)},
		{Method: "GET", Path: "/v1/encounters/{id}/stays", Handler: g(read, m.stays)},
		{Method: "GET", Path: "/v1/reports/census", Handler: g(admit, m.census)},
		{Method: "GET", Path: "/v1/reports/bed-indicators", Handler: g(access.ReportsAggregate, m.indicators)},
	}
}

func respond[T any](m *Module, w http.ResponseWriter, r *http.Request, status int, out T, err error) {
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	httpx.WriteJSON(w, status, out)
}

func decode[T any](m *Module, w http.ResponseWriter, r *http.Request) (T, bool) {
	var in T
	if err := httpx.Decode(r, &in); err != nil {
		httpx.Fail(w, r, m.log, err)
		return in, false
	}
	return in, true
}

func (m *Module) wards(w http.ResponseWriter, r *http.Request) {
	out, err := m.svc.Wards(r.Context())
	respond(m, w, r, http.StatusOK, out, err)
}

func (m *Module) createWard(w http.ResponseWriter, r *http.Request) {
	if in, ok := decode[WardInput](m, w, r); ok {
		out, err := m.svc.CreateWard(r.Context(), in)
		respond(m, w, r, http.StatusCreated, out, err)
	}
}

func (m *Module) beds(w http.ResponseWriter, r *http.Request) {
	out, err := m.svc.Beds(r.Context())
	respond(m, w, r, http.StatusOK, out, err)
}

func (m *Module) createBed(w http.ResponseWriter, r *http.Request) {
	if in, ok := decode[BedInput](m, w, r); ok {
		out, err := m.svc.CreateBed(r.Context(), in)
		respond(m, w, r, http.StatusCreated, out, err)
	}
}

func (m *Module) setState(w http.ResponseWriter, r *http.Request) {
	if in, ok := decode[StateInput](m, w, r); ok {
		out, err := m.svc.SetState(r.Context(), r.PathValue("id"), in)
		respond(m, w, r, http.StatusOK, out, err)
	}
}

func (m *Module) assign(w http.ResponseWriter, r *http.Request) {
	if in, ok := decode[AssignInput](m, w, r); ok {
		out, err := m.svc.Assign(r.Context(), r.PathValue("id"), in)
		respond(m, w, r, http.StatusOK, out, err)
	}
}

func (m *Module) stays(w http.ResponseWriter, r *http.Request) {
	out, err := m.svc.Stays(r.Context(), r.PathValue("id"))
	respond(m, w, r, http.StatusOK, out, err)
}

func (m *Module) census(w http.ResponseWriter, r *http.Request) {
	out, err := m.svc.Census(r.Context(), r.URL.Query().Get("date"))
	respond(m, w, r, http.StatusOK, out, err)
}

func (m *Module) indicators(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	out, err := m.svc.BedIndicators(r.Context(), q.Get("site_id"), q.Get("from"), q.Get("to"))
	respond(m, w, r, http.StatusOK, out, err)
}
