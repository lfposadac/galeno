package coverage_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lfposadac/galeno/internal/modules/access"
	"github.com/lfposadac/galeno/internal/testkit"
)

type env struct {
	*testkit.Env
	billing, admissions string
}

func setup(t *testing.T) env {
	e := testkit.New(t)
	return env{Env: e,
		billing:    e.Staff("facturacion@clinica.example", access.Billing),
		admissions: e.Staff("admisiones@clinica.example", access.Admissions)}
}

// Pagadores ficticios: el código tiene la forma del de Supersalud, pero no es de nadie.
func (e env) payer(t *testing.T, code, name, kind string) string {
	t.Helper()
	code0, out := e.Do(testkit.Request{Method: "POST", Path: "/v1/payers", Token: e.billing, Site: e.SiteID,
		Body: map[string]any{"code": code, "name": name, "kind": kind}})
	require.Equal(t, http.StatusCreated, code0, out)
	return out.(map[string]any)["id"].(string)
}

func (e env) affiliate(patient string, body map[string]any) (int, any) {
	return e.Do(testkit.Request{Method: "POST", Path: "/v1/patients/" + patient + "/affiliations", Token: e.admissions, Site: e.SiteID, Body: body})
}

func TestTransferClosesThePreviousAffiliation(t *testing.T) {
	e := setup(t)
	andina := e.payer(t, "EPSX01", "EPS Andina (ficticia)", "eps")
	caribe := e.payer(t, "epsx02", "EPS Caribe (ficticia)", "eps")
	patient := e.Patient(e.admissions, "1000000101")

	code, out := e.affiliate(patient, map[string]any{"payer_id": andina, "user_type": "01", "valid_from": "2024-01-01"})
	require.Equal(t, http.StatusCreated, code, out)
	assert.Nil(t, out.(map[string]any)["valid_to"])
	assert.Equal(t, "Contributivo cotizante", out.(map[string]any)["user_type_name"])

	// Traslado: la afiliación anterior termina el día antes.
	code, out = e.affiliate(patient, map[string]any{"payer_id": caribe, "user_type": "04", "valid_from": "2025-03-01"})
	require.Equal(t, http.StatusCreated, code, out)
	assert.Equal(t, "EPSX02", out.(map[string]any)["payer"].(map[string]any)["code"], "el código se guarda en mayúsculas")

	code, out = e.Do(testkit.Request{Method: "GET", Path: "/v1/patients/" + patient + "/affiliations", Token: e.admissions, Site: e.SiteID})
	require.Equal(t, http.StatusOK, code)
	list := out.([]any)
	require.Len(t, list, 2)
	assert.Equal(t, "2025-03-01", list[0].(map[string]any)["valid_from"])
	assert.Equal(t, "2025-02-28", list[1].(map[string]any)["valid_to"])
	assert.Equal(t, "coverage.read", e.LastAction(), "leer la afiliación queda en la bitácora")

	// La facturación pregunta quién pagaba en una fecha.
	day := func(s string) time.Time { d, _ := time.Parse(time.DateOnly, s); return d }
	a, ok, err := e.Coverage.On(context.Background(), patient, day("2024-06-15"))
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, "EPSX01", a.Payer.Code)
	_, ok, err = e.Coverage.On(context.Background(), patient, day("2023-12-31"))
	require.NoError(t, err)
	assert.False(t, ok, "antes de la primera afiliación no hay pagador")

	// Una afiliación nueva no puede empezar antes de la última.
	code, _ = e.affiliate(patient, map[string]any{"payer_id": andina, "user_type": "01", "valid_from": "2025-03-01"})
	assert.Equal(t, http.StatusConflict, code)
}

func TestPayerRulesFollowTheUserType(t *testing.T) {
	e := setup(t)
	eps := e.payer(t, "EPSX01", "EPS Andina (ficticia)", "eps")
	patient := e.Patient(e.admissions, "1000000102")

	cases := map[string]map[string]any{
		"cotizante sin pagador":       {"user_type": "01", "valid_from": "2024-01-01"},
		"particular con pagador":      {"payer_id": eps, "user_type": "12", "valid_from": "2024-01-01"},
		"tipo fuera de la tabla":      {"payer_id": eps, "user_type": "99", "valid_from": "2024-01-01"},
		"tipo mal escrito":            {"payer_id": eps, "user_type": "1", "valid_from": "2024-01-01"},
		"pagador inexistente":         {"payer_id": "00000000-0000-4000-8000-000000000000", "user_type": "01", "valid_from": "2024-01-01"},
		"pagador que no es UUID":      {"payer_id": "EPSX01", "user_type": "01", "valid_from": "2024-01-01"},
		"antes del nacimiento":        {"payer_id": eps, "user_type": "01", "valid_from": "1899-12-31"},
		"fecha mal escrita":           {"payer_id": eps, "user_type": "01", "valid_from": "01/01/2024"},
		"más de un año hacia delante": {"payer_id": eps, "user_type": "01", "valid_from": "2999-01-01"},
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			code, _ := e.affiliate(patient, body)
			assert.Equal(t, http.StatusBadRequest, code)
		})
	}

	code, out := e.affiliate(patient, map[string]any{"user_type": "12", "valid_from": "2024-01-01"})
	require.Equal(t, http.StatusCreated, code, out)
	assert.Nil(t, out.(map[string]any)["payer"], "un particular no tiene pagador")

	// Un pagador inactivo no recibe afiliaciones nuevas.
	code, _ = e.Do(testkit.Request{Method: "PUT", Path: "/v1/payers/" + eps, Token: e.billing, Site: e.SiteID, Body: map[string]any{"active": false}})
	require.Equal(t, http.StatusOK, code)
	code, _ = e.affiliate(patient, map[string]any{"payer_id": eps, "user_type": "01", "valid_from": "2025-01-01"})
	assert.Equal(t, http.StatusBadRequest, code)
}

func TestPayerCatalog(t *testing.T) {
	e := setup(t)
	e.payer(t, "EPSX01", "EPS Andina (ficticia)", "eps")
	code, _ := e.Do(testkit.Request{Method: "POST", Path: "/v1/payers", Token: e.billing, Site: e.SiteID,
		Body: map[string]any{"code": "epsx01", "name": "Otra", "kind": "eps"}})
	assert.Equal(t, http.StatusConflict, code, "un código, un pagador")
	for name, body := range map[string]map[string]any{
		"código con espacios": {"code": "EPS 01", "name": "EPS Andina", "kind": "eps"},
		"tipo desconocido":    {"code": "EPSX03", "name": "EPS Andina", "kind": "bank"},
		"nombre corto":        {"code": "EPSX03", "name": "EP", "kind": "eps"},
	} {
		code, _ := e.Do(testkit.Request{Method: "POST", Path: "/v1/payers", Token: e.billing, Site: e.SiteID, Body: body})
		assert.Equal(t, http.StatusBadRequest, code, name)
	}
	code, out := e.Do(testkit.Request{Method: "GET", Path: "/v1/payers", Token: e.admissions, Site: e.SiteID})
	require.Equal(t, http.StatusOK, code)
	assert.Len(t, out, 1)
	code, out = e.Do(testkit.Request{Method: "GET", Path: "/v1/reference/user-types", Token: e.admissions, Site: e.SiteID})
	require.Equal(t, http.StatusOK, code)
	assert.Len(t, out, 13)
}

// Acceso indebido: cada rol hace solo lo suyo, y nada sale sin sede.
func TestOnlyTheRightRolesWrite(t *testing.T) {
	e := setup(t)
	eps := e.payer(t, "EPSX01", "EPS Andina (ficticia)", "eps")
	patient := e.Patient(e.admissions, "1000000103")
	nurse := e.Staff("enfermeria@clinica.example", access.Nurse)
	auditor := e.Staff("auditoria@clinica.example", access.InternalAudit)

	code, _ := e.Do(testkit.Request{Method: "POST", Path: "/v1/payers", Token: e.admissions, Site: e.SiteID,
		Body: map[string]any{"code": "EPSX09", "name": "EPS Norte (ficticia)", "kind": "eps"}})
	assert.Equal(t, http.StatusForbidden, code, "admisiones no crea pagadores")
	code, _ = e.Do(testkit.Request{Method: "PUT", Path: "/v1/payers/" + eps, Token: e.Admin, Site: e.SiteID, Body: map[string]any{"active": false}})
	assert.Equal(t, http.StatusForbidden, code, "la administración del sistema tampoco")

	body := map[string]any{"payer_id": eps, "user_type": "01", "valid_from": "2024-01-01"}
	code, _ = e.Do(testkit.Request{Method: "POST", Path: "/v1/patients/" + patient + "/affiliations", Token: nurse, Site: e.SiteID, Body: body})
	assert.Equal(t, http.StatusForbidden, code, "enfermería lee pero no afilia")
	code, _ = e.Do(testkit.Request{Method: "POST", Path: "/v1/patients/" + patient + "/affiliations", Token: e.billing, Site: e.SiteID, Body: body})
	assert.Equal(t, http.StatusForbidden, code, "facturación no afilia")
	code, _ = e.Do(testkit.Request{Method: "GET", Path: "/v1/patients/" + patient + "/affiliations", Token: auditor, Site: e.SiteID})
	assert.Equal(t, http.StatusForbidden, code, "auditoría interna no lee datos de pacientes")
	code, _ = e.Do(testkit.Request{Method: "GET", Path: "/v1/patients/" + patient + "/affiliations", Token: e.admissions})
	assert.NotEqual(t, http.StatusOK, code, "sin sede no hay acceso")

	code, _ = e.affiliate("00000000-0000-4000-8000-000000000000", body)
	assert.Equal(t, http.StatusNotFound, code, "otro paciente que no existe")
	code, _ = e.Do(testkit.Request{Method: "GET", Path: "/v1/patients/no-es-uuid/affiliations", Token: e.admissions, Site: e.SiteID})
	assert.Equal(t, http.StatusNotFound, code)
}
