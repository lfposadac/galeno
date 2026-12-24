package database_test

import (
	"context"
	"regexp"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lfposadac/galeno/internal/platform/database"
	"github.com/lfposadac/galeno/internal/platform/testdb"
)

func TestMigrationFilesAreNumberedInOrder(t *testing.T) {
	names, err := database.Migrations()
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
	_, err := database.Open(context.Background(), "postgres://usuario:secreto@:99999999/x")
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "secreto")
}

// freshPool abre una base vacía propia de la prueba, todavía sin migrar.
func freshPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool, err := database.Open(context.Background(), testdb.Empty(t))
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	return pool
}

func TestMigrateIsIdempotent(t *testing.T) {
	pool := freshPool(t)
	ctx := context.Background()
	require.NoError(t, database.Migrate(ctx, pool))
	require.NoError(t, database.Migrate(ctx, pool), "aplicar dos veces no falla ni repite migraciones")

	names, err := database.Migrations()
	require.NoError(t, err)
	var applied int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM public.schema_migrations`).Scan(&applied))
	assert.Equal(t, len(names), applied)
}

func TestInstitutionIsASingleRowWithAMatchingRegime(t *testing.T) {
	pool := freshPool(t)
	ctx := context.Background()
	require.NoError(t, database.Migrate(ctx, pool))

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
	pool := freshPool(t)
	ctx := context.Background()
	require.NoError(t, database.Migrate(ctx, pool))

	insert := `INSERT INTO platform.sites (code, name, municipality_code) VALUES ($1, $2, $3)`
	_, err := pool.Exec(ctx, insert, "SEDE-1", "Sede principal", "05001")
	require.NoError(t, err)
	_, err = pool.Exec(ctx, insert, "SEDE-1", "Repetida", "05001")
	assert.Error(t, err, "el código de sede es único")
	_, err = pool.Exec(ctx, insert, "SEDE-2", "Sede norte", "5001")
	assert.Error(t, err, "el municipio es un código DIVIPOLA de 5 dígitos")
}
