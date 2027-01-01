package billing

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

// Routes: la cuenta la lleva facturación de la sede (billing.manage).
func (m *Module) Routes() []httpx.Route {
	g := m.guard.Require
	b := access.BillingManage
	return []httpx.Route{
		{Method: "GET", Path: "/v1/cost-sharing", Handler: g(b, m.costSharing)},
		{Method: "GET", Path: "/v1/accounts", Handler: g(b, m.list)},
		{Method: "POST", Path: "/v1/accounts", Handler: g(b, m.open)},
		{Method: "GET", Path: "/v1/accounts/{id}", Handler: g(b, withID(m, http.StatusOK, m.svc.Get))},
		{Method: "POST", Path: "/v1/accounts/{id}/charges", Handler: g(b, m.charge)},
		{Method: "POST", Path: "/v1/accounts/{id}/supplies", Handler: g(b, withID(m, http.StatusCreated, m.svc.ImportSupplies))},
		{Method: "POST", Path: "/v1/accounts/{id}/invoices", Handler: g(b, m.issue)},
		{Method: "POST", Path: "/v1/charges/{id}/void", Handler: g(b, m.void)},
		{Method: "GET", Path: "/v1/receivables", Handler: g(access.ReceivablesManage, m.receivables)},
		{Method: "GET", Path: "/v1/receivables/aging", Handler: g(access.ReceivablesManage, m.aging)},
		{Method: "POST", Path: "/v1/receivables/{id}/filing", Handler: g(access.ReceivablesManage, m.file)},
		{Method: "POST", Path: "/v1/receivables/{id}/collections", Handler: g(access.ReceivablesManage, m.collect)},
	}
}

func reply[T any](m *Module, w http.ResponseWriter, r *http.Request, status int, out T, err error) {
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	httpx.WriteJSON(w, status, out)
}

func withID[T any](m *Module, status int, fn func(ctx context.Context, id string) (T, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := httpx.PathID(r, "id")
		var out T
		if err == nil {
			out, err = fn(r.Context(), id)
		}
		reply(m, w, r, status, out, err)
	}
}

func (m *Module) costSharing(w http.ResponseWriter, r *http.Request) {
	out, err := m.svc.CostSharing(r.Context())
	reply(m, w, r, http.StatusOK, out, err)
}

func (m *Module) list(w http.ResponseWriter, r *http.Request) {
	out, err := m.svc.List(r.Context(), r.URL.Query().Get("all") == "true")
	reply(m, w, r, http.StatusOK, out, err)
}

func (m *Module) open(w http.ResponseWriter, r *http.Request) {
	var in OpenInput
	err := httpx.Decode(r, &in)
	var out Account
	if err == nil {
		out, err = m.svc.Open(r.Context(), in)
	}
	reply(m, w, r, http.StatusCreated, out, err)
}

func (m *Module) charge(w http.ResponseWriter, r *http.Request) {
	withID(m, http.StatusCreated, func(ctx context.Context, id string) (Account, error) {
		var in ChargeInput
		if err := httpx.Decode(r, &in); err != nil {
			return Account{}, err
		}
		return m.svc.AddCharge(ctx, id, in)
	})(w, r)
}

func (m *Module) issue(w http.ResponseWriter, r *http.Request) {
	withID(m, http.StatusCreated, func(ctx context.Context, id string) (Account, error) {
		var in InvoiceInput
		if err := httpx.Decode(r, &in); err != nil {
			return Account{}, err
		}
		return m.svc.Issue(ctx, id, in)
	})(w, r)
}

func (m *Module) void(w http.ResponseWriter, r *http.Request) {
	withID(m, http.StatusOK, func(ctx context.Context, id string) (Account, error) {
		var in struct {
			Reason string `json:"reason"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return Account{}, err
		}
		return m.svc.VoidCharge(ctx, id, in.Reason)
	})(w, r)
}

func (m *Module) receivables(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	out, err := m.svc.Receivables(r.Context(), q.Get("payer_id"), q.Get("all") == "true")
	reply(m, w, r, http.StatusOK, out, err)
}

func (m *Module) aging(w http.ResponseWriter, r *http.Request) {
	out, err := m.svc.AgingReport(r.Context())
	reply(m, w, r, http.StatusOK, out, err)
}

func (m *Module) file(w http.ResponseWriter, r *http.Request) {
	withID(m, http.StatusCreated, func(ctx context.Context, id string) (Receivable, error) {
		var in FilingInput
		if err := httpx.Decode(r, &in); err != nil {
			return Receivable{}, err
		}
		return m.svc.File(ctx, id, in)
	})(w, r)
}

func (m *Module) collect(w http.ResponseWriter, r *http.Request) {
	withID(m, http.StatusCreated, func(ctx context.Context, id string) (Receivable, error) {
		var in CollectionInput
		if err := httpx.Decode(r, &in); err != nil {
			return Receivable{}, err
		}
		return m.svc.Collect(ctx, id, in)
	})(w, r)
}
