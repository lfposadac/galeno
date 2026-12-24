package records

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
	}
	if err == nil {
		err = httpx.Decode(r, &in)
	}
	var out Note
	if err == nil {
		out, err = m.svc.Update(r.Context(), id, Input{Content: in.Content, Diagnoses: in.Diagnoses})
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
	}
	if err == nil {
		err = httpx.Decode(r, &in)
	}
	var out Note
	if err == nil {
		out, err = m.svc.Amend(r.Context(), id, in.Reason, Input{Content: in.Content, Diagnoses: in.Diagnoses})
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
