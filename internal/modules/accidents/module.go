package accidents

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

// Routes: admisiones registra y consulta los datos del evento, que incluyen
// datos personales de terceros (propietario y conductor del vehículo).
func (m *Module) Routes() []httpx.Route {
	g := m.guard.Require
	admit := access.AdmissionsManage
	return []httpx.Route{
		{Method: "GET", Path: "/v1/reference/fur-codes", Handler: g(access.PatientsRead, m.codes)},
		{Method: "GET", Path: "/v1/accidents", Handler: g(admit, m.list)},
		{Method: "GET", Path: "/v1/encounters/{id}/accident", Handler: g(admit, m.get)},
		{Method: "PUT", Path: "/v1/encounters/{id}/accident", Handler: g(admit, m.save)},
	}
}

func reply[T any](m *Module, w http.ResponseWriter, r *http.Request, out T, err error) {
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (m *Module) codes(w http.ResponseWriter, r *http.Request) {
	out, err := m.svc.Codes(r.Context())
	reply(m, w, r, out, err)
}

func (m *Module) list(w http.ResponseWriter, r *http.Request) {
	out, err := m.svc.List(r.Context())
	reply(m, w, r, out, err)
}

func (m *Module) get(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	var out Event
	if err == nil {
		out, err = m.svc.Get(r.Context(), id)
	}
	reply(m, w, r, out, err)
}

func (m *Module) save(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	var in Input
	if err == nil {
		err = httpx.Decode(r, &in)
	}
	var out Event
	if err == nil {
		out, err = m.svc.Save(r.Context(), id, in)
	}
	reply(m, w, r, out, err)
}
