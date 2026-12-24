package patients_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lfposadac/galeno/internal/modules/access"
	"github.com/lfposadac/galeno/internal/testkit"
)

// Datos ficticios (AGENTS.md, regla 1).
func ana() map[string]any {
	return map[string]any{
		"document_type": "CC", "document_number": "1000000001",
		"first_name": "Ana", "middle_name": "María", "first_surname": "Pérez", "second_surname": "Gómez",
		"birth_date": "1990-05-17", "sex": "F", "municipality_code": "05001",
		"phone": "300 000 0001", "email": "Ana.Perez@correo.example",
	}
}

func register(t *testing.T, e *testkit.Env, token string, body map[string]any) map[string]any {
	t.Helper()
	code, out := e.Do(testkit.Request{Method: "POST", Path: "/v1/patients", Body: body, Token: token, Site: e.SiteID})
	require.Equal(t, http.StatusCreated, code, out)
	return out.(map[string]any)
}

func TestAdmissionsRegistersAndFindsPatients(t *testing.T) {
	e := testkit.New(t)
	adm := e.Staff("admisiones@clinica.example", access.Admissions)
	p := register(t, e, adm, ana())
	assert.Equal(t, "ana.perez@correo.example", p["email"], "el correo se guarda en minúsculas")
	assert.Equal(t, "170", p["country_code"], "Colombia por defecto")

	code, out := e.Do(testkit.Request{Method: "GET", Path: "/v1/patients?document_type=cc&document_number=1000000001", Token: adm, Site: e.SiteID})
	require.Equal(t, 200, code)
	require.Len(t, out, 1)
	assert.Equal(t, "Ana María Pérez Gómez", out.([]any)[0].(map[string]any)["full_name"])

	// Sin tildes ni mayúsculas, desde el comienzo del nombre.
	code, out = e.Do(testkit.Request{Method: "GET", Path: "/v1/patients?name=ANA%20MARIA%20PE", Token: adm, Site: e.SiteID})
	require.Equal(t, 200, code)
	assert.Len(t, out, 1)
	code, _ = e.Do(testkit.Request{Method: "GET", Path: "/v1/patients?name=an", Token: adm, Site: e.SiteID})
	assert.Equal(t, http.StatusBadRequest, code, "se piden al menos 3 letras")
	code, out = e.Do(testkit.Request{Method: "GET", Path: "/v1/patients?name=%25%25%25", Token: adm, Site: e.SiteID})
	require.Equal(t, 200, code)
	assert.Empty(t, out, "los comodines de LIKE no sirven para listar a todos")

	code, _ = e.Do(testkit.Request{Method: "POST", Path: "/v1/patients", Body: ana(), Token: adm, Site: e.SiteID})
	assert.Equal(t, http.StatusConflict, code, "un documento, un paciente")
}

func TestValidationFollowsRIPSRules(t *testing.T) {
	e := testkit.New(t)
	adm := e.Staff("admisiones@clinica.example", access.Admissions)
	cases := map[string]func(map[string]any){
		"tipo de documento inexistente": func(m map[string]any) { m["document_type"] = "XX" },
		"cédula con letras":             func(m map[string]any) { m["document_number"] = "10000A0001" },
		"número muy corto":              func(m map[string]any) { m["document_number"] = "123" },
		"sexo fuera de la tabla":        func(m map[string]any) { m["sex"] = "X" },
		"nacimiento en el futuro":       func(m map[string]any) { m["birth_date"] = "2999-01-01" },
		"fecha mal escrita":             func(m map[string]any) { m["birth_date"] = "17/05/1990" },
		"sin municipio en Colombia":     func(m map[string]any) { delete(m, "municipality_code") },
		"municipio que no es DIVIPOLA":  func(m map[string]any) { m["municipality_code"] = "Medellín" },
		"país que no es ISO numérico":   func(m map[string]any) { m["country_code"] = "CO" },
		"campo desconocido":             func(m map[string]any) { m["eps"] = "otra" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			body := ana()
			mutate(body)
			code, _ := e.Do(testkit.Request{Method: "POST", Path: "/v1/patients", Body: body, Token: adm, Site: e.SiteID})
			assert.Equal(t, http.StatusBadRequest, code)
		})
	}
	// Un pasaporte admite letras, y un residente en el exterior no necesita municipio.
	foreign := ana()
	foreign["document_type"], foreign["document_number"], foreign["country_code"] = "PA", "ab123456", "862"
	delete(foreign, "municipality_code")
	p := register(t, e, adm, foreign)
	assert.Equal(t, "AB123456", p["document_number"])
}

func TestEveryAccessIsAudited(t *testing.T) {
	e := testkit.New(t)
	adm := e.Staff("admisiones@clinica.example", access.Admissions)
	doctor := e.Staff("medica@clinica.example", access.Doctor)
	p := register(t, e, adm, ana())
	id := p["id"].(string)

	code, _ := e.Do(testkit.Request{Method: "GET", Path: "/v1/patients/" + id, Token: doctor, Site: e.SiteID})
	require.Equal(t, 200, code)
	var actor, patient, site string
	require.NoError(t, e.Pool.QueryRow(context.Background(), `SELECT actor_id::text, patient_id::text, site_id::text
		FROM audit.events WHERE action = 'patients.read'`).Scan(&actor, &patient, &site))
	assert.Equal(t, id, patient)
	assert.Equal(t, e.SiteID, site, "la lectura queda con la sede desde la que se hizo")

	e.Do(testkit.Request{Method: "GET", Path: "/v1/patients?name=ana", Token: doctor, Site: e.SiteID})
	assert.Equal(t, "patients.search", e.LastAction())
	var detail *string
	require.NoError(t, e.Pool.QueryRow(context.Background(), `SELECT resource_id FROM audit.events ORDER BY seq DESC LIMIT 1`).Scan(&detail))
	assert.Nil(t, detail, "el texto buscado no se guarda en la bitácora")
}

func TestUpdatesKeepThePreviousVersion(t *testing.T) {
	e := testkit.New(t)
	adm := e.Staff("admisiones@clinica.example", access.Admissions)
	p := register(t, e, adm, ana())
	id := p["id"].(string)

	body := ana()
	body["phone"] = "300 000 0002"
	code, out := e.Do(testkit.Request{Method: "PUT", Path: "/v1/patients/" + id, Body: body, Token: adm, Site: e.SiteID})
	require.Equal(t, 200, code, out)
	assert.Equal(t, "300 000 0002", out.(map[string]any)["phone"])

	var previousPhone string
	require.NoError(t, e.Pool.QueryRow(context.Background(), `SELECT previous->>'phone' FROM patients.history WHERE patient_id = $1`, id).Scan(&previousPhone))
	assert.Equal(t, "300 000 0001", previousPhone)
	assert.Equal(t, "patients.update", e.LastAction())
}

func TestConsentsKeepTheirHistory(t *testing.T) {
	e := testkit.New(t)
	adm := e.Staff("admisiones@clinica.example", access.Admissions)
	id := register(t, e, adm, ana())["id"].(string)
	path := "/v1/patients/" + id + "/consents"

	for _, granted := range []bool{true, false} {
		code, out := e.Do(testkit.Request{Method: "POST", Path: path, Body: map[string]any{"purpose": "contact", "granted": granted}, Token: adm, Site: e.SiteID})
		require.Equal(t, http.StatusCreated, code, out)
		e.Clock.Advance(1)
	}
	code, out := e.Do(testkit.Request{Method: "GET", Path: path, Token: adm, Site: e.SiteID})
	require.Equal(t, 200, code)
	require.Len(t, out, 1)
	assert.Equal(t, false, out.([]any)[0].(map[string]any)["granted"], "manda la decisión más reciente")
	var rows int
	require.NoError(t, e.Pool.QueryRow(context.Background(), `SELECT count(*) FROM patients.data_consents`).Scan(&rows))
	assert.Equal(t, 2, rows, "la revocación no borra la autorización anterior")

	code, _ = e.Do(testkit.Request{Method: "POST", Path: path, Body: map[string]any{"purpose": "marketing", "granted": true}, Token: adm, Site: e.SiteID})
	assert.Equal(t, http.StatusBadRequest, code)
}

func TestOnlyAuthorizedRolesAtTheirSite(t *testing.T) {
	e := testkit.New(t)
	adm := e.Staff("admisiones@clinica.example", access.Admissions)
	doctor := e.Staff("medica@clinica.example", access.Doctor)
	accountant := e.Staff("contador@clinica.example", access.Accounting)
	id := register(t, e, adm, ana())["id"].(string)

	code, _ := e.Do(testkit.Request{Method: "POST", Path: "/v1/patients", Body: ana(), Token: doctor, Site: e.SiteID})
	assert.Equal(t, http.StatusForbidden, code, "registrar pacientes es de admisiones")
	code, _ = e.Do(testkit.Request{Method: "GET", Path: "/v1/patients/" + id, Token: accountant, Site: e.SiteID})
	assert.Equal(t, http.StatusForbidden, code, "contabilidad no ve datos de pacientes")
	code, _ = e.Do(testkit.Request{Method: "GET", Path: "/v1/patients/" + id, Token: e.Admin, Site: e.SiteID})
	assert.Equal(t, http.StatusForbidden, code, "la administración del sistema tampoco")
	code, _ = e.Do(testkit.Request{Method: "GET", Path: "/v1/patients/" + id, Token: doctor})
	assert.Equal(t, http.StatusBadRequest, code, "sin sede no hay acceso")

	code, out := e.Do(testkit.Request{Method: "POST", Path: "/v1/sites", Token: e.Admin,
		Body: map[string]string{"code": "SEDE-NORTE", "name": "Sede norte", "municipality_code": "05088"}})
	require.Equal(t, http.StatusCreated, code)
	north := out.(map[string]any)["id"].(string)
	code, _ = e.Do(testkit.Request{Method: "GET", Path: "/v1/patients/" + id, Token: doctor, Site: north})
	assert.Equal(t, http.StatusForbidden, code, "su rol es de la sede principal")

	code, _ = e.Do(testkit.Request{Method: "GET", Path: "/v1/patients/6f1c1a52-0000-4000-8000-000000000099", Token: doctor, Site: e.SiteID})
	assert.Equal(t, http.StatusNotFound, code)
}
