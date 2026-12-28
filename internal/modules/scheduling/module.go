package scheduling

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

// Routes: admisiones configura agendas y asigna citas; quien lee pacientes en
// la sede (profesionales incluidos) ve agendas y cupos.
func (m *Module) Routes() []httpx.Route {
	read, admit := access.PatientsRead, access.AdmissionsManage
	return []httpx.Route{
		{Method: "GET", Path: "/v1/services", Handler: m.guard.Require(read, m.services)},
		{Method: "POST", Path: "/v1/services", Handler: m.guard.Require(admit, m.createService)},
		{Method: "GET", Path: "/v1/rooms", Handler: m.guard.Require(read, m.rooms)},
		{Method: "POST", Path: "/v1/rooms", Handler: m.guard.Require(admit, m.createRoom)},
		{Method: "GET", Path: "/v1/schedule/blocks", Handler: m.guard.Require(read, m.blocks)},
		{Method: "POST", Path: "/v1/schedule/blocks", Handler: m.guard.Require(admit, m.openAgenda)},
		{Method: "POST", Path: "/v1/schedule/blocks/{id}/cancel", Handler: m.guard.Require(admit, m.cancelBlock)},
		{Method: "GET", Path: "/v1/schedule/slots", Handler: m.guard.Require(read, m.slots)},
		{Method: "GET", Path: "/v1/appointments", Handler: m.guard.Require(read, m.agenda)},
		{Method: "POST", Path: "/v1/appointments", Handler: m.guard.Require(admit, m.book)},
		{Method: "POST", Path: "/v1/appointments/{id}/cancel", Handler: m.guard.Require(admit, m.cancel)},
		{Method: "POST", Path: "/v1/appointments/{id}/reschedule", Handler: m.guard.Require(admit, m.reschedule)},
		{Method: "POST", Path: "/v1/appointments/{id}/attendance", Handler: m.guard.Require(admit, m.attendance)},
		{Method: "GET", Path: "/v1/patients/{id}/appointments", Handler: m.guard.Require(read, m.forPatient)},
		{Method: "POST", Path: "/v1/unmet-demand", Handler: m.guard.Require(admit, m.unmet)},
		{Method: "GET", Path: "/v1/reports/appointment-opportunity", Handler: m.guard.Require(admit, m.opportunity)},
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

func (m *Module) services(w http.ResponseWriter, r *http.Request) {
	out, err := m.svc.Services(r.Context())
	if out == nil {
		out = []ClinicService{}
	}
	respond(m, w, r, http.StatusOK, out, err)
}

func (m *Module) createService(w http.ResponseWriter, r *http.Request) {
	if in, ok := decode[ServiceInput](m, w, r); ok {
		out, err := m.svc.CreateService(r.Context(), in)
		respond(m, w, r, http.StatusCreated, out, err)
	}
}

func (m *Module) rooms(w http.ResponseWriter, r *http.Request) {
	out, err := m.svc.Rooms(r.Context())
	if out == nil {
		out = []Room{}
	}
	respond(m, w, r, http.StatusOK, out, err)
}

func (m *Module) createRoom(w http.ResponseWriter, r *http.Request) {
	if in, ok := decode[RoomInput](m, w, r); ok {
		out, err := m.svc.CreateRoom(r.Context(), in)
		respond(m, w, r, http.StatusCreated, out, err)
	}
}

func (m *Module) blocks(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	out, err := m.svc.Blocks(r.Context(), q.Get("from"), q.Get("to"), q.Get("practitioner_id"))
	if out == nil {
		out = []Block{}
	}
	respond(m, w, r, http.StatusOK, out, err)
}

func (m *Module) openAgenda(w http.ResponseWriter, r *http.Request) {
	if in, ok := decode[BlocksInput](m, w, r); ok {
		out, err := m.svc.OpenAgenda(r.Context(), in)
		respond(m, w, r, http.StatusCreated, out, err)
	}
}

func (m *Module) cancelBlock(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	if err == nil {
		err = m.svc.CancelBlock(r.Context(), id)
	}
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (m *Module) slots(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	out, err := m.svc.Slots(r.Context(), q.Get("service_id"), q.Get("from"), q.Get("to"))
	respond(m, w, r, http.StatusOK, out, err)
}

func (m *Module) agenda(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	out, err := m.svc.Agenda(r.Context(), q.Get("date"), q.Get("practitioner_id"))
	if out == nil {
		out = []Appointment{}
	}
	respond(m, w, r, http.StatusOK, out, err)
}

func (m *Module) book(w http.ResponseWriter, r *http.Request) {
	if in, ok := decode[BookInput](m, w, r); ok {
		out, err := m.svc.Book(r.Context(), in)
		respond(m, w, r, http.StatusCreated, out, err)
	}
}

func (m *Module) cancel(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	if in, ok := decode[CancelInput](m, w, r); ok {
		out, err := m.svc.Cancel(r.Context(), id, in)
		respond(m, w, r, http.StatusOK, out, err)
	}
}

func (m *Module) reschedule(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	if in, ok := decode[RescheduleInput](m, w, r); ok {
		out, err := m.svc.Reschedule(r.Context(), id, in)
		respond(m, w, r, http.StatusCreated, out, err)
	}
}

func (m *Module) attendance(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	if in, ok := decode[struct {
		Status string `json:"status"`
	}](m, w, r); ok {
		out, err := m.svc.MarkAttendance(r.Context(), id, in.Status)
		respond(m, w, r, http.StatusOK, out, err)
	}
}

func (m *Module) forPatient(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	var out []Appointment
	if err == nil {
		out, err = m.svc.ForPatient(r.Context(), id)
	}
	if out == nil {
		out = []Appointment{}
	}
	respond(m, w, r, http.StatusOK, out, err)
}

func (m *Module) unmet(w http.ResponseWriter, r *http.Request) {
	if in, ok := decode[UnmetInput](m, w, r); ok {
		if err := m.svc.RecordUnmet(r.Context(), in); err != nil {
			httpx.Fail(w, r, m.log, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func (m *Module) opportunity(w http.ResponseWriter, r *http.Request) {
	out, err := m.svc.Opportunity(r.Context(), r.URL.Query().Get("month"))
	if out == nil {
		out = []OpportunityRow{}
	}
	respond(m, w, r, http.StatusOK, out, err)
}
