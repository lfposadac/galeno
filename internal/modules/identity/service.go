// Package identity autentica al personal: contraseña (Argon2id), segundo
// factor TOTP obligatorio, tokens de acceso cortos (Ed25519) y refresh tokens
// rotativos con detección de reutilización. Cada inicio de sesión, fallo,
// bloqueo y cierre queda en la bitácora de auditoría.
package identity

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lfposadac/galeno/internal/platform/audit"
	"github.com/lfposadac/galeno/internal/platform/httpx"
	"github.com/lfposadac/galeno/internal/platform/security"
)

// Config fija tiempos y límites. Defaults() da los valores de producción.
type Config struct {
	AccessTTL    time.Duration
	RefreshTTL   time.Duration
	ChallengeTTL time.Duration
	MaxFailures  int
	LockFor      time.Duration
}

func Defaults() Config {
	return Config{
		AccessTTL:    10 * time.Minute,
		RefreshTTL:   12 * time.Hour, // un turno largo; luego se vuelve a autenticar
		ChallengeTTL: 5 * time.Minute,
		MaxFailures:  5,
		LockFor:      15 * time.Minute,
	}
}

type Service struct {
	db     *pgxpool.Pool
	pw     security.Argon2id
	jwt    *security.JWT
	sealer *security.Sealer
	cfg    Config
	now    func() time.Time
}

func NewService(db *pgxpool.Pool, jwt *security.JWT, sealer *security.Sealer, cfg Config, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{db: db, pw: security.DefaultArgon2id(), jwt: jwt, sealer: sealer, cfg: cfg, now: now}
}

var (
	ErrInvalidCredentials = httpx.Errf(http.StatusUnauthorized, "Credenciales inválidas", "Revisa el correo, la contraseña o el código")
	ErrLocked             = httpx.Errf(http.StatusTooManyRequests, "Cuenta bloqueada temporalmente", "Hubo demasiados intentos fallidos; espera unos minutos")
	ErrChallenge          = httpx.Errf(http.StatusUnauthorized, "Verificación vencida", "Inicia sesión de nuevo")
	ErrSession            = httpx.Errf(http.StatusUnauthorized, "Sesión inválida", "Inicia sesión de nuevo")
	ErrNoMFA              = httpx.Errf(http.StatusConflict, "Falta configurar el segundo factor", "Configura tu app de autenticación antes de ingresar el código")
	ErrMFAAlreadySet      = httpx.Errf(http.StatusConflict, "El segundo factor ya está configurado", "Ingresa el código de tu app de autenticación")
)

// LoginResult es el paso intermedio: la contraseña fue correcta, falta el código.
type LoginResult struct {
	Challenge   string `json:"challenge"`
	MFAEnrolled bool   `json:"mfa_enrolled"`
}

type MFASetup struct {
	Secret     string `json:"secret"`
	OTPAuthURI string `json:"otpauth_uri"`
}

type Tokens struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
}

type User struct {
	ID       string `json:"id"`
	Email    string `json:"email"`
	FullName string `json:"full_name"`
}

func normEmail(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

func newToken() (string, []byte) {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	tok := base64.RawURLEncoding.EncodeToString(b)
	return tok, hashToken(tok)
}

func hashToken(tok string) []byte {
	sum := sha256.Sum256([]byte(tok))
	return sum[:]
}

// withTx corre fn en una transacción. Si fn devuelve un error de usuario
// (por ejemplo, una contraseña incorrecta), igual confirma: el contador de
// fallos y el evento de auditoría deben quedar guardados.
func (s *Service) withTx(ctx context.Context, fn func(tx pgx.Tx) error) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	ferr := fn(tx)
	var userErr *httpx.Error
	if ferr != nil && !errors.As(ferr, &userErr) {
		return ferr
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	return ferr
}

func (s *Service) record(ctx context.Context, tx pgx.Tx, e audit.Event) error {
	e.RequestID = httpx.RequestID(ctx)
	return audit.Record(ctx, tx, e)
}

type account struct {
	id, hash, email string
	active, mfa     bool
	failures        int
	lockedUntil     *time.Time
	sealedSecret    []byte
	lastStep        int64
}

// fail cuenta un intento fallido y bloquea la cuenta al llegar al límite.
func (s *Service) fail(ctx context.Context, tx pgx.Tx, a account, action string) error {
	failures := a.failures + 1
	var until *time.Time
	if failures >= s.cfg.MaxFailures {
		t := s.now().Add(s.cfg.LockFor)
		until, failures = &t, 0
		action = "auth.locked"
	}
	if _, err := tx.Exec(ctx, `UPDATE identity.users SET failed_logins = $2, locked_until = coalesce($3, locked_until) WHERE id = $1`,
		a.id, failures, until); err != nil {
		return err
	}
	return s.record(ctx, tx, audit.Event{ActorID: a.id, Action: action, ResourceType: "user", ResourceID: a.id})
}

func (s *Service) locked(a account) bool {
	return a.lockedUntil != nil && a.lockedUntil.After(s.now())
}

// Login verifica la contraseña y abre un desafío para el segundo factor.
func (s *Service) Login(ctx context.Context, email, password string) (LoginResult, error) {
	var out LoginResult
	err := s.withTx(ctx, func(tx pgx.Tx) error {
		var a account
		err := tx.QueryRow(ctx, `SELECT id, password_hash, active, mfa_enabled, failed_logins, locked_until
			FROM identity.users WHERE email = $1 FOR UPDATE`, normEmail(email)).
			Scan(&a.id, &a.hash, &a.active, &a.mfa, &a.failures, &a.lockedUntil)
		if errors.Is(err, pgx.ErrNoRows) {
			s.pw.Verify(password, "") // mismo tiempo que con una cuenta real
			if err := s.record(ctx, tx, audit.Event{Action: "auth.login_failed", ResourceType: "user"}); err != nil {
				return err
			}
			return ErrInvalidCredentials
		}
		if err != nil {
			return err
		}
		if s.locked(a) {
			return ErrLocked
		}
		if !s.pw.Verify(password, a.hash) || !a.active {
			if err := s.fail(ctx, tx, a, "auth.login_failed"); err != nil {
				return err
			}
			return ErrInvalidCredentials
		}
		tok, hash := newToken()
		if _, err := tx.Exec(ctx, `INSERT INTO identity.challenges (user_id, token_hash, expires_at) VALUES ($1, $2, $3)`,
			a.id, hash, s.now().Add(s.cfg.ChallengeTTL)); err != nil {
			return err
		}
		out = LoginResult{Challenge: tok, MFAEnrolled: a.mfa}
		return nil
	})
	return out, err
}

// challenge bloquea el desafío vigente y su usuario.
func (s *Service) challenge(ctx context.Context, tx pgx.Tx, tok string) (string, account, error) {
	var id string
	var a account
	err := tx.QueryRow(ctx, `SELECT c.id, u.id, u.email, u.active, u.mfa_enabled, u.failed_logins, u.locked_until, u.totp_secret, u.totp_last_step
		FROM identity.challenges c JOIN identity.users u ON u.id = c.user_id
		WHERE c.token_hash = $1 AND c.used_at IS NULL AND c.expires_at > $2
		FOR UPDATE OF c, u`, hashToken(tok), s.now()).
		Scan(&id, &a.id, &a.email, &a.active, &a.mfa, &a.failures, &a.lockedUntil, &a.sealedSecret, &a.lastStep)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", a, ErrChallenge
	}
	if err == nil && !a.active {
		return "", a, ErrChallenge
	}
	return id, a, err
}

// SetupMFA crea (o reemplaza, si aún no se confirmó) el secreto TOTP del usuario.
func (s *Service) SetupMFA(ctx context.Context, challenge string) (MFASetup, error) {
	var out MFASetup
	err := s.withTx(ctx, func(tx pgx.Tx) error {
		_, a, err := s.challenge(ctx, tx, challenge)
		if err != nil {
			return err
		}
		if a.mfa {
			return ErrMFAAlreadySet
		}
		secret := security.NewTOTPSecret()
		if _, err := tx.Exec(ctx, `UPDATE identity.users SET totp_secret = $2 WHERE id = $1`,
			a.id, s.sealer.Seal(secret, a.id)); err != nil {
			return err
		}
		out = MFASetup{Secret: security.Base32Secret(secret), OTPAuthURI: security.OTPAuthURI("Galeno", a.email, secret)}
		return nil
	})
	return out, err
}

// VerifyMFA valida el código, confirma el segundo factor si era la primera vez
// y abre la sesión.
func (s *Service) VerifyMFA(ctx context.Context, challenge, code string) (Tokens, error) {
	var out Tokens
	err := s.withTx(ctx, func(tx pgx.Tx) error {
		cid, a, err := s.challenge(ctx, tx, challenge)
		if err != nil {
			return err
		}
		if s.locked(a) {
			return ErrLocked
		}
		if a.sealedSecret == nil {
			return ErrNoMFA
		}
		secret, err := s.sealer.Open(a.sealedSecret, a.id)
		if err != nil {
			return err
		}
		step, ok := security.VerifyTOTP(secret, strings.TrimSpace(code), s.now(), a.lastStep)
		if !ok {
			if err := s.fail(ctx, tx, a, "auth.mfa_failed"); err != nil {
				return err
			}
			return ErrInvalidCredentials
		}
		if _, err := tx.Exec(ctx, `UPDATE identity.challenges SET used_at = $2 WHERE id = $1`, cid, s.now()); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE identity.users SET mfa_enabled = true, totp_last_step = $2,
			failed_logins = 0, locked_until = NULL WHERE id = $1`, a.id, step); err != nil {
			return err
		}
		if !a.mfa {
			if err := s.record(ctx, tx, audit.Event{ActorID: a.id, Action: "auth.mfa_enrolled", ResourceType: "user", ResourceID: a.id}); err != nil {
				return err
			}
		}
		out, err = s.openSession(ctx, tx, a.id, "")
		if err != nil {
			return err
		}
		return s.record(ctx, tx, audit.Event{ActorID: a.id, Action: "auth.login", ResourceType: "session"})
	})
	return out, err
}

// openSession crea un refresh token (en una familia nueva o existente) y su access token.
func (s *Service) openSession(ctx context.Context, tx pgx.Tx, userID, family string) (Tokens, error) {
	tok, hash := newToken()
	if family == "" {
		if err := tx.QueryRow(ctx, `SELECT gen_random_uuid()`).Scan(&family); err != nil {
			return Tokens{}, err
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO identity.sessions (user_id, family, token_hash, expires_at) VALUES ($1, $2, $3, $4)`,
		userID, family, hash, s.now().Add(s.cfg.RefreshTTL)); err != nil {
		return Tokens{}, err
	}
	access, exp, err := s.jwt.Issue(userID, s.now())
	if err != nil {
		return Tokens{}, err
	}
	return Tokens{AccessToken: access, TokenType: "Bearer", ExpiresIn: int(exp.Sub(s.now()).Seconds()), RefreshToken: tok}, nil
}

// Refresh rota el refresh token. Presentar uno que ya se renovó o revocó indica
// robo: se revoca toda la familia y el usuario debe autenticarse de nuevo.
func (s *Service) Refresh(ctx context.Context, refresh string) (Tokens, error) {
	var out Tokens
	err := s.withTx(ctx, func(tx pgx.Tx) error {
		var id, userID, family string
		var expires time.Time
		var revoked, replaced *time.Time
		var active bool
		err := tx.QueryRow(ctx, `SELECT s.id, s.user_id, s.family, s.expires_at, s.revoked_at, s.replaced_at, u.active
			FROM identity.sessions s JOIN identity.users u ON u.id = s.user_id
			WHERE s.token_hash = $1 FOR UPDATE OF s`, hashToken(refresh)).
			Scan(&id, &userID, &family, &expires, &revoked, &replaced, &active)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrSession
		}
		if err != nil {
			return err
		}
		if revoked != nil || replaced != nil {
			if err := s.revokeFamily(ctx, tx, family); err != nil {
				return err
			}
			if err := s.record(ctx, tx, audit.Event{ActorID: userID, Action: "auth.refresh_reused", ResourceType: "session"}); err != nil {
				return err
			}
			return ErrSession
		}
		if !expires.After(s.now()) || !active {
			if err := s.revokeFamily(ctx, tx, family); err != nil {
				return err
			}
			return ErrSession
		}
		if _, err := tx.Exec(ctx, `UPDATE identity.sessions SET replaced_at = $2 WHERE id = $1`, id, s.now()); err != nil {
			return err
		}
		out, err = s.openSession(ctx, tx, userID, family)
		return err
	})
	return out, err
}

func (s *Service) revokeFamily(ctx context.Context, tx pgx.Tx, family string) error {
	_, err := tx.Exec(ctx, `UPDATE identity.sessions SET revoked_at = $2 WHERE family = $1 AND revoked_at IS NULL`, family, s.now())
	return err
}

// Logout revoca la familia del refresh token. Un token desconocido no es error:
// cerrar sesión siempre "funciona".
func (s *Service) Logout(ctx context.Context, refresh string) error {
	return s.withTx(ctx, func(tx pgx.Tx) error {
		var userID, family string
		err := tx.QueryRow(ctx, `SELECT user_id, family FROM identity.sessions WHERE token_hash = $1`, hashToken(refresh)).Scan(&userID, &family)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := s.revokeFamily(ctx, tx, family); err != nil {
			return err
		}
		return s.record(ctx, tx, audit.Event{ActorID: userID, Action: "auth.logout", ResourceType: "session"})
	})
}

// Authenticate valida el access token y que el usuario siga activo.
func (s *Service) Authenticate(ctx context.Context, bearer string) (httpx.Principal, error) {
	userID, err := s.jwt.Verify(bearer, s.now())
	if err != nil {
		return httpx.Principal{}, ErrSession
	}
	var active bool
	err = s.db.QueryRow(ctx, `SELECT active FROM identity.users WHERE id = $1`, userID).Scan(&active)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !active) {
		return httpx.Principal{}, ErrSession
	}
	if err != nil {
		return httpx.Principal{}, err
	}
	return httpx.Principal{UserID: userID}, nil
}

func (s *Service) Me(ctx context.Context, userID string) (User, error) {
	var u User
	err := s.db.QueryRow(ctx, `SELECT id, email, full_name FROM identity.users WHERE id = $1`, userID).Scan(&u.ID, &u.Email, &u.FullName)
	return u, err
}

var emailRe = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)

// NewUser son los datos de una cuenta nueva del personal.
type NewUser struct {
	Email, FullName, Password string
}

// Validate aplica las reglas de la cuenta: correo válido, nombre y una
// contraseña de 12 a 128 caracteres (frase larga mejor que símbolos raros).
func (n NewUser) Validate() error {
	email := normEmail(n.Email)
	switch {
	case len(email) > 254 || !emailRe.MatchString(email):
		return httpx.Errf(http.StatusBadRequest, "Correo inválido", "")
	case utf8.RuneCountInString(strings.TrimSpace(n.FullName)) < 2 || utf8.RuneCountInString(n.FullName) > 200:
		return httpx.Errf(http.StatusBadRequest, "Nombre inválido", "Entre 2 y 200 caracteres")
	case utf8.RuneCountInString(n.Password) < 12 || utf8.RuneCountInString(n.Password) > 128:
		return httpx.Errf(http.StatusBadRequest, "Contraseña inválida", "Entre 12 y 128 caracteres")
	}
	return nil
}

// CreateUser crea la cuenta (sin segundo factor: se configura en el primer
// ingreso). actorID es quien la crea; vacío desde la línea de comandos.
func (s *Service) CreateUser(ctx context.Context, n NewUser, actorID string) (string, error) {
	if err := n.Validate(); err != nil {
		return "", err
	}
	hash, err := s.pw.Hash(n.Password)
	if err != nil {
		return "", err
	}
	var id string
	err = s.withTx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `INSERT INTO identity.users (email, full_name, password_hash) VALUES ($1, $2, $3)
			ON CONFLICT (email) DO NOTHING RETURNING id`, normEmail(n.Email), strings.TrimSpace(n.FullName), hash).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.Errf(http.StatusConflict, "Ya existe una cuenta con ese correo", "")
		}
		if err != nil {
			return err
		}
		return s.record(ctx, tx, audit.Event{ActorID: actorID, Action: "identity.user_created", ResourceType: "user", ResourceID: id})
	})
	return id, err
}

// UserSummary es lo que ve la administración de una cuenta.
type UserSummary struct {
	ID          string `json:"id"`
	Email       string `json:"email"`
	FullName    string `json:"full_name"`
	Active      bool   `json:"active"`
	MFAEnrolled bool   `json:"mfa_enrolled"`
	Locked      bool   `json:"locked"`
}

// ListUsers devuelve las cuentas ordenadas por nombre, de a una página.
func (s *Service) ListUsers(ctx context.Context, limit, offset int) ([]UserSummary, int, error) {
	var total int
	if err := s.db.QueryRow(ctx, `SELECT count(*) FROM identity.users`).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Query(ctx, `SELECT id, email, full_name, active, mfa_enabled, coalesce(locked_until > $3, false)
		FROM identity.users ORDER BY full_name, email LIMIT $1 OFFSET $2`, limit, offset, s.now())
	if err != nil {
		return nil, 0, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (UserSummary, error) {
		var u UserSummary
		err := r.Scan(&u.ID, &u.Email, &u.FullName, &u.Active, &u.MFAEnrolled, &u.Locked)
		return u, err
	})
	return out, total, err
}

// UserByID devuelve una cuenta para la administración.
func (s *Service) UserByID(ctx context.Context, id string) (UserSummary, error) {
	var u UserSummary
	err := s.db.QueryRow(ctx, `SELECT id, email, full_name, active, mfa_enabled, coalesce(locked_until > $2, false)
		FROM identity.users WHERE id = $1`, id, s.now()).Scan(&u.ID, &u.Email, &u.FullName, &u.Active, &u.MFAEnrolled, &u.Locked)
	if errors.Is(err, pgx.ErrNoRows) {
		return u, httpx.Errf(http.StatusNotFound, "No encontrado", "")
	}
	return u, err
}

// SetActive activa o desactiva una cuenta. Desactivar cierra todas sus sesiones.
func (s *Service) SetActive(ctx context.Context, actorID, userID string, active bool) error {
	return s.withTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE identity.users SET active = $2 WHERE id = $1`, userID, active)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpx.Errf(http.StatusNotFound, "No encontrado", "")
		}
		action := "identity.user_activated"
		if !active {
			action = "identity.user_deactivated"
			if _, err := tx.Exec(ctx, `UPDATE identity.sessions SET revoked_at = $2 WHERE user_id = $1 AND revoked_at IS NULL`, userID, s.now()); err != nil {
				return err
			}
		}
		return s.record(ctx, tx, audit.Event{ActorID: actorID, Action: action, ResourceType: "user", ResourceID: userID})
	})
}
