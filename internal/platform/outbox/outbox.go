// Package outbox encola eventos para terceros dentro de la transacción que
// los origina y los despacha con reintentos (migración 0008).
package outbox

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Execer es una transacción abierta.
type Execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// Enqueue agrega un evento. Repetir el mismo tema y agregado no duplica.
func Enqueue(ctx context.Context, tx Execer, topic, aggregateID string, at time.Time) error {
	_, err := tx.Exec(ctx, `INSERT INTO platform.outbox (topic, aggregate_id, created_at, next_attempt_at)
		VALUES ($1, $2, $3, $3) ON CONFLICT (topic, aggregate_id) DO NOTHING`, topic, aggregateID, at)
	return err
}

// Handler procesa un evento. Un error se reintenta; ErrPermanent no.
type Handler func(ctx context.Context, aggregateID string) error

// ErrPermanent marca un error que no se arregla reintentando (por ejemplo,
// un rechazo de validación del destinatario).
var ErrPermanent = errors.New("error permanente")

// Dispatcher reparte eventos pendientes entre sus manejadores.
type Dispatcher struct {
	db          *pgxpool.Pool
	log         *slog.Logger
	handlers    map[string]Handler
	now         func() time.Time
	MaxAttempts int
	Batch       int
}

func NewDispatcher(db *pgxpool.Pool, log *slog.Logger, now func() time.Time) *Dispatcher {
	if now == nil {
		now = time.Now
	}
	return &Dispatcher{db: db, log: log, handlers: map[string]Handler{}, now: now, MaxAttempts: 10, Batch: 10}
}

func (d *Dispatcher) Handle(topic string, h Handler) { d.handlers[topic] = h }

// backoff crece exponencialmente: 30 s, 1 min, 2 min… hasta 6 horas.
func backoff(attempts int) time.Duration {
	wait := 30 * time.Second << min(attempts, 10)
	return min(wait, 6*time.Hour)
}

// RunOnce despacha un lote. Cada evento va en su transacción con SKIP LOCKED,
// así varias instancias pueden despachar a la vez sin repetir envíos.
func (d *Dispatcher) RunOnce(ctx context.Context) (int, error) {
	done := 0
	for range d.Batch {
		var id int64
		var topic, aggregate string
		var attempts int
		err := pgx.BeginFunc(ctx, d.db, func(tx pgx.Tx) error {
			err := tx.QueryRow(ctx, `SELECT id, topic, aggregate_id, attempts FROM platform.outbox
				WHERE sent_at IS NULL AND dead_at IS NULL AND next_attempt_at <= $1
				ORDER BY next_attempt_at, id LIMIT 1 FOR UPDATE SKIP LOCKED`, d.now()).Scan(&id, &topic, &aggregate, &attempts)
			if err != nil {
				return err
			}
			h, ok := d.handlers[topic]
			var herr error
			if !ok {
				herr = fmt.Errorf("%w: sin manejador para %s", ErrPermanent, topic)
			} else {
				herr = h(ctx, aggregate)
			}
			attempts++
			switch {
			case herr == nil:
				_, err = tx.Exec(ctx, `UPDATE platform.outbox SET sent_at = $2, attempts = $3, last_error = NULL WHERE id = $1`, id, d.now(), attempts)
			case errors.Is(herr, ErrPermanent) || attempts >= d.MaxAttempts:
				d.log.WarnContext(ctx, "evento descartado", "topic", topic, "outbox_id", id, "err", herr)
				_, err = tx.Exec(ctx, `UPDATE platform.outbox SET dead_at = $2, attempts = $3, last_error = left($4, 200) WHERE id = $1`, id, d.now(), attempts, herr.Error())
			default:
				d.log.InfoContext(ctx, "evento para reintentar", "topic", topic, "outbox_id", id, "attempts", attempts)
				_, err = tx.Exec(ctx, `UPDATE platform.outbox SET attempts = $2, next_attempt_at = $3, last_error = left($4, 200) WHERE id = $1`,
					id, attempts, d.now().Add(backoff(attempts)), herr.Error())
			}
			return err
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return done, nil
		}
		if err != nil {
			return done, err
		}
		done++
	}
	return done, nil
}

// Run despacha cada intervalo hasta que se cancele el contexto.
func (d *Dispatcher) Run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		if _, err := d.RunOnce(ctx); err != nil && ctx.Err() == nil {
			d.log.ErrorContext(ctx, "outbox", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Stats cuenta eventos por estado, para el monitoreo.
type Stats struct {
	Topic   string `json:"topic"`
	Pending int    `json:"pending"`
	Sent    int    `json:"sent"`
	Dead    int    `json:"dead"`
}

func StatsByTopic(ctx context.Context, db *pgxpool.Pool) ([]Stats, error) {
	rows, err := db.Query(ctx, `SELECT topic,
		count(*) FILTER (WHERE sent_at IS NULL AND dead_at IS NULL),
		count(*) FILTER (WHERE sent_at IS NOT NULL),
		count(*) FILTER (WHERE dead_at IS NOT NULL)
		FROM platform.outbox GROUP BY topic ORDER BY topic`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Stats])
}
