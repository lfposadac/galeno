package records

import (
	"log/slog"
	"net/http"
	"strconv"
	"time"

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

// Escribir pide patients.read en la ruta; el servicio exige además el permiso
// del tipo de nota (clinical.write o nursing.write) y estar en el equipo.
func (m *Module) Routes() []httpx.Route {
	g := m.guard.Require
	return []httpx.Route{
		{Method: "GET", Path: "/v1/reference/icd10", Handler: g(access.PatientsRead, m.icd10)},
		{Method: "POST", Path: "/v1/encounters/{id}/notes", Handler: g(access.PatientsRead, m.create)},
		{Method: "GET", Path: "/v1/notes/{id}", Handler: g(access.ClinicalRead, m.get)},
		{Method: "PUT", Path: "/v1/notes/{id}", Handler: g(access.PatientsRead, m.update)},
		{Method: "POST", Path: "/v1/notes/{id}/sign", Handler: g(access.PatientsRead, m.sign)},
		{Method: "POST", Path: "/v1/notes/{id}/amend", Handler: g(access.PatientsRead, m.amend)},
		{Method: "GET", Path: "/v1/patients/{id}/record", Handler: g(access.ClinicalRead, m.record)},
		{Method: "GET", Path: "/v1/templates", Handler: g(access.PatientsRead, m.templates)},
		{Method: "GET", Path: "/v1/templates/{code}/versions/{version}", Handler: g(access.PatientsRead, m.templateVersion)},
		{Method: "GET", Path: "/v1/reference/cups", Handler: g(access.ClinicalRead, m.cups)},
		{Method: "GET", Path: "/v1/reference/medications", Handler: g(access.ClinicalRead, m.medications)},
		{Method: "POST", Path: "/v1/encounters/{id}/orders", Handler: g(access.ClinicalOrder, m.createOrder)},
		{Method: "POST", Path: "/v1/encounters/{id}/prescriptions", Handler: g(access.ClinicalPrescribe, m.createPrescription)},
		{Method: "GET", Path: "/v1/patients/{id}/orders", Handler: g(access.ClinicalRead, m.patientOrders)},
		{Method: "GET", Path: "/v1/patients/{id}/prescriptions", Handler: g(access.ClinicalRead, m.patientPrescriptions)},
		{Method: "POST", Path: "/v1/orders/{id}/cancel", Handler: g(access.ClinicalOrder, m.cancel("order"))},
		{Method: "POST", Path: "/v1/prescriptions/{id}/cancel", Handler: g(access.ClinicalPrescribe, m.cancel("prescription"))},
		{Method: "POST", Path: "/v1/prescriptions/{id}/items/{line}/administrations", Handler: g(access.NursingWrite, m.administer)},
		{Method: "GET", Path: "/v1/encounters/{id}/kardex", Handler: g(access.PatientsRead, m.kardex)},
		{Method: "GET", Path: "/v1/encounters/{id}/epicrisis", Handler: g(access.PatientsRead, m.epicrisis)},
		{Method: "POST", Path: "/v1/encounters/{id}/assessments", Handler: g(access.ClinicalWrite, m.assess)},
		{Method: "GET", Path: "/v1/encounters/{id}/assessments", Handler: g(access.PatientsRead, m.listAssessments)},
	}
}

func (m *Module) reply(w http.ResponseWriter, r *http.Request, status int, v any, err error) {
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	httpx.WriteJSON(w, status, v)
}

func (m *Module) icd10(w http.ResponseWriter, r *http.Request) {
	out, err := m.svc.SearchICD10(r.Context(), r.URL.Query().Get("q"))
	m.reply(w, r, http.StatusOK, out, err)
}

func (m *Module) create(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	var in Input
	if err == nil {
		err = httpx.Decode(r, &in)
	}
	var out Note
	if err == nil {
		out, err = m.svc.Create(r.Context(), id, in)
	}
	m.reply(w, r, http.StatusCreated, out, err)
}

func (m *Module) get(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	var out Note
	if err == nil {
		out, err = m.svc.Get(r.Context(), id)
	}
	m.reply(w, r, http.StatusOK, out, err)
}

func (m *Module) update(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	var in struct {
		Content   map[string]string `json:"content"`
		Diagnoses []Diagnosis       `json:"diagnoses"`
		Discharge *Discharge        `json:"discharge"`
	}
	if err == nil {
		err = httpx.Decode(r, &in)
	}
	var out Note
	if err == nil {
		out, err = m.svc.Update(r.Context(), id, Input{Content: in.Content, Diagnoses: in.Diagnoses, Discharge: in.Discharge})
	}
	m.reply(w, r, http.StatusOK, out, err)
}

func (m *Module) sign(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	var out Note
	if err == nil {
		out, err = m.svc.Sign(r.Context(), id)
	}
	m.reply(w, r, http.StatusOK, out, err)
}

func (m *Module) amend(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	var in struct {
		Reason    string            `json:"reason"`
		Content   map[string]string `json:"content"`
		Diagnoses []Diagnosis       `json:"diagnoses"`
		Discharge *Discharge        `json:"discharge"`
	}
	if err == nil {
		err = httpx.Decode(r, &in)
	}
	var out Note
	if err == nil {
		out, err = m.svc.Amend(r.Context(), id, in.Reason, Input{Content: in.Content, Diagnoses: in.Diagnoses, Discharge: in.Discharge})
	}
	m.reply(w, r, http.StatusCreated, out, err)
}

func (m *Module) record(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	var out []Note
	if err == nil {
		out, err = m.svc.Record(r.Context(), id)
	}
	if out == nil {
		out = []Note{}
	}
	m.reply(w, r, http.StatusOK, out, err)
}

func (m *Module) cups(w http.ResponseWriter, r *http.Request) {
	out, err := m.svc.SearchCUPS(r.Context(), r.URL.Query().Get("q"))
	m.reply(w, r, http.StatusOK, out, err)
}

func (m *Module) medications(w http.ResponseWriter, r *http.Request) {
	out, err := m.svc.SearchMedications(r.Context(), r.URL.Query().Get("q"))
	m.reply(w, r, http.StatusOK, out, err)
}

func (m *Module) createOrder(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	var in OrderInput
	if err == nil {
		err = httpx.Decode(r, &in)
	}
	var out Order
	if err == nil {
		out, err = m.svc.CreateOrder(r.Context(), id, in)
	}
	m.reply(w, r, http.StatusCreated, out, err)
}

func (m *Module) createPrescription(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	var in PrescriptionInput
	if err == nil {
		err = httpx.Decode(r, &in)
	}
	var out Prescription
	if err == nil {
		out, err = m.svc.CreatePrescription(r.Context(), id, in)
	}
	m.reply(w, r, http.StatusCreated, out, err)
}

func (m *Module) patientOrders(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	var out []Order
	if err == nil {
		out, err = m.svc.PatientOrders(r.Context(), id)
	}
	m.reply(w, r, http.StatusOK, out, err)
}

func (m *Module) patientPrescriptions(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	var out []Prescription
	if err == nil {
		out, err = m.svc.PatientPrescriptions(r.Context(), id)
	}
	m.reply(w, r, http.StatusOK, out, err)
}

func (m *Module) cancel(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := httpx.PathID(r, "id")
		var in struct {
			Reason string `json:"reason"`
		}
		if err == nil {
			err = httpx.Decode(r, &in)
		}
		if err == nil {
			err = m.svc.Cancel(r.Context(), kind, id, in.Reason)
		}
		m.reply(w, r, http.StatusNoContent, nil, err)
	}
}

func (m *Module) templates(w http.ResponseWriter, r *http.Request) {
	out, err := m.svc.Templates(r.Context(), r.URL.Query().Get("kind"))
	m.reply(w, r, http.StatusOK, out, err)
}

func (m *Module) templateVersion(w http.ResponseWriter, r *http.Request) {
	v, err := strconv.Atoi(r.PathValue("version"))
	var out Template
	if err != nil || v < 1 {
		err = errNotFound
	} else {
		out, err = m.svc.TemplateVersion(r.Context(), r.PathValue("code"), v)
	}
	m.reply(w, r, http.StatusOK, out, err)
}

func (m *Module) administer(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	line, lerr := strconv.Atoi(r.PathValue("line"))
	if err == nil && (lerr != nil || line < 1 || line > 20) {
		err = errNotFound
	}
	var in AdministrationInput
	if err == nil {
		err = httpx.Decode(r, &in)
	}
	var out Administration
	if err == nil {
		out, err = m.svc.Administer(r.Context(), id, line, in)
	}
	m.reply(w, r, http.StatusCreated, out, err)
}

// kardex: por omisión, de 12 horas atrás a 12 adelante.
func (m *Module) kardex(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	now := m.svc.now()
	from, to := now.Add(-12*time.Hour), now.Add(12*time.Hour)
	q := r.URL.Query()
	if v := q.Get("from"); v != "" && err == nil {
		from, err = time.Parse(time.RFC3339, v)
	}
	if v := q.Get("to"); v != "" && err == nil {
		to, err = time.Parse(time.RFC3339, v)
	}
	if _, ok := err.(*time.ParseError); ok {
		err = bad("Fecha inválida", "RFC 3339")
	}
	var out []KardexItem
	if err == nil {
		out, err = m.svc.Kardex(r.Context(), id, from, to)
	}
	m.reply(w, r, http.StatusOK, out, err)
}

func (m *Module) epicrisis(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	var out EpicrisisDoc
	if err == nil {
		out, err = m.svc.Epicrisis(r.Context(), id)
	}
	m.reply(w, r, http.StatusOK, out, err)
}

func (m *Module) assess(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	var in AssessmentInput
	if err == nil {
		err = httpx.Decode(r, &in)
	}
	var out Assessment
	if err == nil {
		out, err = m.svc.Assess(r.Context(), id, in)
	}
	m.reply(w, r, http.StatusCreated, out, err)
}

func (m *Module) listAssessments(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	var out []Assessment
	if err == nil {
		out, err = m.svc.Assessments(r.Context(), id)
	}
	m.reply(w, r, http.StatusOK, out, err)
}
