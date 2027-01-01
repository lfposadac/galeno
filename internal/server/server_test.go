package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"

	"github.com/lfposadac/galeno"
	"github.com/lfposadac/galeno/internal/modules/access"
	"github.com/lfposadac/galeno/internal/modules/accidents"
	"github.com/lfposadac/galeno/internal/modules/billing"
	"github.com/lfposadac/galeno/internal/modules/contracts"
	"github.com/lfposadac/galeno/internal/modules/coverage"
	"github.com/lfposadac/galeno/internal/modules/encounters"
	"github.com/lfposadac/galeno/internal/modules/identity"
	"github.com/lfposadac/galeno/internal/modules/imaging"
	"github.com/lfposadac/galeno/internal/modules/inpatient"
	"github.com/lfposadac/galeno/internal/modules/interop"
	"github.com/lfposadac/galeno/internal/modules/inventory"
	"github.com/lfposadac/galeno/internal/modules/lab"
	"github.com/lfposadac/galeno/internal/modules/patients"
	"github.com/lfposadac/galeno/internal/modules/pharmacy"
	"github.com/lfposadac/galeno/internal/modules/purchasing"
	"github.com/lfposadac/galeno/internal/modules/records"
	"github.com/lfposadac/galeno/internal/modules/scheduling"
	"github.com/lfposadac/galeno/internal/modules/surgery"
	"github.com/lfposadac/galeno/internal/modules/traceability"
	"github.com/lfposadac/galeno/internal/platform/httpx"
)

type fakeDB struct{ err error }

func (f fakeDB) Ping(context.Context) error { return f.err }

func handler(db Pinger) http.Handler {
	return New(Deps{Log: slog.New(slog.DiscardHandler), DB: db, Spec: galeno.Spec,
		CORSOrigins: []string{"https://consola.galeno.example"}})
}

func do(h http.Handler, method, path string, header map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	for k, v := range header {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHealthAndReadiness(t *testing.T) {
	assert.Equal(t, http.StatusOK, do(handler(fakeDB{}), "GET", "/healthz", nil).Code)
	assert.Equal(t, http.StatusOK, do(handler(fakeDB{}), "GET", "/readyz", nil).Code)

	rec := do(handler(fakeDB{err: errors.New("conexión rechazada en 10.0.0.5")}), "GET", "/readyz", nil)
	assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
	assert.Equal(t, "application/problem+json", rec.Header().Get("Content-Type"))
	assert.NotContains(t, rec.Body.String(), "10.0.0.5", "el error interno no sale al cliente")
}

func TestUnknownRoutesAnswerProblemDetails(t *testing.T) {
	rec := do(handler(fakeDB{}), "GET", "/v1/patients/123", map[string]string{"X-Request-ID": "req-12345678"})
	require.Equal(t, http.StatusNotFound, rec.Code)
	var p httpx.Problem
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &p))
	assert.Equal(t, httpx.Problem{Type: "about:blank", Title: "No encontrado", Status: 404, Detail: "La ruta no existe", Instance: "req-12345678"}, p)
}

func TestSecurityHeadersOnEveryResponse(t *testing.T) {
	for _, path := range []string{"/healthz", "/no-existe"} {
		h := do(handler(fakeDB{}), "GET", path, nil).Header()
		assert.Equal(t, "nosniff", h.Get("X-Content-Type-Options"), path)
		assert.Equal(t, "default-src 'none'; frame-ancestors 'none'", h.Get("Content-Security-Policy"), path)
		assert.Equal(t, "no-store", h.Get("Cache-Control"), path)
		assert.NotEmpty(t, h.Get("X-Request-ID"), path)
	}
}

func TestCORSOnlyForListedOrigins(t *testing.T) {
	rec := do(handler(fakeDB{}), "OPTIONS", "/healthz", map[string]string{"Origin": "https://consola.galeno.example"})
	assert.Equal(t, http.StatusNoContent, rec.Code)
	assert.Equal(t, "https://consola.galeno.example", rec.Header().Get("Access-Control-Allow-Origin"))

	rec = do(handler(fakeDB{}), "GET", "/healthz", map[string]string{"Origin": "https://otro.example"})
	assert.Empty(t, rec.Header().Get("Access-Control-Allow-Origin"))
}

// TestOpenAPIMatchesRoutes falla si una ruta no está en el contrato o el
// contrato documenta una ruta que no existe.
func TestOpenAPIMatchesRoutes(t *testing.T) {
	var spec struct {
		Paths map[string]map[string]any `yaml:"paths"`
	}
	require.NoError(t, yaml.Unmarshal(galeno.Spec, &spec))
	var documented []string
	for path, ops := range spec.Paths {
		for method := range ops {
			documented = append(documented, strings.ToUpper(method)+" "+path)
		}
	}
	var routed []string
	log := slog.New(slog.DiscardHandler)
	id := identity.New(nil, log)
	acc := access.New(nil, id, log)
	all := &server{modules: []Module{id, acc, patients.New(nil, acc, log), coverage.New(nil, acc, log), scheduling.New(nil, acc, log), encounters.New(nil, acc, log), records.New(nil, acc, log), inpatient.New(nil, acc, log), accidents.New(nil, acc, log), surgery.New(nil, acc, log), inventory.New(nil, acc, log), pharmacy.New(nil, acc, log), lab.New(nil, acc, log), imaging.New(nil, acc, log), purchasing.New(nil, acc, log), traceability.New(nil, acc, log), contracts.New(nil, acc, log), billing.New(nil, acc, log), interop.New(nil, acc, log)}}
	for _, r := range all.Routes() {
		routed = append(routed, r.Method+" "+r.Path)
	}
	slices.Sort(documented)
	slices.Sort(routed)
	assert.Equal(t, documented, routed)
}
