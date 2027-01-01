package lab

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

// Routes: bacteriología (lab.results) toma, rechaza, reporta y valida en su
// sede; el médico con relación de cuidado lee los resultados validados.
func (m *Module) Routes() []httpx.Route {
	g := m.guard.Require
	lab := access.LabResults
	return []httpx.Route{
		{Method: "GET", Path: "/v1/lab/catalog", Handler: g(access.PatientsRead, m.catalog)},
		{Method: "GET", Path: "/v1/lab/worklist", Handler: g(lab, m.worklist)},
		{Method: "POST", Path: "/v1/orders/{id}/samples", Handler: g(lab, withBody(m, http.StatusCreated, m.collect))},
		{Method: "GET", Path: "/v1/samples/{id}", Handler: g(lab, withID(m, m.sample))},
		{Method: "POST", Path: "/v1/samples/{id}/reject", Handler: g(lab, withBody(m, http.StatusOK, m.reject))},
		{Method: "POST", Path: "/v1/samples/{id}/results", Handler: g(lab, withBody(m, http.StatusCreated, m.enter))},
		{Method: "POST", Path: "/v1/samples/{id}/validate", Handler: g(lab, withBody(m, http.StatusOK, m.validate))},
		{Method: "GET", Path: "/v1/patients/{id}/lab-results", Handler: g(access.ClinicalRead, withID(m, m.patientResults))},
		{Method: "GET", Path: "/v1/lab/antibiotics", Handler: g(lab, m.antibiotics)},
		{Method: "GET", Path: "/v1/samples/{id}/hl7", Handler: g(lab, m.orderMessage)},
		{Method: "POST", Path: "/v1/lab/hl7", Handler: g(lab, m.receiveHL7)},
	}
}

func reply[T any](m *Module, w http.ResponseWriter, r *http.Request, status int, out T, err error) {
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	httpx.WriteJSON(w, status, out)
}

func withID[T any](m *Module, fn func(r *http.Request, id string) (T, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := httpx.PathID(r, "id")
		var out T
		if err == nil {
			out, err = fn(r, id)
		}
		reply(m, w, r, http.StatusOK, out, err)
	}
}

func withBody[In, Out any](m *Module, status int, fn func(r *http.Request, id string, in In) (Out, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := httpx.PathID(r, "id")
		var in In
		if err == nil {
			err = httpx.Decode(r, &in)
		}
		var out Out
		if err == nil {
			out, err = fn(r, id, in)
		}
		reply(m, w, r, status, out, err)
	}
}

func (m *Module) catalog(w http.ResponseWriter, r *http.Request) {
	out, err := m.svc.Catalog(r.Context())
	reply(m, w, r, http.StatusOK, out, err)
}

func (m *Module) worklist(w http.ResponseWriter, r *http.Request) {
	out, err := m.svc.Worklist(r.Context(), r.URL.Query().Get("all") != "true")
	reply(m, w, r, http.StatusOK, out, err)
}

func (m *Module) collect(r *http.Request, id string, in CollectInput) (Sample, error) {
	return m.svc.Collect(r.Context(), id, in)
}

func (m *Module) sample(r *http.Request, id string) (Sample, error) {
	return m.svc.Sample(r.Context(), id)
}

type rejectInput struct {
	Reason string `json:"reason"`
}

func (m *Module) reject(r *http.Request, id string, in rejectInput) (Sample, error) {
	return m.svc.Reject(r.Context(), id, in.Reason)
}

func (m *Module) enter(r *http.Request, id string, in ResultInput) (Sample, error) {
	return m.svc.Enter(r.Context(), id, in)
}

func (m *Module) validate(r *http.Request, id string, in ValidateInput) (Sample, error) {
	return m.svc.Validate(r.Context(), id, in)
}

func (m *Module) patientResults(r *http.Request, id string) ([]Report, error) {
	return m.svc.PatientResults(r.Context(), id)
}

func (m *Module) antibiotics(w http.ResponseWriter, r *http.Request) {
	out, err := m.svc.Antibiotics(r.Context())
	reply(m, w, r, http.StatusOK, out, err)
}

func (m *Module) orderMessage(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	var out string
	if err == nil {
		out, err = m.svc.OrderMessage(r.Context(), id)
	}
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	w.Header().Set("Content-Type", "application/hl7-v2; charset=utf-8")
	_, _ = w.Write([]byte(out)) // #nosec G705 -- texto HL7 con Content-Type application/hl7-v2 y nosniff: el navegador no lo interpreta como HTML
}

func (m *Module) receiveHL7(w http.ResponseWriter, r *http.Request) {
	var in HL7Input
	err := httpx.Decode(r, &in)
	var out HL7Result
	if err == nil {
		out, err = m.svc.ReceiveResult(r.Context(), in)
	}
	reply(m, w, r, http.StatusCreated, out, err)
}
