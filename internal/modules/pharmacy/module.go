package pharmacy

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

// Routes: todo lo hace farmacia de la sede (pharmacy.dispense); los
// medicamentos de control especial piden además pharmacy.controlled, que el
// servicio revisa al ver qué sale.
func (m *Module) Routes() []httpx.Route {
	g := m.guard.Require
	p := access.PharmacyDispense
	return []httpx.Route{
		{Method: "GET", Path: "/v1/pharmacy/queue", Handler: g(p, m.queue)},
		{Method: "GET", Path: "/v1/pharmacy/warehouses", Handler: g(p, m.pharmacies)},
		{Method: "GET", Path: "/v1/prescriptions/{id}/dispensing", Handler: g(p, m.get)},
		{Method: "POST", Path: "/v1/prescriptions/{id}/dispensations", Handler: g(p, m.dispense)},
		{Method: "POST", Path: "/v1/dispensations/{id}/returns", Handler: g(p, m.giveBack)},
	}
}

func reply[T any](m *Module, w http.ResponseWriter, r *http.Request, status int, out T, err error) {
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	httpx.WriteJSON(w, status, out)
}

func (m *Module) queue(w http.ResponseWriter, r *http.Request) {
	out, err := m.svc.Queue(r.Context())
	reply(m, w, r, http.StatusOK, out, err)
}

func (m *Module) pharmacies(w http.ResponseWriter, r *http.Request) {
	out, err := m.svc.Pharmacies(r.Context())
	reply(m, w, r, http.StatusOK, out, err)
}

func (m *Module) get(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	var out Dispensing
	if err == nil {
		out, err = m.svc.Get(r.Context(), id, r.URL.Query().Get("warehouse_id"))
	}
	reply(m, w, r, http.StatusOK, out, err)
}

func (m *Module) dispense(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	var in DispenseInput
	if err == nil {
		err = httpx.Decode(r, &in)
	}
	var out Dispensing
	if err == nil {
		out, err = m.svc.Dispense(r.Context(), id, in)
	}
	reply(m, w, r, http.StatusCreated, out, err)
}

func (m *Module) giveBack(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	var in ReturnInput
	if err == nil {
		err = httpx.Decode(r, &in)
	}
	var out Dispensing
	if err == nil {
		out, err = m.svc.Return(r.Context(), id, in)
	}
	reply(m, w, r, http.StatusCreated, out, err)
}
