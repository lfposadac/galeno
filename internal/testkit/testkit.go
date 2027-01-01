// Package testkit arma, para las pruebas de integración de los módulos, una
// instalación completa de Galeno sobre una base propia: institución, sede
// principal, cuenta de administración y la API con todos los módulos. Las
// cuentas inician sesión de verdad (contraseña y TOTP) con un reloj controlado.
package testkit

import (
	"bytes"
	"context"
	"encoding/base32"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/lfposadac/galeno"
	"github.com/lfposadac/galeno/internal/modules/access"
	"github.com/lfposadac/galeno/internal/modules/accidents"
	"github.com/lfposadac/galeno/internal/modules/billing"
	"github.com/lfposadac/galeno/internal/modules/contracts"
	"github.com/lfposadac/galeno/internal/modules/coverage"
	"github.com/lfposadac/galeno/internal/modules/encounters"
	"github.com/lfposadac/galeno/internal/modules/identity"
	"github.com/lfposadac/galeno/internal/modules/imaging"
	"github.com/lfposadac/galeno/internal/modules/inpatient"
	"github.com/lfposadac/galeno/internal/modules/interop"
	"github.com/lfposadac/galeno/internal/modules/inventory"
	"github.com/lfposadac/galeno/internal/modules/lab"
	"github.com/lfposadac/galeno/internal/modules/patients"
	"github.com/lfposadac/galeno/internal/modules/pharmacy"
	"github.com/lfposadac/galeno/internal/modules/purchasing"
	"github.com/lfposadac/galeno/internal/modules/records"
	"github.com/lfposadac/galeno/internal/modules/scheduling"
	"github.com/lfposadac/galeno/internal/modules/surgery"
	"github.com/lfposadac/galeno/internal/modules/traceability"
	"github.com/lfposadac/galeno/internal/platform/security"
	"github.com/lfposadac/galeno/internal/platform/testdb"
	"github.com/lfposadac/galeno/internal/server"
)

// Password es la contraseña de todas las cuentas de prueba.
const Password = "frase larga de prueba 2026" // #nosec G101 -- contraseña ficticia de cuentas que solo existen en bases de prueba temporales

// Clock es un reloj que la prueba adelanta a voluntad.
type Clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *Clock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *Clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

type Env struct {
	T          *testing.T
	Pool       *pgxpool.Pool
	Clock      *Clock
	Access     *access.Service
	Encounters *encounters.Service
	Patients   *patients.Service
	Coverage   *coverage.Service
	Scheduling *scheduling.Service
	Records    *records.Service
	Handler    http.Handler
	SiteID     string
	// Admin es el access token de la cuenta de administración del sistema.
	Admin   string
	secrets map[string][]byte
}

// New monta la instalación y deja lista la sesión de administración.
func New(t *testing.T) *Env {
	t.Helper()
	pool := testdb.New(t)
	jwt, _, err := security.NewJWT("", identity.Defaults().AccessTTL)
	require.NoError(t, err)
	sealer, _, err := security.NewSealer("")
	require.NoError(t, err)
	c := &Clock{t: time.Now()}
	ids := identity.NewService(pool, jwt, sealer, identity.Defaults(), c.Now)
	log := slog.New(slog.DiscardHandler)
	idm := identity.New(ids, log)
	accSvc := access.NewService(pool, ids, c.Now)
	acc := access.New(accSvc, idm, log)
	patSvc := patients.NewService(pool, c.Now)
	pat := patients.New(patSvc, acc, log)
	covSvc := coverage.NewService(pool, patSvc, c.Now)
	cov := coverage.New(covSvc, acc, log)
	schSvc := scheduling.NewService(pool, patSvc, accSvc, c.Now)
	sch := scheduling.New(schSvc, acc, log)
	encSvc := encounters.NewService(pool, accSvc, patSvc, c.Now)
	enc := encounters.New(encSvc, acc, log)
	recSvc := records.NewService(pool, accSvc, encSvc, patSvc, c.Now)
	recSvc.UseCoverage(covSvc)
	rec := records.New(recSvc, acc, log)
	inp := inpatient.New(inpatient.NewService(pool, encSvc, patSvc, c.Now), acc, log)
	acd := accidents.New(accidents.NewService(pool, encSvc, patSvc, c.Now), acc, log)
	surSvc := surgery.NewService(pool, encSvc, patSvc, accSvc, c.Now)
	sur := surgery.New(surSvc, acc, log)
	inv := inventory.New(inventory.NewService(pool, c.Now), acc, log)
	phm := pharmacy.New(pharmacy.NewService(pool, recSvc, accSvc, c.Now), acc, log)
	buy := purchasing.New(purchasing.NewService(pool, c.Now), acc, log)
	trc := traceability.New(traceability.NewService(pool, patSvc, c.Now), acc, log)
	con := contracts.New(contracts.NewService(pool, covSvc, c.Now), acc, log)
	bil := billing.New(billing.NewService(pool, encSvc, covSvc, patSvc, surSvc, c.Now), acc, log)
	lbm := lab.New(lab.NewService(pool, recSvc, patSvc, encSvc, c.Now), acc, log)
	img := imaging.New(imaging.NewService(pool, recSvc, patSvc, encSvc, accSvc, "https://visor.example/viewer?StudyInstanceUIDs={study}", c.Now), acc, log)
	e := &Env{T: t, Pool: pool, Clock: c, Access: accSvc, Encounters: encSvc, Records: recSvc, secrets: map[string][]byte{},
		Handler: server.New(server.Deps{Log: log, DB: pool, Spec: galeno.Spec,
			Modules: []server.Module{idm, acc, pat, cov, sch, enc, rec, inp, acd, sur, inv, phm, lbm, img, buy, trc, con, bil, interop.New(pool, acc, log)}})}
	e.Patients = patSvc
	e.Coverage = covSvc
	e.Scheduling = schSvc

	_, err = accSvc.Bootstrap(context.Background(),
		access.Institution{Name: "Clínica de Prueba", NIT: "900123456", NITDV: 8, Kind: "private"},
		access.NewSite{Code: "SEDE-1", Name: "Sede principal", MunicipalityCode: "05001"},
		identity.NewUser{Email: "admin@clinica.example", FullName: "Administración", Password: Password})
	require.NoError(t, err)
	require.NoError(t, pool.QueryRow(context.Background(), `SELECT id FROM platform.sites`).Scan(&e.SiteID))
	e.Admin = e.Login("admin@clinica.example")
	return e
}

// Request es una petición de prueba.
type Request struct {
	Method, Path string
	Body         any
	Token        string
	Site         string // X-Site-ID; vacío no la envía
	IP           string // dirección de origen; por defecto 192.0.2.30
}

// Do envía la petición y devuelve el estado y el JSON decodificado.
func (e *Env) Do(r Request) (int, any) {
	e.T.Helper()
	rec := e.Raw(r)
	var out any
	raw, _ := io.ReadAll(rec.Body)
	if len(raw) > 0 {
		require.NoError(e.T, json.Unmarshal(raw, &out), string(raw))
	}
	return rec.Code, out
}

// Raw envía la petición y devuelve la respuesta sin decodificar (CSV, PDF…).
func (e *Env) Raw(r Request) *httptest.ResponseRecorder {
	e.T.Helper()
	var buf bytes.Buffer
	if r.Body != nil {
		require.NoError(e.T, json.NewEncoder(&buf).Encode(r.Body))
	}
	req := httptest.NewRequest(r.Method, r.Path, &buf)
	req.RemoteAddr = "192.0.2.30:1234"
	if r.IP != "" {
		req.RemoteAddr = r.IP + ":1234"
	}
	if r.Token != "" {
		req.Header.Set("Authorization", "Bearer "+r.Token)
	}
	if r.Site != "" {
		req.Header.Set("X-Site-ID", r.Site)
	}
	rec := httptest.NewRecorder()
	e.Handler.ServeHTTP(rec, req)
	return rec
}

// ipFor da a cada cuenta su propia IP de documentación (RFC 5737), para que
// el límite de intentos por IP no se cruce entre cuentas de la misma prueba.
func ipFor(email string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(email))
	return fmt.Sprintf("198.51.100.%d", h.Sum32()%250+1)
}

// Login hace el ingreso completo, configurando el segundo factor la primera vez.
func (e *Env) Login(email string) string {
	e.T.Helper()
	ip := ipFor(email)
	code, out := e.Do(Request{Method: "POST", Path: "/v1/auth/login", IP: ip, Body: map[string]string{"email": email, "password": Password}})
	require.Equal(e.T, 200, code, out)
	res := out.(map[string]any)
	ch := res["challenge"].(string)
	if !res["mfa_enrolled"].(bool) {
		_, setup := e.Do(Request{Method: "POST", Path: "/v1/auth/mfa/setup", IP: ip, Body: map[string]string{"challenge": ch}})
		secret, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(setup.(map[string]any)["secret"].(string))
		require.NoError(e.T, err)
		e.secrets[email] = secret
	}
	e.Clock.Advance(30 * time.Second) // un código TOTP nuevo en cada ingreso
	totp := security.TOTPCode(e.secrets[email], security.TOTPStep(e.Clock.Now()))
	code, out = e.Do(Request{Method: "POST", Path: "/v1/auth/mfa/verify", IP: ip, Body: map[string]string{"challenge": ch, "code": totp}})
	require.Equal(e.T, 200, code, out)
	return out.(map[string]any)["access_token"].(string)
}

// Staff crea una cuenta con roles en la sede principal y devuelve su token.
func (e *Env) Staff(email string, roles ...access.Role) string {
	e.T.Helper()
	code, out := e.Do(Request{Method: "POST", Path: "/v1/users", Token: e.Admin,
		Body: map[string]string{"email": email, "full_name": "Persona de Prueba", "password": Password}})
	require.Equal(e.T, http.StatusCreated, code, out)
	id := out.(map[string]any)["id"].(string)
	for _, r := range roles {
		code, out = e.Do(Request{Method: "POST", Path: "/v1/users/" + id + "/roles", Token: e.Admin,
			Body: map[string]string{"role": string(r), "site_id": e.SiteID}})
		require.Equal(e.T, http.StatusCreated, code, out)
	}
	return e.Login(email)
}

// Actions devuelve las acciones de la bitácora en orden.
func (e *Env) Actions() []string {
	e.T.Helper()
	rows, err := e.Pool.Query(context.Background(), `SELECT action FROM audit.events ORDER BY seq`)
	require.NoError(e.T, err)
	defer rows.Close()
	var out []string
	for rows.Next() {
		var a string
		require.NoError(e.T, rows.Scan(&a))
		out = append(out, a)
	}
	return out
}

// UserID devuelve el id de una cuenta por su correo.
func (e *Env) UserID(email string) string {
	e.T.Helper()
	var id string
	require.NoError(e.T, e.Pool.QueryRow(context.Background(), `SELECT id FROM identity.users WHERE email = $1`, email).Scan(&id))
	return id
}

// Patient registra un paciente ficticio con el token de admisiones dado.
func (e *Env) Patient(admissions, document string) string {
	e.T.Helper()
	code, out := e.Do(Request{Method: "POST", Path: "/v1/patients", Token: admissions, Site: e.SiteID, Body: map[string]any{
		"document_type": "CC", "document_number": document, "first_name": "Paciente", "first_surname": "Ficticio",
		"birth_date": "1985-03-02", "sex": "F", "municipality_code": "05001"}})
	require.Equal(e.T, http.StatusCreated, code, out)
	return out.(map[string]any)["id"].(string)
}

// LastAction es la acción más reciente de la bitácora.
func (e *Env) LastAction() string {
	a := e.Actions()
	if len(a) == 0 {
		return ""
	}
	return a[len(a)-1]
}
