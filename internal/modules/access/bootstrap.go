package access

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/lfposadac/galeno/internal/modules/identity"
	"github.com/lfposadac/galeno/internal/platform/audit"
	"github.com/lfposadac/galeno/internal/platform/httpx"
)

// Institution son los datos de la institución que opera la instalación.
type Institution struct {
	Name  string
	NIT   string
	NITDV int
	Kind  string // "private" o "ese"
}

var nitRe = regexp.MustCompile(`^[0-9]{6,15}$`)

// NITCheckDigit calcula el dígito de verificación de un NIT con el algoritmo
// de la DIAN (módulo 11 con pesos primos).
func NITCheckDigit(nit string) int {
	weights := []int{3, 7, 13, 17, 19, 23, 29, 37, 41, 43, 47, 53, 59, 67, 71}
	sum := 0
	for i := 0; i < len(nit) && i < len(weights); i++ {
		sum += int(nit[len(nit)-1-i]-'0') * weights[i]
	}
	if r := sum % 11; r > 1 {
		return 11 - r
	}
	return sum % 11
}

func (in Institution) validate() error {
	switch {
	case len(strings.TrimSpace(in.Name)) < 2:
		return errors.New("nombre de la institución inválido")
	case !nitRe.MatchString(in.NIT):
		return errors.New("el NIT va sin puntos ni dígito de verificación (6 a 15 dígitos)")
	case NITCheckDigit(in.NIT) != in.NITDV:
		return errors.New("el dígito de verificación no corresponde al NIT")
	case in.Kind != "private" && in.Kind != "ese":
		return errors.New("el tipo de institución es private o ese")
	}
	return nil
}

// Bootstrap prepara una instalación vacía: institución, primera sede y la
// primera cuenta de administración del sistema. Solo funciona una vez.
func (s *Service) Bootstrap(ctx context.Context, in Institution, site NewSite, admin identity.NewUser) (string, error) {
	if err := in.validate(); err != nil {
		return "", err
	}
	if err := site.validate(); err != nil {
		return "", err
	}
	var exists bool
	if err := s.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM platform.institution)`).Scan(&exists); err != nil {
		return "", err
	}
	if exists {
		return "", errors.New("esta instalación ya tiene institución; usa la API para lo demás")
	}
	adminID, err := s.users.CreateUser(ctx, admin, "")
	var userErr *httpx.Error
	if errors.As(err, &userErr) && userErr.Status == http.StatusConflict {
		// Un intento anterior creó la cuenta y falló después: se reutiliza.
		err = s.db.QueryRow(ctx, `SELECT id FROM identity.users WHERE email = $1`, strings.ToLower(strings.TrimSpace(admin.Email))).Scan(&adminID)
	}
	if err != nil {
		return "", err
	}
	regime := "niif"
	if in.Kind == "ese" {
		regime = "cgn"
	}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO platform.institution (name, nit, nit_dv, kind, accounting_regime) VALUES ($1, $2, $3, $4, $5)`,
			strings.TrimSpace(in.Name), in.NIT, in.NITDV, in.Kind, regime); err != nil {
			return err
		}
		st, err := s.createSite(ctx, tx, "", site)
		if err != nil {
			return err
		}
		var id string
		if err := tx.QueryRow(ctx, `INSERT INTO access.role_assignments (user_id, site_id, role) VALUES ($1, $2, $3) RETURNING id`,
			adminID, st.ID, SystemAdmin).Scan(&id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{Action: "access.role_granted", ResourceType: "role_assignment", ResourceID: id, SiteID: st.ID})
	})
	return adminID, err
}
