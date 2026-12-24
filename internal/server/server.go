// Package server arma el router HTTP: rutas de operación, montaje de los
// módulos y el middleware común. No contiene reglas de negocio.
package server

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/lfposadac/galeno/internal/platform/httpx"
)

// Pinger comprueba que la base de datos responde (readiness).
type Pinger interface {
	Ping(ctx context.Context) error
}

// Module es un módulo de negocio montado en la API.
type Module interface {
	Routes() []httpx.Route
}

type Deps struct {
	Log         *slog.Logger
	DB          Pinger
	Spec        []byte
	CORSOrigins []string
	Modules     []Module
}

type server struct {
	log     *slog.Logger
	db      Pinger
	spec    []byte
	modules []Module
}

// Routes lista las rutas de la API: las de operación y las de cada módulo. La
// lista es la fuente del router y de la prueba que la compara con openapi.yaml.
func (s *server) Routes() []httpx.Route {
	routes := []httpx.Route{
		{Method: "GET", Path: "/healthz", Handler: s.health},
		{Method: "GET", Path: "/readyz", Handler: s.ready},
		{Method: "GET", Path: "/openapi.yaml", Handler: s.openapi},
	}
	for _, m := range s.modules {
		routes = append(routes, m.Routes()...)
	}
	return routes
}

// New crea el handler con el middleware común, de afuera hacia adentro:
// recuperación de pánicos, ID de petición, log, cabeceras, CORS y límite de cuerpo.
func New(d Deps) http.Handler {
	s := &server{log: d.Log, db: d.DB, spec: d.Spec, modules: d.Modules}
	mux := http.NewServeMux()
	for _, rt := range s.Routes() {
		mux.HandleFunc(rt.Method+" "+rt.Path, rt.Handler)
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteProblem(w, r, http.StatusNotFound, "No encontrado", "La ruta no existe")
	})
	var h http.Handler = mux
	h = httpx.BodyLimit(1<<20, h)
	h = httpx.CORS(d.CORSOrigins, h)
	h = httpx.SecurityHeaders(h)
	h = httpx.Logging(d.Log, h)
	h = httpx.RequestIDs(h)
	return httpx.Recover(d.Log, h)
}

func (s *server) health(w http.ResponseWriter, _ *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *server) ready(w http.ResponseWriter, r *http.Request) {
	if err := s.db.Ping(r.Context()); err != nil {
		s.log.WarnContext(r.Context(), "base de datos no disponible", "err", err, "request_id", httpx.RequestID(r.Context()))
		httpx.WriteProblem(w, r, http.StatusServiceUnavailable, "No disponible", "La base de datos no responde")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *server) openapi(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/yaml")
	_, _ = w.Write(s.spec)
}
