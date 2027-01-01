package contracts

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

// Routes: los contratos los lleva facturación (billing.manage).
func (m *Module) Routes() []httpx.Route {
	g := m.guard.Require
	b := access.BillingManage
	return []httpx.Route{
		{Method: "GET", Path: "/v1/tariff-manuals", Handler: g(b, m.manuals)},
		{Method: "GET", Path: "/v1/contracts", Handler: g(b, m.list)},
		{Method: "POST", Path: "/v1/contracts", Handler: g(b, m.create)},
		{Method: "GET", Path: "/v1/contracts/{id}", Handler: g(b, m.get)},
		{Method: "PUT", Path: "/v1/contracts/{id}/services", Handler: g(b, m.setServices)},
		{Method: "POST", Path: "/v1/contracts/{id}/terminate", Handler: g(b, m.terminate)},
		{Method: "GET", Path: "/v1/contracts/{id}/price", Handler: g(b, m.quote)},
	}
}

func reply[T any](m *Module, w http.ResponseWriter, r *http.Request, status int, out T, err error) {
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	httpx.WriteJSON(w, status, out)
}

func (m *Module) manuals(w http.ResponseWriter, r *http.Request) {
	out, err := m.svc.Manuals(r.Context())
	reply(m, w, r, http.StatusOK, out, err)
}

func (m *Module) list(w http.ResponseWriter, r *http.Request) {
	out, err := m.svc.List(r.Context(), r.URL.Query().Get("payer_id"))
	reply(m, w, r, http.StatusOK, out, err)
}

func (m *Module) create(w http.ResponseWriter, r *http.Request) {
	var in Input
	err := httpx.Decode(r, &in)
	var out Contract
	if err == nil {
		out, err = m.svc.Create(r.Context(), in)
	}
	reply(m, w, r, http.StatusCreated, out, err)
}

func (m *Module) get(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	var out Detail
	if err == nil {
		out, err = m.svc.Get(r.Context(), id)
	}
	reply(m, w, r, http.StatusOK, out, err)
}

// ServicesInput reemplaza los servicios del contrato.
type ServicesInput struct {
	Services []ServiceInput `json:"services"`
}

func (m *Module) setServices(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	var in ServicesInput
	if err == nil {
		err = httpx.Decode(r, &in)
	}
	var out Detail
	if err == nil {
		out, err = m.svc.SetServices(r.Context(), id, in.Services)
	}
	reply(m, w, r, http.StatusOK, out, err)
}

func (m *Module) terminate(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	var in struct {
		Reason string `json:"reason"`
	}
	if err == nil {
		err = httpx.Decode(r, &in)
	}
	var out Detail
	if err == nil {
		out, err = m.svc.Terminate(r.Context(), id, in.Reason)
	}
	reply(m, w, r, http.StatusOK, out, err)
}

func (m *Module) quote(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	var out Quote
	if err == nil {
		q := r.URL.Query()
		out, err = m.svc.Quote(r.Context(), id, q.Get("cups"), q.Get("on"))
	}
	reply(m, w, r, http.StatusOK, out, err)
}
