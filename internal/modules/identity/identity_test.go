package identity_test

import (
	"bytes"
	"context"
	"encoding/base32"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lfposadac/galeno"
	"github.com/lfposadac/galeno/internal/modules/identity"
	"github.com/lfposadac/galeno/internal/platform/audit"
	"github.com/lfposadac/galeno/internal/platform/security"
	"github.com/lfposadac/galeno/internal/platform/testdb"
	"github.com/lfposadac/galeno/internal/server"
)

const password = "frase larga de prueba 2026"

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

type env struct {
	t     *testing.T
	pool  *pgxpool.Pool
	svc   *identity.Service
	clock *clock
	h     http.Handler
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := testdb.New(t)
	jwt, _, err := security.NewJWT("", identity.Defaults().AccessTTL)
	require.NoError(t, err)
	sealer, _, err := security.NewSealer("")
	require.NoError(t, err)
	c := &clock{t: time.Now()}
	svc := identity.NewService(pool, jwt, sealer, identity.Defaults(), c.Now)
	log := slog.New(slog.DiscardHandler)
	h := server.New(server.Deps{Log: log, DB: pool, Spec: galeno.Spec, Modules: []server.Module{identity.New(svc, log)}})
	return &env{t: t, pool: pool, svc: svc, clock: c, h: h}
}

func (e *env) user(email string) string {
	e.t.Helper()
	id, err := e.svc.CreateUser(context.Background(), identity.NewUser{Email: email, FullName: "Ana Pérez", Password: password}, "")
	require.NoError(e.t, err)
	return id
}

func (e *env) do(method, path string, body any, token string) (int, map[string]any) {
	e.t.Helper()
	var buf bytes.Buffer
	if body != nil {
		require.NoError(e.t, json.NewEncoder(&buf).Encode(body))
	}
	req := httptest.NewRequest(method, path, &buf)
	req.RemoteAddr = "192.0.2.10:1234"
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	out := map[string]any{}
	raw, _ := io.ReadAll(rec.Body)
	if len(raw) > 0 {
		require.NoError(e.t, json.Unmarshal(raw, &out), string(raw))
	}
	return rec.Code, out
}

func (e *env) login(email, pw string) (int, map[string]any) {
	return e.do("POST", "/v1/auth/login", map[string]string{"email": email, "password": pw}, "")
}

// enroll hace el primer ingreso completo y devuelve el secreto y los tokens.
func (e *env) enroll(email string) ([]byte, map[string]any) {
	e.t.Helper()
	code, out := e.login(email, password)
	require.Equal(e.t, 200, code, out)
	require.Equal(e.t, false, out["mfa_enrolled"])
	challenge := out["challenge"].(string)

	code, setup := e.do("POST", "/v1/auth/mfa/setup", map[string]string{"challenge": challenge}, "")
	require.Equal(e.t, 200, code, setup)
	secret, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(setup["secret"].(string))
	require.NoError(e.t, err)
	assert.Contains(e.t, setup["otpauth_uri"], "otpauth://totp/Galeno:")

	code, tokens := e.do("POST", "/v1/auth/mfa/verify", map[string]string{"challenge": challenge, "code": e.code(secret)}, "")
	require.Equal(e.t, 200, code, tokens)
	return secret, tokens
}

func (e *env) code(secret []byte) string {
	return security.TOTPCode(secret, security.TOTPStep(e.clock.Now()))
}

func (e *env) actions() []string {
	e.t.Helper()
	rows, err := e.pool.Query(context.Background(), `SELECT action FROM audit.events ORDER BY seq`)
	require.NoError(e.t, err)
	defer rows.Close()
	var out []string
	for rows.Next() {
		var a string
		require.NoError(e.t, rows.Scan(&a))
		out = append(out, a)
	}
	return out
}

func TestFirstLoginEnrollsMFAAndOpensASession(t *testing.T) {
	e := newEnv(t)
	id := e.user("ana@clinica.example")

	// Sin segundo factor configurado, el código no se acepta todavía.
	_, out := e.login("ANA@clinica.example ", password)
	code, _ := e.do("POST", "/v1/auth/mfa/verify", map[string]string{"challenge": out["challenge"].(string), "code": "123456"}, "")
	assert.Equal(t, http.StatusConflict, code)

	_, tokens := e.enroll("ana@clinica.example")
	assert.Equal(t, "Bearer", tokens["token_type"])
	assert.EqualValues(t, 600, tokens["expires_in"])

	code, me := e.do("GET", "/v1/me", nil, tokens["access_token"].(string))
	require.Equal(t, 200, code)
	assert.Equal(t, map[string]any{"id": id, "email": "ana@clinica.example", "full_name": "Ana Pérez"}, me)

	assert.Equal(t, []string{"identity.user_created", "auth.mfa_enrolled", "auth.login"}, e.actions())
	broken, err := audit.Verify(context.Background(), e.pool)
	require.NoError(t, err)
	assert.Zero(t, broken)
}

func TestTOTPSecretIsEncryptedAndCodesAreSingleUse(t *testing.T) {
	e := newEnv(t)
	e.user("ana@clinica.example")
	secret, _ := e.enroll("ana@clinica.example")

	var stored []byte
	require.NoError(t, e.pool.QueryRow(context.Background(), `SELECT totp_secret FROM identity.users`).Scan(&stored))
	assert.False(t, bytes.Contains(stored, secret), "el secreto no se guarda en claro")

	// Segundo ingreso en el mismo paso de 30 s: el mismo código ya no sirve.
	_, out := e.login("ana@clinica.example", password)
	assert.Equal(t, true, out["mfa_enrolled"])
	ch := out["challenge"].(string)
	code, _ := e.do("POST", "/v1/auth/mfa/setup", map[string]string{"challenge": ch}, "")
	assert.Equal(t, http.StatusConflict, code, "no se puede reemplazar un segundo factor ya configurado")
	code, _ = e.do("POST", "/v1/auth/mfa/verify", map[string]string{"challenge": ch, "code": e.code(secret)}, "")
	assert.Equal(t, http.StatusUnauthorized, code)

	e.clock.Advance(30 * time.Second)
	code, _ = e.do("POST", "/v1/auth/mfa/verify", map[string]string{"challenge": ch, "code": e.code(secret)}, "")
	assert.Equal(t, 200, code)
	code, _ = e.do("POST", "/v1/auth/mfa/verify", map[string]string{"challenge": ch, "code": e.code(secret)}, "")
	assert.Equal(t, http.StatusUnauthorized, code, "el desafío es de un solo uso")
}

func TestWrongPasswordAndUnknownEmailLookTheSame(t *testing.T) {
	e := newEnv(t)
	e.user("ana@clinica.example")
	c1, wrong := e.login("ana@clinica.example", "otra contraseña larga")
	c2, unknown := e.login("nadie@clinica.example", "otra contraseña larga")
	assert.Equal(t, http.StatusUnauthorized, c1)
	assert.Equal(t, c1, c2)
	delete(wrong, "instance")
	delete(unknown, "instance")
	assert.Equal(t, wrong, unknown)
}

func TestFiveFailuresLockTheAccount(t *testing.T) {
	e := newEnv(t)
	e.user("ana@clinica.example")
	secret, _ := e.enroll("ana@clinica.example")

	for range 3 {
		code, _ := e.login("ana@clinica.example", "otra contraseña larga")
		require.Equal(t, http.StatusUnauthorized, code)
	}
	// Los códigos equivocados también cuentan.
	_, out := e.login("ana@clinica.example", password)
	ch := out["challenge"].(string)
	code, _ := e.do("POST", "/v1/auth/mfa/verify", map[string]string{"challenge": ch, "code": "000000"}, "")
	require.Equal(t, http.StatusUnauthorized, code)
	code, _ = e.do("POST", "/v1/auth/mfa/verify", map[string]string{"challenge": ch, "code": "000001"}, "")
	require.Equal(t, http.StatusUnauthorized, code)

	code, _ = e.login("ana@clinica.example", password)
	assert.Equal(t, http.StatusTooManyRequests, code, "bloqueada aunque la contraseña sea correcta")
	assert.Contains(t, e.actions(), "auth.locked")

	e.clock.Advance(16 * time.Minute)
	code, out = e.login("ana@clinica.example", password)
	require.Equal(t, 200, code)
	code, _ = e.do("POST", "/v1/auth/mfa/verify", map[string]string{"challenge": out["challenge"].(string), "code": e.code(secret)}, "")
	assert.Equal(t, 200, code)
}

func TestChallengesExpire(t *testing.T) {
	e := newEnv(t)
	e.user("ana@clinica.example")
	secret, _ := e.enroll("ana@clinica.example")
	e.clock.Advance(time.Minute)
	_, out := e.login("ana@clinica.example", password)
	e.clock.Advance(6 * time.Minute)
	code, _ := e.do("POST", "/v1/auth/mfa/verify", map[string]string{"challenge": out["challenge"].(string), "code": e.code(secret)}, "")
	assert.Equal(t, http.StatusUnauthorized, code)
}

func TestRefreshRotatesAndReuseRevokesTheFamily(t *testing.T) {
	e := newEnv(t)
	e.user("ana@clinica.example")
	_, first := e.enroll("ana@clinica.example")
	old := first["refresh_token"].(string)

	code, second := e.do("POST", "/v1/auth/refresh", map[string]string{"refresh_token": old}, "")
	require.Equal(t, 200, code)
	fresh := second["refresh_token"].(string)
	assert.NotEqual(t, old, fresh)

	// Alguien presenta el token viejo (robado): se cierra toda la familia.
	code, _ = e.do("POST", "/v1/auth/refresh", map[string]string{"refresh_token": old}, "")
	assert.Equal(t, http.StatusUnauthorized, code)
	code, _ = e.do("POST", "/v1/auth/refresh", map[string]string{"refresh_token": fresh}, "")
	assert.Equal(t, http.StatusUnauthorized, code, "el token legítimo también queda revocado")
	assert.Contains(t, e.actions(), "auth.refresh_reused")
}

func TestRefreshTokensExpire(t *testing.T) {
	e := newEnv(t)
	e.user("ana@clinica.example")
	_, tokens := e.enroll("ana@clinica.example")
	e.clock.Advance(13 * time.Hour)
	code, _ := e.do("POST", "/v1/auth/refresh", map[string]string{"refresh_token": tokens["refresh_token"].(string)}, "")
	assert.Equal(t, http.StatusUnauthorized, code)
}

func TestLogoutRevokesTheSession(t *testing.T) {
	e := newEnv(t)
	e.user("ana@clinica.example")
	_, tokens := e.enroll("ana@clinica.example")
	refresh := tokens["refresh_token"].(string)
	code, _ := e.do("POST", "/v1/auth/logout", map[string]string{"refresh_token": refresh}, "")
	assert.Equal(t, http.StatusNoContent, code)
	code, _ = e.do("POST", "/v1/auth/refresh", map[string]string{"refresh_token": refresh}, "")
	assert.Equal(t, http.StatusUnauthorized, code)
	code, _ = e.do("POST", "/v1/auth/logout", map[string]string{"refresh_token": "desconocido"}, "")
	assert.Equal(t, http.StatusNoContent, code, "cerrar sesión con un token desconocido no revela nada")
}

func TestDeactivatedUsersLoseAccessImmediately(t *testing.T) {
	e := newEnv(t)
	id := e.user("ana@clinica.example")
	_, tokens := e.enroll("ana@clinica.example")
	_, err := e.pool.Exec(context.Background(), `UPDATE identity.users SET active = false WHERE id = $1`, id)
	require.NoError(t, err)

	code, _ := e.do("GET", "/v1/me", nil, tokens["access_token"].(string))
	assert.Equal(t, http.StatusUnauthorized, code, "el access token vigente deja de servir")
	code, _ = e.do("POST", "/v1/auth/refresh", map[string]string{"refresh_token": tokens["refresh_token"].(string)}, "")
	assert.Equal(t, http.StatusUnauthorized, code)
	code, _ = e.login("ana@clinica.example", password)
	assert.Equal(t, http.StatusUnauthorized, code)
}

func TestProtectedRoutesNeedAValidToken(t *testing.T) {
	e := newEnv(t)
	e.user("ana@clinica.example")
	_, tokens := e.enroll("ana@clinica.example")
	access := tokens["access_token"].(string)

	code, _ := e.do("GET", "/v1/me", nil, "")
	assert.Equal(t, http.StatusUnauthorized, code)
	code, _ = e.do("GET", "/v1/me", nil, access[:len(access)-3]+"abc")
	assert.Equal(t, http.StatusUnauthorized, code)
	e.clock.Advance(11 * time.Minute)
	code, _ = e.do("GET", "/v1/me", nil, access)
	assert.Equal(t, http.StatusUnauthorized, code, "el access token dura 10 minutos")
}

func TestCreateUserValidates(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	cases := map[string]identity.NewUser{
		"correo inválido":   {Email: "ana", FullName: "Ana Pérez", Password: password},
		"contraseña corta":  {Email: "ana@clinica.example", FullName: "Ana Pérez", Password: "corta"},
		"contraseña enorme": {Email: "ana@clinica.example", FullName: "Ana Pérez", Password: strings.Repeat("x", 129)},
		"nombre muy corto":  {Email: "ana@clinica.example", FullName: "A", Password: password},
	}
	for name, n := range cases {
		_, err := e.svc.CreateUser(ctx, n, "")
		assert.Error(t, err, name)
	}
	e.user("ana@clinica.example")
	_, err := e.svc.CreateUser(ctx, identity.NewUser{Email: "Ana@Clinica.example", FullName: "Otra Ana", Password: password}, "")
	assert.ErrorContains(t, err, "Ya existe")
}

func TestCredentialEndpointsAreRateLimitedPerIP(t *testing.T) {
	e := newEnv(t)
	for range identity.CredentialsPerIP {
		code, _ := e.login("nadie@clinica.example", "otra contraseña larga")
		require.Equal(t, http.StatusUnauthorized, code)
	}
	code, out := e.login("nadie@clinica.example", "otra contraseña larga")
	assert.Equal(t, http.StatusTooManyRequests, code, out)
}
