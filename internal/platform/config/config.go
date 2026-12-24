// Package config lee la configuración del entorno y la valida al arrancar:
// un servidor mal configurado no debe llegar a recibir tráfico.
package config

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

type Config struct {
	Addr        string
	DatabaseURL string
	CORSOrigins []string
	Production  bool
	// ShutdownTimeout es cuánto se espera a que terminen las peticiones en curso.
	ShutdownTimeout time.Duration
}

func Load() (Config, error) {
	c := Config{
		Addr:            env("ADDR", ":"+env("PORT", "8080")),
		DatabaseURL:     env("DATABASE_URL", "postgres://galeno:galeno@localhost:5432/galeno?sslmode=disable"),
		CORSOrigins:     split(env("CORS_ORIGINS", "http://localhost:5173")),
		Production:      env("APP_ENV", "development") == "production",
		ShutdownTimeout: 20 * time.Second,
	}
	return c, c.Validate()
}

// Validate rechaza configuraciones inseguras en producción: los datos de salud
// no viajan sin cifrar ni se exponen a orígenes sin https.
func (c Config) Validate() error {
	var problems []string
	if c.DatabaseURL == "" {
		problems = append(problems, "DATABASE_URL es obligatoria")
	}
	if c.Production {
		if !strings.Contains(c.DatabaseURL, "sslmode=require") && !strings.Contains(c.DatabaseURL, "sslmode=verify") {
			problems = append(problems, "DATABASE_URL debe usar sslmode=require o verify-full en producción")
		}
		for _, o := range c.CORSOrigins {
			if !strings.HasPrefix(o, "https://") {
				problems = append(problems, fmt.Sprintf("CORS_ORIGINS solo admite https:// en producción (%s)", o))
			}
		}
	}
	if len(problems) > 0 {
		return errors.New("configuración inválida:\n  - " + strings.Join(problems, "\n  - "))
	}
	return nil
}

func env(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

func split(s string) []string {
	var out []string
	for p := range strings.SplitSeq(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
