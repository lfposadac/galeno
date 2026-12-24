// Package testdb da a cada prueba de integración una base PostgreSQL propia,
// recién migrada, que se borra al terminar. Así los paquetes corren en
// paralelo sin pisarse. Necesita TEST_DATABASE_URL con un rol que pueda crear
// bases; sin ella, la prueba se salta.
package testdb

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/lfposadac/galeno/internal/platform/database"
)

// URL devuelve TEST_DATABASE_URL o salta la prueba.
func URL(t testing.TB) string {
	t.Helper()
	u := os.Getenv("TEST_DATABASE_URL")
	if u == "" {
		t.Skip("TEST_DATABASE_URL no está definida")
	}
	return u
}

// Empty crea una base vacía y devuelve su URL; se borra al terminar la prueba.
func Empty(t testing.TB) string {
	t.Helper()
	base := URL(t)
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, base)
	require.NoError(t, err)

	b := make([]byte, 6)
	_, _ = rand.Read(b)
	name := "galeno_t_" + hex.EncodeToString(b)
	_, err = admin.Exec(ctx, "CREATE DATABASE "+name)
	require.NoError(t, err)

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_, _ = admin.Exec(ctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
		_ = admin.Close(ctx)
	})

	u, err := url.Parse(base)
	require.NoError(t, err)
	u.Path = "/" + name
	return u.String()
}

// New crea una base propia, aplica las migraciones y devuelve el pool.
func New(t testing.TB) *pgxpool.Pool {
	t.Helper()
	ctx := context.Background()
	pool, err := database.Open(ctx, Empty(t))
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	require.NoError(t, database.Migrate(ctx, pool))
	return pool
}
