package patients

import (
	"log/slog"
	"mime"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"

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

func (m *Module) Routes() []httpx.Route {
	return []httpx.Route{
		{Method: "GET", Path: "/v1/reference/document-types", Handler: m.guard.Require(access.PatientsRead, m.documentTypes)},
		{Method: "GET", Path: "/v1/patients", Handler: m.guard.Require(access.PatientsRead, m.search)},
		{Method: "POST", Path: "/v1/patients", Handler: m.guard.Require(access.PatientsRegister, m.register)},
		{Method: "GET", Path: "/v1/patients/{id}", Handler: m.guard.Require(access.PatientsRead, m.get)},
		{Method: "PUT", Path: "/v1/patients/{id}", Handler: m.guard.Require(access.PatientsRegister, m.update)},
		{Method: "GET", Path: "/v1/patients/{id}/photo", Handler: m.guard.Require(access.PatientsRead, m.photo)},
		{Method: "PUT", Path: "/v1/patients/{id}/photo", Handler: m.guard.Require(access.PatientsRegister, m.savePhoto)},
		{Method: "DELETE", Path: "/v1/patients/{id}/photo", Handler: m.guard.Require(access.PatientsRegister, m.deletePhoto)},
		{Method: "GET", Path: "/v1/patients/{id}/consents", Handler: m.guard.Require(access.PatientsRead, m.consents)},
		{Method: "POST", Path: "/v1/patients/{id}/consents", Handler: m.guard.Require(access.PatientsRegister, m.recordConsent)},
	}
}

func actor(r *http.Request) string {
	p, _ := httpx.PrincipalFrom(r.Context())
	return p.UserID
}

type docType struct {
	Code    string `json:"code"`
	Name    string `json:"name"`
	Numeric bool   `json:"numeric"`
	Source  string `json:"source"`
}

func (m *Module) documentTypes(w http.ResponseWriter, r *http.Request) {
	rows, err := m.svc.db.Query(r.Context(), `SELECT code, name, numeric, source FROM reference.document_types ORDER BY code`)
	if err == nil {
		var out []docType
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[docType])
		if err == nil {
			httpx.WriteJSON(w, http.StatusOK, out)
			return
		}
	}
	httpx.Fail(w, r, m.log, err)
}

func (m *Module) search(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	out, err := m.svc.Search(r.Context(), actor(r), q.Get("document_type"), q.Get("document_number"), q.Get("name"))
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	if out == nil {
		out = []Summary{}
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (m *Module) register(w http.ResponseWriter, r *http.Request) {
	var in Input
	if err := httpx.Decode(r, &in); err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	out, err := m.svc.Register(r.Context(), actor(r), in)
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}

func (m *Module) get(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	if err == nil {
		var out Patient
		if out, err = m.svc.Get(r.Context(), actor(r), id); err == nil {
			httpx.WriteJSON(w, http.StatusOK, out)
			return
		}
	}
	httpx.Fail(w, r, m.log, err)
}

func (m *Module) update(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	var in Input
	if err := httpx.Decode(r, &in); err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	out, err := m.svc.Update(r.Context(), actor(r), id, in)
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (m *Module) consents(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	if err == nil {
		var out []Consent
		if out, err = m.svc.Consents(r.Context(), id); err == nil {
			if out == nil {
				out = []Consent{}
			}
			httpx.WriteJSON(w, http.StatusOK, out)
			return
		}
	}
	httpx.Fail(w, r, m.log, err)
}

func (m *Module) recordConsent(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	var in struct {
		Purpose string `json:"purpose"`
		Granted *bool  `json:"granted"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	if in.Granted == nil {
		httpx.Fail(w, r, m.log, bad("granted", "true si autoriza, false si no"))
		return
	}
	out, err := m.svc.RecordConsent(r.Context(), actor(r), id, in.Purpose, *in.Granted)
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}

func (m *Module) photo(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	if err == nil {
		var img []byte
		if img, err = m.svc.Photo(r.Context(), actor(r), id); err == nil {
			w.Header().Set("Content-Type", "image/jpeg")
			// Es un dato personal: que no quede en cachés compartidas ni en el disco del navegador.
			w.Header().Set("Cache-Control", "private, no-store")
			w.Header().Set("Content-Length", strconv.Itoa(len(img)))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(img)
			return
		}
	}
	httpx.Fail(w, r, m.log, err)
}

func (m *Module) savePhoto(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	if err == nil {
		switch ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); ct {
		case "image/jpeg", "image/png":
			body := http.MaxBytesReader(w, r.Body, MaxPhotoUpload)
			if err = m.svc.SavePhoto(r.Context(), actor(r), id, body); err == nil {
				w.WriteHeader(http.StatusNoContent)
				return
			}
		default:
			err = errPhotoType
		}
	}
	httpx.Fail(w, r, m.log, err)
}

func (m *Module) deletePhoto(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathID(r, "id")
	if err == nil {
		if err = m.svc.DeletePhoto(r.Context(), actor(r), id); err == nil {
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}
	httpx.Fail(w, r, m.log, err)
}
