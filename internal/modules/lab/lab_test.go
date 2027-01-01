package lab_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lfposadac/galeno/internal/modules/access"
	"github.com/lfposadac/galeno/internal/testkit"
)

type world struct {
	*testkit.Env
	adm, doctor, other, lab string
	patient, encounter      string
}

func (w *world) req(method, path, token string, body any) (int, any) {
	return w.Do(testkit.Request{Method: method, Path: path, Token: token, Site: w.SiteID, Body: body})
}

func (w *world) ok(t *testing.T, method, path, token string, body any, want int) map[string]any {
	t.Helper()
	code, out := w.req(method, path, token, body)
	require.Equal(t, want, code, out)
	m, _ := out.(map[string]any)
	return m
}

func setup(t *testing.T) *world {
	e := testkit.New(t)
	w := &world{Env: e}
	w.adm = e.Staff("admisiones@clinica.example", access.Admissions)
	w.doctor = e.Staff("medica@clinica.example", access.Doctor)
	w.other = e.Staff("otro@clinica.example", access.Doctor)
	w.lab = e.Staff("bacteriologa@clinica.example", access.LabScientist)
	w.patient = e.Patient(w.adm, "1000000003")
	w.encounter = w.ok(t, "POST", "/v1/encounters", w.adm, map[string]string{"patient_id": w.patient, "scope": "outpatient",
		"service": "Medicina general", "attending_id": e.UserID("medica@clinica.example")}, http.StatusCreated)["id"].(string)
	return w
}

func (w *world) order(t *testing.T, cups, priority string) string {
	t.Helper()
	return w.ok(t, "POST", "/v1/encounters/"+w.encounter+"/orders", w.doctor, map[string]any{"cups_code": cups, "quantity": 1,
		"priority": priority, "diagnosis_code": "R51X", "indication": "Estudio del paciente"}, http.StatusCreated)["id"].(string)
}

func TestLabFromOrderToValidatedResult(t *testing.T) {
	w := setup(t)
	routine := w.order(t, "902210", "routine")
	urgent := w.order(t, "903841", "urgent")
	w.order(t, "871121", "routine") // una radiografía no es de laboratorio

	code, _ := w.req("GET", "/v1/lab/worklist", w.doctor, nil)
	assert.Equal(t, http.StatusForbidden, code)
	code, out := w.req("GET", "/v1/lab/worklist", w.lab, nil)
	require.Equal(t, http.StatusOK, code, out)
	list := out.([]any)
	require.Len(t, list, 2, "solo exámenes de laboratorio")
	assert.Equal(t, urgent, list[0].(map[string]any)["order_id"], "primero lo urgente")
	assert.Equal(t, "Tubo tapa lila (EDTA)", list[1].(map[string]any)["container"])

	s := w.ok(t, "POST", "/v1/orders/"+routine+"/samples", w.lab, map[string]any{}, http.StatusCreated)
	sample := s["id"].(string)
	assert.Regexp(t, `^L\d{6}-0001$`, s["accession"])
	assert.Equal(t, "received", s["status"])
	code, _ = w.req("POST", "/v1/orders/"+routine+"/samples", w.lab, map[string]any{})
	assert.Equal(t, http.StatusConflict, code, "una muestra vigente por orden")
	params := s["test"].(map[string]any)["parameters"].([]any)
	hgb := params[0].(map[string]any)
	low := map[string]float64{"M": 13.5, "F": 12.0}[s["patient_sex"].(string)]
	assert.EqualValues(t, low, hgb["range"].(map[string]any)["low"], "rango del sexo y la edad del paciente")

	// Rechazo y nueva toma.
	code, _ = w.req("POST", "/v1/samples/"+sample+"/reject", w.lab, map[string]any{"reason": "corta"})
	assert.Equal(t, http.StatusBadRequest, code)
	w.ok(t, "POST", "/v1/samples/"+sample+"/reject", w.lab, map[string]any{"reason": "Muestra hemolizada, no procesable"}, http.StatusOK)
	s = w.ok(t, "POST", "/v1/orders/"+routine+"/samples", w.lab, map[string]any{}, http.StatusCreated)
	sample = s["id"].(string)
	assert.Regexp(t, `-0002$`, s["accession"])

	values := func(hgb, wbc string) map[string]any {
		return map[string]any{"values": []map[string]string{{"parameter": "HGB", "value": hgb}, {"parameter": "HCT", "value": "44"},
			{"parameter": "WBC", "value": wbc}, {"parameter": "PLT", "value": "250"}}}
	}
	code, _ = w.req("POST", "/v1/samples/"+sample+"/results", w.lab, map[string]any{"values": []map[string]string{{"parameter": "HGB", "value": "14"}}})
	assert.Equal(t, http.StatusBadRequest, code, "faltan valores")
	code, _ = w.req("POST", "/v1/samples/"+sample+"/results", w.lab, values("abc", "7"))
	assert.Equal(t, http.StatusBadRequest, code)
	s = w.ok(t, "POST", "/v1/samples/"+sample+"/results", w.lab, values("6,5", "12"), http.StatusCreated)
	assert.Equal(t, "preliminary", s["status"])
	r := s["results"].([]any)[0].(map[string]any)
	vals := r["values"].([]any)
	assert.Equal(t, "LL", vals[0].(map[string]any)["flag"], "6,5 g/dL es crítico")
	assert.Equal(t, "H", vals[2].(map[string]any)["flag"])
	assert.Equal(t, "N", vals[3].(map[string]any)["flag"])
	assert.Equal(t, true, r["critical"])

	// El médico aún no lo ve: no está validado.
	code, out = w.req("GET", "/v1/patients/"+w.patient+"/lab-results", w.doctor, nil)
	require.Equal(t, http.StatusOK, code, out)
	assert.Empty(t, out)

	code, _ = w.req("POST", "/v1/samples/"+sample+"/validate", w.lab, map[string]any{})
	assert.Equal(t, http.StatusBadRequest, code, "un crítico exige decir a quién se avisó")
	s = w.ok(t, "POST", "/v1/samples/"+sample+"/validate", w.lab, map[string]any{"critical_notified_to": "Dra. Restrepo, medicina general"}, http.StatusOK)
	assert.Equal(t, "validated", s["status"])
	assert.Contains(t, w.Actions(), "lab.critical")

	code, out = w.req("GET", "/v1/patients/"+w.patient+"/lab-results", w.doctor, nil)
	require.Equal(t, http.StatusOK, code, out)
	require.Len(t, out, 1)
	assert.EqualValues(t, 6.5, out.([]any)[0].(map[string]any)["result"].(map[string]any)["values"].([]any)[0].(map[string]any)["numeric_value"])
	code, _ = w.req("GET", "/v1/patients/"+w.patient+"/lab-results", w.other, nil)
	assert.Equal(t, http.StatusForbidden, code, "sin relación de cuidado")
	assert.Equal(t, "lab.read_denied", w.LastAction())

	// Corrección: versión nueva con motivo; el médico sigue viendo la validada.
	code, _ = w.req("POST", "/v1/samples/"+sample+"/results", w.lab, values("13,9", "12"))
	assert.Equal(t, http.StatusBadRequest, code, "una corrección dice por qué")
	fix := values("13,9", "12")
	fix["correction_reason"] = "Se repitió la medición: error de dilución"
	s = w.ok(t, "POST", "/v1/samples/"+sample+"/results", w.lab, fix, http.StatusCreated)
	assert.Len(t, s["results"], 2)
	_, out = w.req("GET", "/v1/patients/"+w.patient+"/lab-results", w.doctor, nil)
	assert.EqualValues(t, 1, out.([]any)[0].(map[string]any)["result"].(map[string]any)["version"])
	w.ok(t, "POST", "/v1/samples/"+sample+"/validate", w.lab, map[string]any{}, http.StatusOK)
	_, out = w.req("GET", "/v1/patients/"+w.patient+"/lab-results", w.doctor, nil)
	assert.EqualValues(t, 2, out.([]any)[0].(map[string]any)["result"].(map[string]any)["version"])

	_, err := w.Pool.Exec(context.Background(), `UPDATE lab.result_values SET numeric_value = 1`)
	assert.Error(t, err, "los valores no cambian")
	_, err = w.Pool.Exec(context.Background(), `UPDATE lab.results SET comment = 'x'`)
	assert.Error(t, err, "un resultado validado no cambia")

	// Con todo validado, la lista de pendientes ya no lo muestra.
	_, out = w.req("GET", "/v1/lab/worklist", w.lab, nil)
	assert.Len(t, out, 1)
}

func TestLabConsentAndSiteIsolation(t *testing.T) {
	w := setup(t)
	hiv := w.order(t, "906249", "routine")
	code, _ := w.req("POST", "/v1/orders/"+hiv+"/samples", w.lab, map[string]any{})
	assert.Equal(t, http.StatusBadRequest, code, "la prueba de VIH exige consentimiento")
	s := w.ok(t, "POST", "/v1/orders/"+hiv+"/samples", w.lab, map[string]any{"consent_by": "El paciente"}, http.StatusCreated)
	assert.Equal(t, "El paciente", s["consent_by"])
	assert.Equal(t, true, s["test"].(map[string]any)["notifiable"])
	code, _ = w.req("POST", "/v1/samples/"+s["id"].(string)+"/results", w.lab, map[string]any{"values": []map[string]string{{"parameter": "HIV", "value": "positivo"}}})
	assert.Equal(t, http.StatusBadRequest, code, "solo los valores de la lista")
	w.ok(t, "POST", "/v1/samples/"+s["id"].(string)+"/results", w.lab, map[string]any{"values": []map[string]string{{"parameter": "HIV", "value": "no reactivo"}}}, http.StatusCreated)

	code, out := w.req("POST", "/v1/sites", w.Admin, map[string]string{"code": "SEDE-NORTE", "name": "Sede norte", "municipality_code": "05088"})
	require.Equal(t, http.StatusCreated, code, out)
	north := out.(map[string]any)["id"].(string)
	code, _ = w.req("POST", "/v1/users/"+w.UserID("bacteriologa@clinica.example")+"/roles", w.Admin, map[string]string{"role": "lab_scientist", "site_id": north})
	require.Equal(t, http.StatusCreated, code)
	for _, r := range []testkit.Request{
		{Method: "GET", Path: "/v1/samples/" + s["id"].(string)},
		{Method: "POST", Path: "/v1/samples/" + s["id"].(string) + "/validate", Body: map[string]any{}},
		{Method: "POST", Path: "/v1/orders/" + hiv + "/samples", Body: map[string]any{"consent_by": "El paciente"}},
	} {
		r.Token, r.Site = w.lab, north
		code, _ := w.Do(r)
		assert.Equal(t, http.StatusNotFound, code, "desde otra sede no existe: %s", r.Path)
	}
	code, out = w.Do(testkit.Request{Method: "GET", Path: "/v1/lab/worklist", Token: w.lab, Site: north})
	require.Equal(t, http.StatusOK, code)
	assert.Empty(t, out)
}
