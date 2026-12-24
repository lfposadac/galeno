package access_test

import (
	"bytes"
	"context"
	"encoding/base32"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lfposadac/galeno"
	"github.com/lfposadac/galeno/internal/modules/access"
	"github.com/lfposadac/galeno/internal/modules/identity"
	"github.com/lfposadac/galeno/internal/platform/audit"
	"github.com/lfposadac/galeno/internal/platform/httpx"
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
	t       *testing.T
	pool    *pgxpool.Pool
	clock   *clock
	svc     *access.Service
	mod     *access.Module
	h       http.Handler
	adminID string
	siteID  string
	secrets map[string][]byte
}

// newEnv prepara una instalación con institución, sede principal y una
// cuenta de administración ya con su segundo factor.
func newEnv(t *testing.T) *env {
	t.Helper()
	pool := testdb.New(t)
	jwt, _, err := security.NewJWT("", identity.Defaults().AccessTTL)
	require.NoError(t, err)
	sealer, _, err := security.NewSealer("")
	require.NoError(t, err)
	c := &clock{t: time.Now()}
	ids := identity.NewService(pool, jwt, sealer, identity.Defaults(), c.Now)
	log := slog.New(slog.DiscardHandler)
	idm := identity.New(ids, log)
	svc := access.NewService(pool, ids, c.Now)
	mod := access.New(svc, idm, log)
	e := &env{t: t, pool: pool, clock: c, svc: svc, mod: mod, secrets: map[string][]byte{},
		h: server.New(server.Deps{Log: log, DB: pool, Spec: galeno.Spec, Modules: []server.Module{idm, mod}})}

	e.adminID, err = svc.Bootstrap(context.Background(),
		access.Institution{Name: "Clínica de Prueba", NIT: "900123456", NITDV: 8, Kind: "private"},
		access.NewSite{Code: "SEDE-1", Name: "Sede principal", MunicipalityCode: "05001"},
		identity.NewUser{Email: "admin@clinica.example", FullName: "Administración", Password: password})
	require.NoError(t, err)
	require.NoError(t, pool.QueryRow(context.Background(), `SELECT id FROM platform.sites`).Scan(&e.siteID))
	return e
}

func (e *env) do(method, path string, body any, token string, header ...string) (int, any) {
	e.t.Helper()
	var buf bytes.Buffer
	if body != nil {
		require.NoError(e.t, json.NewEncoder(&buf).Encode(body))
	}
	req := httptest.NewRequest(method, path, &buf)
	req.RemoteAddr = "192.0.2.20:1234"
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	var out any
	raw, _ := io.ReadAll(rec.Body)
	if len(raw) > 0 {
		require.NoError(e.t, json.Unmarshal(raw, &out), string(raw))
	}
	return rec.Code, out
}

// token inicia sesión completa (configurando el segundo factor la primera vez).
func (e *env) token(email string) string {
	e.t.Helper()
	code, out := e.do("POST", "/v1/auth/login", map[string]string{"email": email, "password": password}, "")
	require.Equal(e.t, 200, code, out)
	res := out.(map[string]any)
	ch := res["challenge"].(string)
	if !res["mfa_enrolled"].(bool) {
		_, setup := e.do("POST", "/v1/auth/mfa/setup", map[string]string{"challenge": ch}, "")
		secret, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(setup.(map[string]any)["secret"].(string))
		require.NoError(e.t, err)
		e.secrets[email] = secret
	}
	e.clock.Advance(30 * time.Second) // un código nuevo en cada ingreso
	codeStr := security.TOTPCode(e.secrets[email], security.TOTPStep(e.clock.Now()))
	code, out = e.do("POST", "/v1/auth/mfa/verify", map[string]string{"challenge": ch, "code": codeStr}, "")
	require.Equal(e.t, 200, code, out)
	return out.(map[string]any)["access_token"].(string)
}

func (e *env) staff(admin, email string, roles ...access.Role) string {
	e.t.Helper()
	code, out := e.do("POST", "/v1/users", map[string]string{"email": email, "full_name": "Persona de Prueba", "password": password}, admin)
	require.Equal(e.t, http.StatusCreated, code, out)
	id := out.(map[string]any)["id"].(string)
	for _, r := range roles {
		code, out = e.do("POST", "/v1/users/"+id+"/roles", map[string]string{"role": string(r), "site_id": e.siteID}, admin)
		require.Equal(e.t, http.StatusCreated, code, out)
	}
	return id
}

func (e *env) lastAction() string {
	var a string
	require.NoError(e.t, e.pool.QueryRow(context.Background(), `SELECT action FROM audit.events ORDER BY seq DESC LIMIT 1`).Scan(&a))
	return a
}

func TestBootstrapRunsOnceAndChecksTheNIT(t *testing.T) {
	e := newEnv(t)
	_, err := e.svc.Bootstrap(context.Background(),
		access.Institution{Name: "Otra", NIT: "900000001", NITDV: 2, Kind: "private"},
		access.NewSite{Code: "SEDE-2", Name: "Otra sede", MunicipalityCode: "05001"},
		identity.NewUser{Email: "otra@clinica.example", FullName: "Otra", Password: password})
	assert.ErrorContains(t, err, "ya tiene institución")

	fresh := testdb.New(t)
	ids := identity.NewService(fresh, nil, nil, identity.Defaults(), nil)
	_, err = access.NewService(fresh, ids, nil).Bootstrap(context.Background(),
		access.Institution{Name: "Clínica", NIT: "900123456", NITDV: 3, Kind: "private"},
		access.NewSite{Code: "SEDE-1", Name: "Sede", MunicipalityCode: "05001"},
		identity.NewUser{Email: "a@clinica.example", FullName: "Ana", Password: password})
	assert.ErrorContains(t, err, "dígito de verificación")

	var regime string
	require.NoError(t, e.pool.QueryRow(context.Background(), `SELECT accounting_regime FROM platform.institution`).Scan(&regime))
	assert.Equal(t, "niif", regime)
}

func TestAdminManagesStaffAndRoles(t *testing.T) {
	e := newEnv(t)
	admin := e.token("admin@clinica.example")
	doctorID := e.staff(admin, "medica@clinica.example", access.Doctor)

	doctor := e.token("medica@clinica.example")
	code, out := e.do("GET", "/v1/me/roles", nil, doctor)
	require.Equal(t, 200, code)
	roles := out.([]any)
	require.Len(t, roles, 1)
	assert.Equal(t, "doctor", roles[0].(map[string]any)["role"])
	assert.Equal(t, true, roles[0].(map[string]any)["active"])

	code, out = e.do("GET", "/v1/users?limit=10", nil, admin)
	require.Equal(t, 200, code)
	assert.EqualValues(t, 2, out.(map[string]any)["total"])

	code, out = e.do("GET", "/v1/users/"+doctorID, nil, admin)
	require.Equal(t, 200, code, out)
	assert.Equal(t, "medica@clinica.example", out.(map[string]any)["email"])
	assert.Equal(t, true, out.(map[string]any)["mfa_enrolled"])

	code, _ = e.do("POST", "/v1/users/"+doctorID+"/roles", map[string]string{"role": "doctor", "site_id": e.siteID}, admin)
	assert.Equal(t, http.StatusConflict, code, "el mismo rol vigente no se repite")
	code, _ = e.do("POST", "/v1/users/"+doctorID+"/roles", map[string]string{"role": "cirujano", "site_id": e.siteID}, admin)
	assert.Equal(t, http.StatusBadRequest, code)
}

func TestNobodyChangesTheirOwnAccess(t *testing.T) {
	e := newEnv(t)
	admin := e.token("admin@clinica.example")
	code, _ := e.do("POST", "/v1/users/"+e.adminID+"/roles", map[string]string{"role": "internal_audit", "site_id": e.siteID}, admin)
	assert.Equal(t, http.StatusForbidden, code)
	code, _ = e.do("PATCH", "/v1/users/"+e.adminID, map[string]bool{"active": false}, admin)
	assert.Equal(t, http.StatusForbidden, code)
}

func TestOtherRolesCannotAdminister(t *testing.T) {
	e := newEnv(t)
	admin := e.token("admin@clinica.example")
	e.staff(admin, "medica@clinica.example", access.Doctor)
	doctor := e.token("medica@clinica.example")

	for _, req := range []struct{ method, path string }{
		{"GET", "/v1/users"},
		{"GET", "/v1/users/" + e.adminID},
		{"POST", "/v1/sites"},
		{"GET", "/v1/audit/events"},
		{"GET", "/v1/audit/verify"},
	} {
		code, _ := e.do(req.method, req.path, map[string]string{}, doctor)
		assert.Equal(t, http.StatusForbidden, code, req.path)
		assert.Equal(t, "access.denied", e.lastAction(), "el intento queda en la bitácora: %s", req.path)
	}
	// Y la administración del sistema no lee la bitácora: eso es de auditoría interna.
	code, _ := e.do("GET", "/v1/audit/events", nil, admin)
	assert.Equal(t, http.StatusForbidden, code)
}

func TestSiteScopedPermissions(t *testing.T) {
	e := newEnv(t)
	admin := e.token("admin@clinica.example")
	code, out := e.do("POST", "/v1/sites", map[string]string{"code": "SEDE-NORTE", "name": "Sede norte", "municipality_code": "05088"}, admin)
	require.Equal(t, http.StatusCreated, code, out)
	north := out.(map[string]any)["id"].(string)
	e.staff(admin, "medica@clinica.example", access.Doctor) // solo en la sede principal
	doctor := e.token("medica@clinica.example")

	// Una ruta clínica de ejemplo, protegida por sede.
	h := e.mod.Require(access.ClinicalRead, func(w http.ResponseWriter, r *http.Request) {
		p, _ := httpx.PrincipalFrom(r.Context())
		httpx.WriteJSON(w, 200, map[string]string{"site": p.SiteID})
	})
	call := func(site string) int {
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("Authorization", "Bearer "+doctor)
		if site != "" {
			req.Header.Set("X-Site-ID", site)
		}
		rec := httptest.NewRecorder()
		httpx.RequestIDs(h).ServeHTTP(rec, req)
		return rec.Code
	}
	assert.Equal(t, http.StatusBadRequest, call(""), "sin sede no hay permiso por sede")
	assert.Equal(t, 200, call(e.siteID))
	assert.Equal(t, http.StatusForbidden, call(north), "su rol es de la sede principal, no de la norte")

	_, err := e.pool.Exec(context.Background(), `UPDATE platform.sites SET active = false WHERE id = $1`, e.siteID)
	require.NoError(t, err)
	assert.Equal(t, http.StatusForbidden, call(e.siteID), "una sede inactiva no da permisos")
}

func TestRolesHaveAValidityPeriodAndCanBeRevoked(t *testing.T) {
	e := newEnv(t)
	admin := e.token("admin@clinica.example")
	id := e.staff(admin, "turno@clinica.example")
	ctx := context.Background()
	now := e.clock.Now()
	start, end := now.Add(time.Hour), now.Add(3*time.Hour)

	code, out := e.do("POST", "/v1/users/"+id+"/roles", map[string]any{"role": "nurse", "site_id": e.siteID,
		"starts_at": start, "ends_at": end}, admin)
	require.Equal(t, http.StatusCreated, code, out)
	assignment := out.(map[string]any)["id"].(string)
	assert.Equal(t, false, out.(map[string]any)["active"], "un reemplazo que empieza en una hora aún no está vigente")

	can := func() bool {
		ok, err := e.svc.Can(ctx, id, e.siteID, access.NursingWrite)
		require.NoError(t, err)
		return ok
	}
	assert.False(t, can())
	e.clock.Advance(2 * time.Hour)
	assert.True(t, can())
	e.clock.Advance(2 * time.Hour)
	assert.False(t, can(), "el turno terminó")

	e.clock.Advance(-3 * time.Hour)
	code, _ = e.do("DELETE", "/v1/users/"+id+"/roles/"+assignment, nil, e.token("admin@clinica.example"))
	assert.Equal(t, http.StatusNoContent, code)
	assert.False(t, can(), "revocado")
	var kept int
	require.NoError(t, e.pool.QueryRow(ctx, `SELECT count(*) FROM access.role_assignments WHERE id = $1 AND revoked_by IS NOT NULL`, assignment).Scan(&kept))
	assert.Equal(t, 1, kept, "la asignación revocada se conserva con quién la revocó")
}

func TestDeactivatingAUserEndsTheirSessions(t *testing.T) {
	e := newEnv(t)
	admin := e.token("admin@clinica.example")
	id := e.staff(admin, "medica@clinica.example", access.Doctor)
	doctor := e.token("medica@clinica.example")

	code, _ := e.do("PATCH", "/v1/users/"+id, map[string]bool{"active": false}, admin)
	require.Equal(t, http.StatusNoContent, code)
	code, _ = e.do("GET", "/v1/me", nil, doctor)
	assert.Equal(t, http.StatusUnauthorized, code)
	var open int
	require.NoError(t, e.pool.QueryRow(context.Background(), `SELECT count(*) FROM identity.sessions WHERE user_id = $1 AND revoked_at IS NULL`, id).Scan(&open))
	assert.Zero(t, open)
}

func TestInternalAuditReadsAndVerifiesTheLog(t *testing.T) {
	e := newEnv(t)
	admin := e.token("admin@clinica.example")
	e.staff(admin, "auditora@clinica.example", access.InternalAudit)
	auditor := e.token("auditora@clinica.example")

	code, out := e.do("GET", "/v1/audit/events?limit=5&action=access.role_granted", nil, auditor)
	require.Equal(t, 200, code, out)
	for _, ev := range out.([]any) {
		assert.Equal(t, "access.role_granted", ev.(map[string]any)["action"])
	}
	assert.Equal(t, "audit.events_read", e.lastAction(), "consultar la bitácora también queda registrado")

	code, out = e.do("GET", "/v1/audit/verify", nil, auditor)
	require.Equal(t, 200, code)
	assert.Equal(t, map[string]any{"intact": true, "broken_seq": nil}, out)

	code, _ = e.do("GET", "/v1/audit/events?actor_id=no-es-uuid", nil, auditor)
	assert.Equal(t, http.StatusBadRequest, code)
	broken, err := audit.Verify(context.Background(), e.pool)
	require.NoError(t, err)
	assert.Zero(t, broken)
}

func TestUnknownIDsLookLikeMissingResources(t *testing.T) {
	e := newEnv(t)
	admin := e.token("admin@clinica.example")
	code, _ := e.do("GET", "/v1/users/no-es-uuid/roles", nil, admin)
	assert.Equal(t, http.StatusNotFound, code)
	code, _ = e.do("PATCH", "/v1/users/6f1c1a52-0000-4000-8000-000000000099", map[string]bool{"active": false}, admin)
	assert.Equal(t, http.StatusNotFound, code)
	code, _ = e.do("GET", "/v1/users/6f1c1a52-0000-4000-8000-000000000099", nil, admin)
	assert.Equal(t, http.StatusNotFound, code)
}
