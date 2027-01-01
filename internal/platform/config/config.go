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
	// JWTPrivateKey: semilla Ed25519 en base64 para firmar los access tokens.
	JWTPrivateKey string
	// MFAKey: clave AES-256 en base64 para cifrar los secretos TOTP en reposo.
	MFAKey string
	// RDAEndpoint: URL base del servidor FHIR que recibe el RDA; vacía, no se envía.
	RDAEndpoint string
	// RDAToken: credencial Bearer para ese servidor.
	RDAToken string
	// OutboxInterval: cada cuánto se despachan los envíos pendientes.
	OutboxInterval time.Duration
	// ViewerURL: plantilla del visor DICOMweb del PACS, con {study} donde va
	// el StudyInstanceUID. Vacía, la consola no ofrece abrir las imágenes.
	ViewerURL string
}

func Load() (Config, error) {
	c := Config{
		Addr:            env("ADDR", ":"+env("PORT", "8080")),
		DatabaseURL:     env("DATABASE_URL", "postgres://galeno:galeno@localhost:5432/galeno?sslmode=disable"),
		CORSOrigins:     split(env("CORS_ORIGINS", "http://localhost:5173")),
		Production:      env("APP_ENV", "development") == "production",
		ShutdownTimeout: 20 * time.Second,
		JWTPrivateKey:   os.Getenv("JWT_PRIVATE_KEY"),
		MFAKey:          os.Getenv("MFA_KEY"),
		RDAEndpoint:     strings.TrimRight(env("RDA_ENDPOINT", ""), "/"),
		RDAToken:        os.Getenv("RDA_TOKEN"),
		OutboxInterval:  5 * time.Second,
		ViewerURL:       env("VIEWER_URL", ""),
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
	if c.ViewerURL != "" && !strings.Contains(c.ViewerURL, "{study}") {
		problems = append(problems, "VIEWER_URL debe llevar {study} donde va el StudyInstanceUID")
	}
	if c.Production {
		if c.ViewerURL != "" && !strings.HasPrefix(c.ViewerURL, "https://") {
			problems = append(problems, "VIEWER_URL solo admite https:// en producción")
		}
		if !strings.Contains(c.DatabaseURL, "sslmode=require") && !strings.Contains(c.DatabaseURL, "sslmode=verify") {
			problems = append(problems, "DATABASE_URL debe usar sslmode=require o verify-full en producción")
		}
		if c.JWTPrivateKey == "" {
			problems = append(problems, "JWT_PRIVATE_KEY es obligatoria en producción (openssl rand -base64 32)")
		}
		if c.MFAKey == "" {
			problems = append(problems, "MFA_KEY es obligatoria en producción (openssl rand -base64 32)")
		}
		if c.RDAEndpoint != "" && !strings.HasPrefix(c.RDAEndpoint, "https://") {
			problems = append(problems, "RDA_ENDPOINT solo admite https:// en producción")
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
