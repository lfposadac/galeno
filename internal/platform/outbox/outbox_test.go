package outbox_test

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lfposadac/galeno/internal/platform/outbox"
	"github.com/lfposadac/galeno/internal/platform/testdb"
)

const agg = "7f1d0a5e-2b4c-4e8f-9a61-3c5d7e9f1a2b"

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func setup(t *testing.T) (*pgxpool.Pool, *clock, *outbox.Dispatcher) {
	db := testdb.New(t)
	c := &clock{t: time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)}
	return db, c, outbox.NewDispatcher(db, slog.New(slog.DiscardHandler), c.now)
}

func enqueue(t *testing.T, db *pgxpool.Pool, c *clock, topic, id string) {
	t.Helper()
	require.NoError(t, outbox.Enqueue(context.Background(), db, topic, id, c.now()))
}

type row struct {
	Attempts  int
	Sent      bool
	Dead      bool
	LastError *string
}

func state(t *testing.T, db *pgxpool.Pool) row {
	t.Helper()
	var r row
	require.NoError(t, db.QueryRow(context.Background(),
		`SELECT attempts, sent_at IS NOT NULL, dead_at IS NOT NULL, last_error FROM platform.outbox`).
		Scan(&r.Attempts, &r.Sent, &r.Dead, &r.LastError))
	return r
}

func TestEnqueueIsIdempotent(t *testing.T) {
	db, c, _ := setup(t)
	enqueue(t, db, c, "encounters.closed", agg)
	enqueue(t, db, c, "encounters.closed", agg)
	var n int
	require.NoError(t, db.QueryRow(context.Background(), `SELECT count(*) FROM platform.outbox`).Scan(&n))
	assert.Equal(t, 1, n, "el mismo evento no se encola dos veces")
}

func TestDeliversOnce(t *testing.T) {
	db, c, d := setup(t)
	var calls atomic.Int32
	d.Handle("encounters.closed", func(_ context.Context, id string) error {
		assert.Equal(t, agg, id)
		calls.Add(1)
		return nil
	})
	enqueue(t, db, c, "encounters.closed", agg)
	n, err := d.RunOnce(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	n, err = d.RunOnce(context.Background())
	require.NoError(t, err)
	assert.Zero(t, n, "lo enviado no se repite")
	assert.EqualValues(t, 1, calls.Load())
	assert.Equal(t, row{Attempts: 1, Sent: true}, state(t, db))
}

func TestRetriesWithBackoffAndThenGivesUp(t *testing.T) {
	db, c, d := setup(t)
	d.MaxAttempts = 3
	d.Handle("encounters.closed", func(context.Context, string) error { return errors.New("servicio no disponible") })
	enqueue(t, db, c, "encounters.closed", agg)

	_, err := d.RunOnce(context.Background())
	require.NoError(t, err)
	r := state(t, db)
	assert.Equal(t, 1, r.Attempts)
	assert.False(t, r.Sent || r.Dead)

	n, _ := d.RunOnce(context.Background())
	assert.Zero(t, n, "espera antes de reintentar")

	c.add(time.Minute)
	_, _ = d.RunOnce(context.Background())
	assert.Equal(t, 2, state(t, db).Attempts)
	c.add(2 * time.Minute)
	_, _ = d.RunOnce(context.Background())
	r = state(t, db)
	assert.True(t, r.Dead, "tras el máximo de intentos se descarta y queda a la vista")
	assert.Equal(t, "servicio no disponible", *r.LastError)
}

func TestPermanentErrorsAreNotRetried(t *testing.T) {
	db, c, d := setup(t)
	d.Handle("encounters.closed", func(context.Context, string) error {
		return errors.Join(outbox.ErrPermanent, errors.New("documento rechazado"))
	})
	enqueue(t, db, c, "encounters.closed", agg)
	_, err := d.RunOnce(context.Background())
	require.NoError(t, err)
	r := state(t, db)
	assert.Equal(t, 1, r.Attempts)
	assert.True(t, r.Dead)
}

func TestEventsWithoutHandlerAreDiscarded(t *testing.T) {
	db, c, d := setup(t)
	enqueue(t, db, c, "lab.results", agg)
	_, err := d.RunOnce(context.Background())
	require.NoError(t, err)
	assert.True(t, state(t, db).Dead)
}

func TestConcurrentDispatchersDoNotRepeat(t *testing.T) {
	db, c, d := setup(t)
	other := outbox.NewDispatcher(db, slog.New(slog.DiscardHandler), c.now)
	seen := sync.Map{}
	var calls atomic.Int32
	h := func(_ context.Context, id string) error {
		calls.Add(1)
		_, dup := seen.LoadOrStore(id, true)
		assert.False(t, dup, "un evento se entregó dos veces")
		time.Sleep(5 * time.Millisecond)
		return nil
	}
	d.Handle("encounters.closed", h)
	other.Handle("encounters.closed", h)
	ids := []string{
		"10000000-0000-4000-8000-000000000001", "10000000-0000-4000-8000-000000000002",
		"10000000-0000-4000-8000-000000000003", "10000000-0000-4000-8000-000000000004",
		"10000000-0000-4000-8000-000000000005", "10000000-0000-4000-8000-000000000006",
	}
	for _, id := range ids {
		enqueue(t, db, c, "encounters.closed", id)
	}
	var wg sync.WaitGroup
	for _, x := range []*outbox.Dispatcher{d, other} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := x.RunOnce(context.Background())
			assert.NoError(t, err)
		}()
	}
	wg.Wait()
	assert.EqualValues(t, len(ids), calls.Load())
	stats, err := outbox.StatsByTopic(context.Background(), db)
	require.NoError(t, err)
	assert.Equal(t, []outbox.Stats{{Topic: "encounters.closed", Sent: len(ids)}}, stats)
}
