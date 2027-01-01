package purchasing

import (
	"context"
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

// Routes: todo lo hace compras (purchasing.manage) en su sede.
func (m *Module) Routes() []httpx.Route {
	g := func(h http.HandlerFunc) http.HandlerFunc { return m.guard.Require(access.PurchasingManage, h) }
	return []httpx.Route{
		{Method: "GET", Path: "/v1/suppliers", Handler: g(list(m, m.svc.Suppliers))},
		{Method: "POST", Path: "/v1/suppliers", Handler: g(create(m, m.svc.CreateSupplier))},
		{Method: "GET", Path: "/v1/purchase-orders", Handler: g(list(m, m.svc.Orders))},
		{Method: "POST", Path: "/v1/purchase-orders", Handler: g(create(m, m.svc.CreateOrder))},
		{Method: "GET", Path: "/v1/purchase-orders/{id}", Handler: g(withID(m, m.svc.Order))},
		{Method: "POST", Path: "/v1/purchase-orders/{id}/approve", Handler: g(withID(m, m.svc.Approve))},
		{Method: "POST", Path: "/v1/purchase-orders/{id}/cancel", Handler: g(withBody(m, http.StatusOK,
			func(ctx context.Context, id string, in struct {
				Reason string `json:"reason"`
			}) (Order, error) {
				return m.svc.Cancel(ctx, id, in.Reason)
			}))},
		{Method: "POST", Path: "/v1/purchase-orders/{id}/receipts", Handler: g(withBody(m, http.StatusCreated, m.svc.Receive))},
		{Method: "GET", Path: "/v1/supplier-invoices", Handler: g(list(m, m.svc.Invoices))},
		{Method: "POST", Path: "/v1/supplier-invoices", Handler: g(create(m, m.svc.RecordInvoice))},
		{Method: "POST", Path: "/v1/supplier-invoices/{id}/payments", Handler: g(withBody(m, http.StatusCreated, m.svc.Pay))},
		{Method: "GET", Path: "/v1/payables", Handler: g(list(m, m.svc.Payables))},
	}
}

func reply[T any](m *Module, w http.ResponseWriter, r *http.Request, status int, out T, err error) {
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	httpx.WriteJSON(w, status, out)
}

func list[T any](m *Module, fn func(ctx context.Context) ([]T, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		out, err := fn(r.Context())
		reply(m, w, r, http.StatusOK, out, err)
	}
}

func create[In, Out any](m *Module, fn func(ctx context.Context, in In) (Out, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in In
		var out Out
		err := httpx.Decode(r, &in)
		if err == nil {
			out, err = fn(r.Context(), in)
		}
		reply(m, w, r, http.StatusCreated, out, err)
	}
}

func withID[T any](m *Module, fn func(ctx context.Context, id string) (T, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := httpx.PathID(r, "id")
		var out T
		if err == nil {
			out, err = fn(r.Context(), id)
		}
		reply(m, w, r, http.StatusOK, out, err)
	}
}

func withBody[In, Out any](m *Module, status int, fn func(ctx context.Context, id string, in In) (Out, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := httpx.PathID(r, "id")
		var in In
		if err == nil {
			err = httpx.Decode(r, &in)
		}
		var out Out
		if err == nil {
			out, err = fn(r.Context(), id, in)
		}
		reply(m, w, r, status, out, err)
	}
}
