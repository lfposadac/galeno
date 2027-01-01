package imaging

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

// Routes: el tecnólogo (imaging.perform) realiza los estudios de su sede; el
// médico (clinical.write) los informa; quien tiene relación de cuidado los lee.
func (m *Module) Routes() []httpx.Route {
	g := m.guard.Require
	return []httpx.Route{
		{Method: "GET", Path: "/v1/imaging/catalog", Handler: g(access.PatientsRead, list(m, m.svc.Catalog))},
		{Method: "GET", Path: "/v1/imaging/worklist", Handler: g(access.ImagingPerform, list(m, m.svc.Worklist))},
		{Method: "GET", Path: "/v1/imaging/reading-list", Handler: g(access.ClinicalWrite, list(m, m.svc.ReadingList))},
		{Method: "POST", Path: "/v1/orders/{id}/studies", Handler: g(access.ImagingPerform, withBody(m, http.StatusCreated, m.svc.Perform))},
		{Method: "GET", Path: "/v1/studies/{id}", Handler: g(access.PatientsRead, withID(m, m.svc.Get))},
		{Method: "POST", Path: "/v1/studies/{id}/reports", Handler: g(access.ClinicalWrite, withBody(m, http.StatusCreated, m.svc.Sign))},
		{Method: "GET", Path: "/v1/patients/{id}/imaging", Handler: g(access.ClinicalRead, withID(m, m.svc.PatientStudies))},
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
