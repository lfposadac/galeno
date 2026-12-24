package interop

import (
	"log/slog"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lfposadac/galeno/internal/modules/access"
	"github.com/lfposadac/galeno/internal/platform/httpx"
	"github.com/lfposadac/galeno/internal/platform/outbox"
)

// Guard es el control de permisos del módulo de acceso.
type Guard interface {
	Require(p access.Permission, next http.HandlerFunc) http.HandlerFunc
}

type Module struct {
	db    *pgxpool.Pool
	guard Guard
	log   *slog.Logger
}

func New(db *pgxpool.Pool, guard Guard, log *slog.Logger) *Module {
	return &Module{db: db, guard: guard, log: log}
}

func (m *Module) Routes() []httpx.Route {
	return []httpx.Route{
		{Method: "GET", Path: "/v1/interop/outbox", Handler: m.guard.Require(access.AuditRead, m.stats)},
	}
}

// stats muestra cuántos envíos hay pendientes, hechos o descartados por tema;
// sin datos de pacientes.
func (m *Module) stats(w http.ResponseWriter, r *http.Request) {
	s, err := outbox.StatsByTopic(r.Context(), m.db)
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	if s == nil {
		s = []outbox.Stats{}
	}
	httpx.WriteJSON(w, http.StatusOK, s)
}
