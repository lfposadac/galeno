package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDefaultsWorkForDevelopment(t *testing.T) {
	t.Setenv("APP_ENV", "")
	t.Setenv("DATABASE_URL", "")
	t.Setenv("PORT", "9090")
	c, err := Load()
	require.NoError(t, err)
	assert.Equal(t, ":9090", c.Addr)
	assert.False(t, c.Production)
	assert.Equal(t, []string{"http://localhost:5173"}, c.CORSOrigins)
}

func TestProductionRejectsInsecureSettings(t *testing.T) {
	t.Setenv("APP_ENV", "production")
	t.Setenv("DATABASE_URL", "postgres://u:p@db:5432/galeno?sslmode=disable")
	t.Setenv("CORS_ORIGINS", "http://consola.galeno.example, https://ok.galeno.example")
	t.Setenv("RDA_ENDPOINT", "http://fhir.galeno.example/")
	t.Setenv("VIEWER_URL", "http://pacs.galeno.example/viewer?StudyInstanceUIDs={study}")
	_, err := Load()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "sslmode")
	assert.Contains(t, err.Error(), "JWT_PRIVATE_KEY")
	assert.Contains(t, err.Error(), "MFA_KEY")
	assert.Contains(t, err.Error(), "http://consola.galeno.example")
	assert.NotContains(t, err.Error(), "https://ok.galeno.example")
	assert.Contains(t, err.Error(), "RDA_ENDPOINT", "los RDA solo viajan cifrados")
	assert.Contains(t, err.Error(), "VIEWER_URL", "las imágenes solo viajan cifradas")
}

func TestViewerURLNeedsTheStudyPlaceholder(t *testing.T) {
	t.Setenv("APP_ENV", "")
	t.Setenv("VIEWER_URL", "https://pacs.galeno.example/viewer")
	_, err := Load()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "{study}")
}

func TestProductionAcceptsSecureSettings(t *testing.T) {
	t.Setenv("APP_ENV", "production")
	t.Setenv("DATABASE_URL", "postgres://u:p@db:5432/galeno?sslmode=verify-full")
	t.Setenv("CORS_ORIGINS", "https://consola.galeno.example")
	t.Setenv("JWT_PRIVATE_KEY", "definida")
	t.Setenv("MFA_KEY", "definida")
	c, err := Load()
	require.NoError(t, err)
	assert.True(t, c.Production)
}
