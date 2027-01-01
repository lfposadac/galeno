package inventory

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

// Routes: farmacia y compras manejan bodegas, productos y movimientos.
func (m *Module) Routes() []httpx.Route {
	g, p := m.guard.Require, access.InventoryManage
	return []httpx.Route{
		{Method: "GET", Path: "/v1/warehouses", Handler: g(p, m.warehouses)},
		{Method: "POST", Path: "/v1/warehouses", Handler: g(p, m.createWarehouse)},
		{Method: "GET", Path: "/v1/warehouses/{id}/stock", Handler: g(p, m.stock)},
		{Method: "PUT", Path: "/v1/warehouses/{id}/levels", Handler: g(p, m.setLevel)},
		{Method: "GET", Path: "/v1/warehouses/{id}/items/{item}/kardex", Handler: g(p, m.kardex)},
		{Method: "GET", Path: "/v1/warehouses/{id}/controlled", Handler: g(access.ControlledDrugs, m.controlled)},
		{Method: "GET", Path: "/v1/items", Handler: g(p, m.items)},
		{Method: "POST", Path: "/v1/items", Handler: g(p, m.createItem)},
		{Method: "POST", Path: "/v1/inventory/receipts", Handler: g(p, m.receive)},
		{Method: "POST", Path: "/v1/inventory/transfers", Handler: g(p, m.transfer)},
		{Method: "POST", Path: "/v1/inventory/adjustments", Handler: g(p, m.adjust)},
	}
}

func reply[T any](m *Module, w http.ResponseWriter, r *http.Request, status int, out T, err error) {
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	if status == http.StatusNoContent {
		w.WriteHeader(status)
		return
	}
	httpx.WriteJSON(w, status, out)
}

func body[T any](m *Module, w http.ResponseWriter, r *http.Request) (T, bool) {
	var in T
	if err := httpx.Decode(r, &in); err != nil {
		httpx.Fail(w, r, m.log, err)
		return in, false
	}
	return in, true
}

func (m *Module) warehouses(w http.ResponseWriter, r *http.Request) {
	out, err := m.svc.Warehouses(r.Context())
	reply(m, w, r, http.StatusOK, out, err)
}

func (m *Module) createWarehouse(w http.ResponseWriter, r *http.Request) {
	if in, ok := body[WarehouseInput](m, w, r); ok {
		out, err := m.svc.CreateWarehouse(r.Context(), in)
		reply(m, w, r, http.StatusCreated, out, err)
	}
}

func (m *Module) stock(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	var out []StockRow
	if err == nil {
		out, err = m.svc.Stock(r.Context(), id)
	}
	reply(m, w, r, http.StatusOK, out, err)
}

func (m *Module) setLevel(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	if in, ok := body[LevelInput](m, w, r); ok {
		reply[any](m, w, r, http.StatusNoContent, nil, m.svc.SetLevel(r.Context(), id, in))
	}
}

func (m *Module) kardex(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	var item string
	if err == nil {
		item, err = httpx.PathID(r, "item")
	}
	var out []Movement
	if err == nil {
		out, err = m.svc.Kardex(r.Context(), id, item)
	}
	reply(m, w, r, http.StatusOK, out, err)
}

func (m *Module) controlled(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	var out []ControlledMovement
	if err == nil {
		q := r.URL.Query()
		out, err = m.svc.Controlled(r.Context(), id, q.Get("from"), q.Get("to"))
	}
	reply(m, w, r, http.StatusOK, out, err)
}

func (m *Module) items(w http.ResponseWriter, r *http.Request) {
	out, err := m.svc.Items(r.Context(), r.URL.Query().Get("q"))
	reply(m, w, r, http.StatusOK, out, err)
}

func (m *Module) createItem(w http.ResponseWriter, r *http.Request) {
	if in, ok := body[ItemInput](m, w, r); ok {
		out, err := m.svc.CreateItem(r.Context(), in)
		reply(m, w, r, http.StatusCreated, out, err)
	}
}

func (m *Module) receive(w http.ResponseWriter, r *http.Request) {
	if in, ok := body[ReceiptInput](m, w, r); ok {
		out, err := m.svc.Receive(r.Context(), in)
		reply(m, w, r, http.StatusCreated, out, err)
	}
}

func (m *Module) transfer(w http.ResponseWriter, r *http.Request) {
	if in, ok := body[TransferInput](m, w, r); ok {
		id, err := m.svc.Transfer(r.Context(), in)
		reply(m, w, r, http.StatusCreated, map[string]string{"id": id}, err)
	}
}

func (m *Module) adjust(w http.ResponseWriter, r *http.Request) {
	if in, ok := body[AdjustmentInput](m, w, r); ok {
		reply[any](m, w, r, http.StatusNoContent, nil, m.svc.Adjust(r.Context(), in))
	}
}
