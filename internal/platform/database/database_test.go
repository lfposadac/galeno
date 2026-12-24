package database

import (
	"context"
	"os"
	"regexp"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// testPool abre la base de pruebas (TEST_DATABASE_URL) y la deja sin esquemas
// de Galeno, para probar las migraciones desde cero.
func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL no está definida")
	}
	ctx := context.Background()
	pool, err := Open(ctx, url)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	_, err = pool.Exec(ctx, `DROP SCHEMA IF EXISTS platform CASCADE; DROP TABLE IF EXISTS public.schema_migrations`)
	require.NoError(t, err)
	return pool
}

func TestMigrationFilesAreNumberedInOrder(t *testing.T) {
	names, err := Migrations()
	require.NoError(t, err)
	require.NotEmpty(t, names)
	pattern := regexp.MustCompile(`^\d{4}_[a-z0-9_]+\.sql$`)
	for i, n := range names {
		assert.Regexp(t, pattern, n)
		assert.Equal(t, i+1, atoi(n[:4]), "las migraciones van numeradas sin huecos: %s", n)
	}
}

func atoi(s string) int {
	n := 0
	for _, c := range s {
		n = n*10 + int(c-'0')
	}
	return n
}

func TestOpenDoesNotLeakTheConnectionString(t *testing.T) {
	_, err := Open(context.Background(), "postgres://usuario:secreto@:99999999/x")
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "secreto")
}

func TestMigrateIsIdempotent(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	require.NoError(t, Migrate(ctx, pool))
	require.NoError(t, Migrate(ctx, pool), "aplicar dos veces no falla ni repite migraciones")

	names, err := Migrations()
	require.NoError(t, err)
	var applied int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM public.schema_migrations`).Scan(&applied))
	assert.Equal(t, len(names), applied)
}

func TestInstitutionIsASingleRowWithAMatchingRegime(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	require.NoError(t, Migrate(ctx, pool))

	insert := `INSERT INTO platform.institution (name, nit, nit_dv, kind, accounting_regime) VALUES ($1, $2, $3, $4, $5)`

	_, err := pool.Exec(ctx, insert, "ESE Hospital de Prueba", "900123456", 8, "ese", "niif")
	assert.Error(t, err, "una ESE no lleva NIIF")
	_, err = pool.Exec(ctx, insert, "Clínica de Prueba", "900123456", 8, "private", "cgn")
	assert.Error(t, err, "una institución privada no lleva el régimen de la CGN")
	_, err = pool.Exec(ctx, insert, "Clínica de Prueba", "90012A456", 8, "private", "niif")
	assert.Error(t, err, "el NIT solo tiene dígitos")

	_, err = pool.Exec(ctx, insert, "ESE Hospital de Prueba", "900123456", 8, "ese", "cgn")
	require.NoError(t, err)
	_, err = pool.Exec(ctx, insert, "Otra institución", "900000001", 1, "private", "niif")
	assert.Error(t, err, "una instalación atiende a una sola institución")
}

func TestSitesValidateCodes(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	require.NoError(t, Migrate(ctx, pool))

	insert := `INSERT INTO platform.sites (code, name, municipality_code) VALUES ($1, $2, $3)`
	_, err := pool.Exec(ctx, insert, "SEDE-1", "Sede principal", "05001")
	require.NoError(t, err)
	_, err = pool.Exec(ctx, insert, "SEDE-1", "Repetida", "05001")
	assert.Error(t, err, "el código de sede es único")
	_, err = pool.Exec(ctx, insert, "SEDE-2", "Sede norte", "5001")
	assert.Error(t, err, "el municipio es un código DIVIPOLA de 5 dígitos")
}
