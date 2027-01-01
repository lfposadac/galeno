package surgery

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

// Routes: admisiones configura salas y programa; el equipo quirúrgico marca la
// entrada a sala y escribe la descripción y la anestesia; gerencia ve los
// indicadores sin datos de pacientes.
func (m *Module) Routes() []httpx.Route {
	g := m.guard.Require
	read, admit, write := access.PatientsRead, access.AdmissionsManage, access.ClinicalWrite
	return []httpx.Route{
		{Method: "GET", Path: "/v1/surgery-rooms", Handler: g(read, m.rooms)},
		{Method: "POST", Path: "/v1/surgery-rooms", Handler: g(admit, m.createRoom)},
		{Method: "GET", Path: "/v1/surgeries", Handler: g(read, m.board)},
		{Method: "POST", Path: "/v1/surgeries", Handler: g(admit, m.schedule)},
		{Method: "GET", Path: "/v1/surgeries/{id}", Handler: g(read, m.get)},
		{Method: "POST", Path: "/v1/surgeries/{id}/start", Handler: g(write, m.start)},
		{Method: "POST", Path: "/v1/surgeries/{id}/cancel", Handler: g(read, m.cancel)},
		{Method: "POST", Path: "/v1/surgeries/{id}/complete", Handler: g(write, m.complete)},
		{Method: "POST", Path: "/v1/surgeries/{id}/description", Handler: g(write, m.describe)},
		{Method: "POST", Path: "/v1/surgeries/{id}/anesthesia", Handler: g(write, m.anesthesia)},
		{Method: "GET", Path: "/v1/encounters/{id}/surgeries", Handler: g(read, m.forEncounter)},
		{Method: "GET", Path: "/v1/reports/surgery", Handler: g(access.ReportsAggregate, m.report)},
		{Method: "GET", Path: "/v1/surgery-kits", Handler: g(read, m.kits)},
		{Method: "PUT", Path: "/v1/surgery-kits/{cups}", Handler: g(access.InventoryManage, m.saveKit)},
		{Method: "GET", Path: "/v1/surgeries/{id}/supplies", Handler: g(read, m.sheet)},
		{Method: "POST", Path: "/v1/surgeries/{id}/supplies", Handler: g(read, withBody(m, http.StatusCreated, m.recordSupplies))},
		{Method: "POST", Path: "/v1/surgeries/{id}/supplies/returns", Handler: g(read, withBody(m, http.StatusCreated, m.returnSupplies))},
		{Method: "GET", Path: "/v1/encounters/{id}/surgery-charges", Handler: g(access.BillingManage, withID(m, http.StatusOK, m.charges))},
	}
}

func reply[T any](m *Module, w http.ResponseWriter, r *http.Request, status int, out T, err error) {
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	httpx.WriteJSON(w, status, out)
}

func withID[T any](m *Module, status int, fn func(r *http.Request, id string) (T, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := httpx.PathID(r, "id")
		var out T
		if err == nil {
			out, err = fn(r, id)
		}
		reply(m, w, r, status, out, err)
	}
}

func withBody[In, Out any](m *Module, status int, fn func(r *http.Request, id string, in In) (Out, error)) http.HandlerFunc {
	return withID(m, status, func(r *http.Request, id string) (Out, error) {
		var in In
		if err := httpx.Decode(r, &in); err != nil {
			var zero Out
			return zero, err
		}
		return fn(r, id, in)
	})
}

func (m *Module) rooms(w http.ResponseWriter, r *http.Request) {
	out, err := m.svc.Rooms(r.Context())
	reply(m, w, r, http.StatusOK, out, err)
}

func (m *Module) createRoom(w http.ResponseWriter, r *http.Request) {
	var in RoomInput
	err := httpx.Decode(r, &in)
	var out Room
	if err == nil {
		out, err = m.svc.CreateRoom(r.Context(), in)
	}
	reply(m, w, r, http.StatusCreated, out, err)
}

func (m *Module) board(w http.ResponseWriter, r *http.Request) {
	out, err := m.svc.Board(r.Context(), r.URL.Query().Get("date"))
	reply(m, w, r, http.StatusOK, out, err)
}

func (m *Module) schedule(w http.ResponseWriter, r *http.Request) {
	var in ScheduleInput
	err := httpx.Decode(r, &in)
	var out Surgery
	if err == nil {
		out, err = m.svc.Schedule(r.Context(), in)
	}
	reply(m, w, r, http.StatusCreated, out, err)
}

func (m *Module) report(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	out, err := m.svc.Report(r.Context(), q.Get("site_id"), q.Get("from"), q.Get("to"))
	reply(m, w, r, http.StatusOK, out, err)
}

func (m *Module) get(w http.ResponseWriter, r *http.Request) {
	withID(m, http.StatusOK, func(r *http.Request, id string) (Detail, error) { return m.svc.Get(r.Context(), id) })(w, r)
}

func (m *Module) forEncounter(w http.ResponseWriter, r *http.Request) {
	withID(m, http.StatusOK, func(r *http.Request, id string) ([]Surgery, error) { return m.svc.ForEncounter(r.Context(), id) })(w, r)
}

func (m *Module) start(w http.ResponseWriter, r *http.Request) {
	withID(m, http.StatusOK, func(r *http.Request, id string) (Surgery, error) { return m.svc.Start(r.Context(), id) })(w, r)
}

func (m *Module) cancel(w http.ResponseWriter, r *http.Request) {
	withBody(m, http.StatusOK, func(r *http.Request, id string, in struct {
		Reason string `json:"reason"`
	}) (Surgery, error) {
		return m.svc.Cancel(r.Context(), id, in.Reason)
	})(w, r)
}

func (m *Module) complete(w http.ResponseWriter, r *http.Request) {
	withBody(m, http.StatusOK, func(r *http.Request, id string, in DescriptionInput) (Surgery, error) {
		return m.svc.Complete(r.Context(), id, in)
	})(w, r)
}

func (m *Module) describe(w http.ResponseWriter, r *http.Request) {
	withBody(m, http.StatusCreated, func(r *http.Request, id string, in DescriptionInput) (Description, error) {
		return m.svc.Describe(r.Context(), id, in)
	})(w, r)
}

func (m *Module) anesthesia(w http.ResponseWriter, r *http.Request) {
	withBody(m, http.StatusCreated, func(r *http.Request, id string, in AnesthesiaInput) (Anesthesia, error) {
		return m.svc.RecordAnesthesia(r.Context(), id, in)
	})(w, r)
}

func (m *Module) kits(w http.ResponseWriter, r *http.Request) {
	out, err := m.svc.Kits(r.Context())
	reply(m, w, r, http.StatusOK, out, err)
}

func (m *Module) saveKit(w http.ResponseWriter, r *http.Request) {
	var in KitInput
	var out Kit
	err := httpx.Decode(r, &in)
	if err == nil {
		out, err = m.svc.SaveKit(r.Context(), r.PathValue("cups"), in)
	}
	reply(m, w, r, http.StatusOK, out, err)
}

func (m *Module) sheet(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	var out Sheet
	if err == nil {
		out, err = m.svc.Sheet(r.Context(), id, r.URL.Query().Get("warehouse_id"))
	}
	reply(m, w, r, http.StatusOK, out, err)
}

func (m *Module) recordSupplies(r *http.Request, id string, in SupplyInput) (Sheet, error) {
	return m.svc.RecordSupplies(r.Context(), id, in)
}

func (m *Module) returnSupplies(r *http.Request, id string, in SupplyReturnInput) (Sheet, error) {
	return m.svc.ReturnSupplies(r.Context(), id, in)
}

func (m *Module) charges(r *http.Request, id string) ([]Charge, error) {
	return m.svc.Charges(r.Context(), id)
}
