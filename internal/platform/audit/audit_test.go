package audit_test

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lfposadac/galeno/internal/platform/audit"
	"github.com/lfposadac/galeno/internal/platform/testdb"
)

const (
	doctor  = "6f1c1a52-0000-4000-8000-000000000001"
	patient = "6f1c1a52-0000-4000-8000-0000000000aa"
)

func record(t *testing.T, pool *pgxpool.Pool, e audit.Event) {
	t.Helper()
	require.NoError(t, pgx.BeginFunc(context.Background(), pool, func(tx pgx.Tx) error {
		return audit.Record(context.Background(), tx, e)
	}))
}

func TestValidate(t *testing.T) {
	cases := map[string]struct {
		e  audit.Event
		ok bool
	}{
		"válido":                  {audit.Event{Action: "records.read", ResourceType: "clinical_note"}, true},
		"acción sin módulo":       {audit.Event{Action: "read", ResourceType: "clinical_note"}, false},
		"acción con mayúsculas":   {audit.Event{Action: "Records.Read", ResourceType: "clinical_note"}, false},
		"recurso inválido":        {audit.Event{Action: "records.read", ResourceType: "nota clínica"}, false},
		"justificación muy corta": {audit.Event{Action: "records.emergency_access", ResourceType: "patient", Reason: "urgente"}, false},
		"justificación válida": {audit.Event{Action: "records.emergency_access", ResourceType: "patient",
			Reason: "Paciente inconsciente en urgencias, sin atención activa"}, true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, c.ok, c.e.Validate() == nil, c.e.Validate())
		})
	}
}

func TestEventsChainAndVerify(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()

	broken, err := audit.Verify(ctx, pool)
	require.NoError(t, err)
	assert.Zero(t, broken, "una cadena vacía está íntegra")

	for _, action := range []string{"auth.login", "records.read", "records.sign"} {
		record(t, pool, audit.Event{ActorID: doctor, Action: action, ResourceType: "clinical_note",
			ResourceID: "nota-1", PatientID: patient, RequestID: "req-12345678"})
	}

	var seqs []int64
	rows, err := pool.Query(ctx, `SELECT seq FROM audit.events ORDER BY seq`)
	require.NoError(t, err)
	seqs, err = pgx.CollectRows(rows, pgx.RowTo[int64])
	require.NoError(t, err)
	assert.Equal(t, []int64{1, 2, 3}, seqs)

	var linked bool
	require.NoError(t, pool.QueryRow(ctx, `SELECT bool_and(e.prev_hash = p.hash)
		FROM audit.events e JOIN audit.events p ON p.seq = e.seq - 1`).Scan(&linked))
	assert.True(t, linked, "cada evento apunta al hash del anterior")

	broken, err = audit.Verify(ctx, pool)
	require.NoError(t, err)
	assert.Zero(t, broken)
}

func TestEventsAreAppendOnly(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	record(t, pool, audit.Event{ActorID: doctor, Action: "records.read", ResourceType: "clinical_note", PatientID: patient})

	for _, sql := range []string{
		`UPDATE audit.events SET actor_id = NULL`,
		`DELETE FROM audit.events`,
		`TRUNCATE audit.events`,
	} {
		_, err := pool.Exec(ctx, sql)
		require.Error(t, err, sql)
		assert.Contains(t, err.Error(), "solo inserción", sql)
	}
}

func TestRollbackLeavesNoGap(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	record(t, pool, audit.Event{Action: "auth.login", ResourceType: "session"})

	// La operación auditada falla: su evento se revierte con ella.
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		require.NoError(t, audit.Record(ctx, tx, audit.Event{Action: "records.sign", ResourceType: "clinical_note"}))
		return assert.AnError
	})
	require.ErrorIs(t, err, assert.AnError)

	record(t, pool, audit.Event{Action: "auth.logout", ResourceType: "session"})
	broken, err := audit.Verify(ctx, pool)
	require.NoError(t, err)
	assert.Zero(t, broken, "un evento revertido no deja huecos en la cadena")
}

func TestConcurrentEventsKeepASingleChain(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	for i := range 40 {
		wg.Go(func() {
			action := "records.read"
			if i%2 == 0 {
				action = "records.sign"
			}
			assert.NoError(t, pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
				return audit.Record(ctx, tx, audit.Event{ActorID: doctor, Action: action, ResourceType: "clinical_note"})
			}))
		})
	}
	wg.Wait()

	var n int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM audit.events`).Scan(&n))
	assert.Equal(t, 40, n)
	broken, err := audit.Verify(ctx, pool)
	require.NoError(t, err)
	assert.Zero(t, broken)
}

// Alguien con acceso de administrador a la base desactiva el trigger y cambia
// un evento: la verificación señala exactamente dónde se rompió la cadena.
func TestVerifyDetectsTampering(t *testing.T) {
	cases := map[string]struct {
		sql  string
		want int64
	}{
		"cambiar el autor": {`UPDATE audit.events SET actor_id = NULL WHERE seq = 2`, 2},
		"cambiar la fecha": {`UPDATE audit.events SET at = at - interval '1 day' WHERE seq = 3`, 3},
		"borrar un evento": {`DELETE FROM audit.events WHERE seq = 2`, 3},
		// Cambiar el evento y rehacer su hash: el 2 queda coherente, pero el 3
		// ya no apunta a él.
		"recalcular su hash": {`UPDATE audit.events SET actor_id = NULL WHERE seq = 2;
			UPDATE audit.events e SET hash = sha256(e.prev_hash || audit.canonical(e)) WHERE e.seq = 2`, 3},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			pool := testdb.New(t)
			ctx := context.Background()
			for range 4 {
				record(t, pool, audit.Event{ActorID: doctor, Action: "records.read", ResourceType: "clinical_note", PatientID: patient})
			}
			_, err := pool.Exec(ctx, `ALTER TABLE audit.events DISABLE TRIGGER events_append_only`)
			require.NoError(t, err)
			_, err = pool.Exec(ctx, c.sql)
			require.NoError(t, err)

			broken, err := audit.Verify(ctx, pool)
			require.NoError(t, err)
			assert.Equal(t, c.want, broken)
		})
	}
}

func TestReasonIsTrimmedAndStored(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	reason := "  Paciente inconsciente en urgencias, sin atención activa  "
	record(t, pool, audit.Event{ActorID: doctor, Action: "records.emergency_access", ResourceType: "patient",
		PatientID: patient, Reason: reason})
	var stored string
	require.NoError(t, pool.QueryRow(ctx, `SELECT reason FROM audit.events`).Scan(&stored))
	assert.Equal(t, strings.TrimSpace(reason), stored)
}
