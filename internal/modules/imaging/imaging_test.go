package imaging_test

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
	adm, doctor, radiologist, other, tech string
	patient, encounter                    string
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
	w.radiologist = e.Staff("radiologo@clinica.example", access.Doctor)
	w.other = e.Staff("otro@clinica.example", access.Doctor)
	w.tech = e.Staff("tecnologo@clinica.example", access.ImagingTech)
	w.patient = e.Patient(w.adm, "1000000003")
	w.encounter = w.ok(t, "POST", "/v1/encounters", w.adm, map[string]string{"patient_id": w.patient, "scope": "emergency",
		"service": "Urgencias", "attending_id": e.UserID("medica@clinica.example")}, http.StatusCreated)["id"].(string)
	return w
}

func (w *world) order(t *testing.T, cups, priority string) string {
	t.Helper()
	return w.ok(t, "POST", "/v1/encounters/"+w.encounter+"/orders", w.doctor, map[string]any{"cups_code": cups, "quantity": 1,
		"priority": priority, "diagnosis_code": "R51X", "indication": "Trauma craneoencefálico leve"}, http.StatusCreated)["id"].(string)
}

func TestImagingFromOrderToSignedReport(t *testing.T) {
	w := setup(t)
	ct := w.order(t, "879111", "urgent")
	us := w.order(t, "881302", "routine")
	w.order(t, "902210", "routine") // un hemograma no es de imágenes

	code, _ := w.req("GET", "/v1/imaging/worklist", w.doctor, nil)
	assert.Equal(t, http.StatusForbidden, code)
	code, out := w.req("GET", "/v1/imaging/worklist", w.tech, nil)
	require.Equal(t, http.StatusOK, code, out)
	require.Len(t, out, 2)
	first := out.([]any)[0].(map[string]any)
	assert.Equal(t, ct, first["order_id"], "primero lo urgente")
	assert.Equal(t, "CT", first["modality"])

	code, _ = w.req("POST", "/v1/orders/"+ct+"/studies", w.tech, map[string]any{"study_uid": "1.2.840.113619.2.55.3"})
	assert.Equal(t, http.StatusBadRequest, code, "una tomografía registra la dosis")
	code, _ = w.req("POST", "/v1/orders/"+ct+"/studies", w.tech, map[string]any{"study_uid": "1.2.abc", "dose_mgy": 45.2})
	assert.Equal(t, http.StatusBadRequest, code)
	st := w.ok(t, "POST", "/v1/orders/"+ct+"/studies", w.tech, map[string]any{"study_uid": "1.2.840.113619.2.55.3", "dose_mgy": 45.2,
		"technique": "Cortes axiales de 5 mm sin contraste"}, http.StatusCreated)
	id := st["id"].(string)
	assert.Regexp(t, `^I\d{6}-0001$`, st["accession"])
	assert.Equal(t, "https://visor.example/viewer?StudyInstanceUIDs=1.2.840.113619.2.55.3", st["viewer_url"])
	code, _ = w.req("POST", "/v1/orders/"+ct+"/studies", w.tech, map[string]any{"dose_mgy": 1})
	assert.Equal(t, http.StatusConflict, code, "una orden, un estudio")
	code, _ = w.req("POST", "/v1/orders/"+us+"/studies", w.tech, map[string]any{"study_uid": "1.2.840.113619.2.55.3"})
	assert.Equal(t, http.StatusConflict, code, "el UID es único")
	w.ok(t, "POST", "/v1/orders/"+us+"/studies", w.tech, map[string]any{}, http.StatusCreated)

	// El radiólogo lo encuentra en su lista y lo lee para informarlo.
	code, out = w.req("GET", "/v1/imaging/reading-list", w.radiologist, nil)
	require.Equal(t, http.StatusOK, code, out)
	require.Len(t, out, 2)
	w.ok(t, "GET", "/v1/studies/"+id, w.radiologist, nil, http.StatusOK)
	assert.Equal(t, "imaging.read_for_report", w.LastAction())
	code, _ = w.req("POST", "/v1/studies/"+id+"/reports", w.tech, map[string]any{"findings": "Sin lesiones", "impression": "Normal"})
	assert.Equal(t, http.StatusForbidden, code, "el tecnólogo no informa")
	report := map[string]any{"findings": "No hay colecciones intra ni extraaxiales. Línea media centrada.", "impression": "Tomografía de cráneo normal"}
	st = w.ok(t, "POST", "/v1/studies/"+id+"/reports", w.radiologist, report, http.StatusCreated)
	assert.Len(t, st["reports"], 1)
	code, _ = w.req("POST", "/v1/studies/"+id+"/reports", w.radiologist, report)
	assert.Equal(t, http.StatusBadRequest, code, "una ampliación dice por qué")
	report["reason"] = "Se revisaron las ventanas óseas: sin fracturas"
	st = w.ok(t, "POST", "/v1/studies/"+id+"/reports", w.radiologist, report, http.StatusCreated)
	assert.EqualValues(t, 2, st["reports"].([]any)[0].(map[string]any)["version"])

	// Otro médico sin relación de cuidado no ve el estudio ya informado.
	code, _ = w.req("GET", "/v1/studies/"+id, w.other, nil)
	assert.Equal(t, http.StatusForbidden, code)
	assert.Equal(t, "imaging.read_denied", w.LastAction())
	code, out = w.req("GET", "/v1/patients/"+w.patient+"/imaging", w.doctor, nil)
	require.Equal(t, http.StatusOK, code, out)
	assert.Len(t, out, 2)

	_, err := w.Pool.Exec(context.Background(), `UPDATE imaging.reports SET impression = 'x'`)
	assert.Error(t, err, "un informe firmado no cambia")

	// Otra sede no ve nada.
	code, out = w.req("POST", "/v1/sites", w.Admin, map[string]string{"code": "SEDE-NORTE", "name": "Sede norte", "municipality_code": "05088"})
	require.Equal(t, http.StatusCreated, code, out)
	north := out.(map[string]any)["id"].(string)
	code, _ = w.req("POST", "/v1/users/"+w.UserID("tecnologo@clinica.example")+"/roles", w.Admin, map[string]string{"role": "imaging_technologist", "site_id": north})
	require.Equal(t, http.StatusCreated, code)
	code, _ = w.Do(testkit.Request{Method: "GET", Path: "/v1/studies/" + id, Token: w.tech, Site: north})
	assert.Equal(t, http.StatusNotFound, code)
	code, out = w.Do(testkit.Request{Method: "GET", Path: "/v1/imaging/worklist", Token: w.tech, Site: north})
	require.Equal(t, http.StatusOK, code)
	assert.Empty(t, out)
}
