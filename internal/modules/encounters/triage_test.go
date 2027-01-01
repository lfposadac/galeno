package encounters_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lfposadac/galeno/internal/modules/access"
	"github.com/lfposadac/galeno/internal/modules/encounters"
	"github.com/lfposadac/galeno/internal/testkit"
)

func (w *world) triage(t *testing.T, token, encounter string, body map[string]any) (int, any) {
	t.Helper()
	return w.Do(testkit.Request{Method: "POST", Path: "/v1/encounters/" + encounter + "/triage", Token: token, Site: w.SiteID, Body: body})
}

func (w *world) queue(t *testing.T, token string) []any {
	t.Helper()
	code, out := w.Do(testkit.Request{Method: "GET", Path: "/v1/emergency/queue", Token: token, Site: w.SiteID})
	require.Equal(t, http.StatusOK, code, out)
	return out.([]any)
}

func TestTriageClassifiesWaitsAndHandsOverToTheDoctor(t *testing.T) {
	w := setup(t)
	enc := w.open(t, "emergency")["id"].(string)

	// Sin clasificar, el paciente encabeza la sala de espera.
	q := w.queue(t, w.nurse)
	require.Len(t, q, 1)
	assert.Nil(t, q[0].(map[string]any)["level"])
	assert.Equal(t, encounters.NoCare, w.care(t, "enfermera@clinica.example"))

	code, out := w.triage(t, w.nurse, enc, map[string]any{"level": 2, "reason": "Dolor torácico opresivo de 40 minutos",
		"vitals": map[string]any{"heart_rate": 112, "systolic_mmhg": 150, "diastolic_mmhg": 95, "temperature_c": 36.84, "pain": 8}})
	require.Equal(t, http.StatusCreated, code, out)
	tr := out.(map[string]any)
	assert.EqualValues(t, 2, tr["level"])
	assert.EqualValues(t, 36.8, tr["vitals"].(map[string]any)["temperature_c"])
	assert.Equal(t, "encounters.triage", w.LastAction())
	// Quien clasifica queda con relación de cuidado, como parte del equipo.
	assert.Equal(t, encounters.CareTeam, w.care(t, "enfermera@clinica.example"))

	// Triage II: máximo 30 minutos (Res. 5596 de 2015, art. 5).
	w.Clock.Advance(31 * time.Minute)
	w.nurse, w.doctor = w.Login("enfermera@clinica.example"), w.Login("medica@clinica.example")
	row := w.queue(t, w.doctor)[0].(map[string]any)
	assert.EqualValues(t, 2, row["level"])
	assert.EqualValues(t, 30, row["target_minutes"])
	assert.Equal(t, true, row["overdue"])
	assert.NotContains(t, row, "reason", "el tablero no lleva el motivo: es historia clínica")

	// Reclasificación mientras espera: otro registro que apunta al anterior.
	code, out = w.triage(t, w.nurse, enc, map[string]any{"level": 1, "reason": "Paro respiratorio en sala de espera"})
	require.Equal(t, http.StatusCreated, code, out)
	assert.Equal(t, tr["id"], out.(map[string]any)["supersedes"])
	assert.Equal(t, "encounters.retriage", w.LastAction())

	code, hist := w.Do(testkit.Request{Method: "GET", Path: "/v1/encounters/" + enc + "/triage", Token: w.doctor, Site: w.SiteID})
	require.Equal(t, http.StatusOK, code, hist)
	require.Len(t, hist, 2)
	assert.EqualValues(t, 1, hist.([]any)[0].(map[string]any)["level"])

	// El médico inicia la consulta: sale de la sala de espera y ya no se reclasifica.
	code, out = w.Do(testkit.Request{Method: "POST", Path: "/v1/encounters/" + enc + "/attend", Token: w.doctor, Site: w.SiteID})
	require.Equal(t, http.StatusOK, code, out)
	assert.NotNil(t, out.(map[string]any)["attended_at"])
	assert.Empty(t, w.queue(t, w.nurse))
	code, _ = w.triage(t, w.nurse, enc, map[string]any{"level": 3, "reason": "Mejoría"})
	assert.Equal(t, http.StatusConflict, code)
	code, _ = w.Do(testkit.Request{Method: "POST", Path: "/v1/encounters/" + enc + "/attend", Token: w.doctor, Site: w.SiteID})
	assert.Equal(t, http.StatusConflict, code)
}

func TestTriageRejectsWrongInputScopeAndRoles(t *testing.T) {
	w := setup(t)
	enc := w.open(t, "emergency")["id"].(string)
	for _, body := range []map[string]any{
		{"level": 6, "reason": "Fiebre"},
		{"level": 0, "reason": "Fiebre"},
		{"level": 3, "reason": "x"},
		{"level": 3, "reason": "Fiebre", "vitals": map[string]any{"spo2": 120}},
		{"level": 3, "reason": "Fiebre", "vitals": map[string]any{"systolic_mmhg": 80, "diastolic_mmhg": 90}},
		{"level": 3, "reason": "Fiebre", "vitals": map[string]any{"temperature_c": 50}},
	} {
		code, out := w.triage(t, w.nurse, enc, body)
		assert.Equal(t, http.StatusBadRequest, code, "%v → %v", body, out)
	}
	// Admisiones no clasifica ni ve el tablero; un médico no atiende sin triage.
	code, _ := w.triage(t, w.adm, enc, map[string]any{"level": 3, "reason": "Fiebre"})
	assert.Equal(t, http.StatusForbidden, code)
	code, _ = w.Do(testkit.Request{Method: "GET", Path: "/v1/emergency/queue", Token: w.adm, Site: w.SiteID})
	assert.Equal(t, http.StatusForbidden, code)
	code, _ = w.Do(testkit.Request{Method: "POST", Path: "/v1/encounters/" + enc + "/attend", Token: w.doctor, Site: w.SiteID})
	assert.Equal(t, http.StatusConflict, code)

	// Una consulta externa no lleva triage.
	outpatient := w.open(t, "outpatient")["id"].(string)
	code, _ = w.triage(t, w.nurse, outpatient, map[string]any{"level": 3, "reason": "Fiebre"})
	assert.Equal(t, http.StatusConflict, code)

	// Sin relación de cuidado no se lee el triage, y el intento queda en la bitácora.
	code, _ = w.triage(t, w.nurse, enc, map[string]any{"level": 3, "reason": "Fiebre de tres días"})
	require.Equal(t, http.StatusCreated, code)
	code, _ = w.Do(testkit.Request{Method: "GET", Path: "/v1/encounters/" + enc + "/triage", Token: w.other, Site: w.SiteID})
	assert.Equal(t, http.StatusNotFound, code, "como el resto de la atención: para quien no la atiende, no existe")
}

func TestTriageStaysInItsSite(t *testing.T) {
	w := setup(t)
	enc := w.open(t, "emergency")["id"].(string)
	code, out := w.Do(testkit.Request{Method: "POST", Path: "/v1/sites", Token: w.Admin, Site: w.SiteID,
		Body: map[string]string{"code": "SEDE-2", "name": "Sede norte", "municipality_code": "05001"}})
	require.Equal(t, http.StatusCreated, code, out)
	other := out.(map[string]any)["id"].(string)
	nurse2 := w.Staff("enfermera.norte@clinica.example")
	code, out = w.Do(testkit.Request{Method: "POST", Path: "/v1/users/" + w.UserID("enfermera.norte@clinica.example") + "/roles",
		Token: w.Admin, Site: w.SiteID, Body: map[string]string{"site_id": other, "role": "nurse"}})
	require.Equal(t, http.StatusCreated, code, out)

	code, _ = w.Do(testkit.Request{Method: "POST", Path: "/v1/encounters/" + enc + "/triage", Token: nurse2, Site: other,
		Body: map[string]any{"level": 3, "reason": "Fiebre"}})
	assert.Equal(t, http.StatusNotFound, code, "la atención es de otra sede")
	code, q := w.Do(testkit.Request{Method: "GET", Path: "/v1/emergency/queue", Token: nurse2, Site: other})
	require.Equal(t, http.StatusOK, code)
	assert.Empty(t, q)
}

func TestTriageTargetsAndTimes(t *testing.T) {
	w := setup(t)
	w.Staff("gerencia@clinica.example", access.Management)
	code, out := w.Do(testkit.Request{Method: "GET", Path: "/v1/emergency/targets", Token: w.nurse, Site: w.SiteID})
	require.Equal(t, http.StatusOK, code)
	assert.Nil(t, out.(map[string]any)["level3_minutes"], "sin fijar hasta que la sede los defina")

	set := func(a, b, c int) int {
		code, _ := w.Do(testkit.Request{Method: "PUT", Path: "/v1/sites/" + w.SiteID + "/triage-targets", Token: w.Admin,
			Body: map[string]any{"level3_minutes": a, "level4_minutes": b, "level5_minutes": c}})
		return code
	}
	assert.Equal(t, http.StatusBadRequest, set(120, 60, 240), "a menor riesgo, más espera")
	assert.Equal(t, http.StatusBadRequest, set(0, 60, 240))
	assert.Equal(t, http.StatusOK, set(60, 120, 240))
	code, _ = w.Do(testkit.Request{Method: "PUT", Path: "/v1/sites/" + w.SiteID + "/triage-targets", Token: w.nurse, Site: w.SiteID,
		Body: map[string]any{"level3_minutes": 1, "level4_minutes": 2, "level5_minutes": 3}})
	assert.Equal(t, http.StatusForbidden, code)
	code, out = w.Do(testkit.Request{Method: "GET", Path: "/v1/sites/" + w.SiteID + "/triage-targets", Token: w.Admin})
	require.Equal(t, http.StatusOK, code)
	assert.EqualValues(t, 120, out.(map[string]any)["level4_minutes"])
	code, _ = w.Do(testkit.Request{Method: "GET", Path: "/v1/sites/00000000-0000-4000-8000-000000000000/triage-targets", Token: w.Admin})
	assert.Equal(t, http.StatusNotFound, code)
	code, _ = w.Do(testkit.Request{Method: "PUT", Path: "/v1/sites/00000000-0000-4000-8000-000000000000/triage-targets", Token: w.Admin,
		Body: map[string]any{"level3_minutes": 1, "level4_minutes": 2, "level5_minutes": 3}})
	assert.Equal(t, http.StatusNotFound, code)

	// Un III atendido a tiempo y otro tarde: la mitad dentro del tiempo de la sede.
	for _, wait := range []time.Duration{40 * time.Minute, 90 * time.Minute} {
		// El access token dura poco: cada paso entra de nuevo tras mover el reloj.
		w.adm = w.Login("admisiones@clinica.example")
		enc := w.open(t, "emergency")["id"].(string)
		w.Clock.Advance(10 * time.Minute)
		code, msg := w.triage(t, w.Login("enfermera@clinica.example"), enc, map[string]any{"level": 3, "reason": "Dolor abdominal"})
		require.Equal(t, http.StatusCreated, code, msg)
		w.Clock.Advance(wait)
		code, _ = w.Do(testkit.Request{Method: "POST", Path: "/v1/encounters/" + enc + "/attend", Token: w.Login("medica@clinica.example"), Site: w.SiteID})
		require.Equal(t, http.StatusOK, code)
	}
	// Desde el día anterior: cerca de la medianoche de Colombia las atenciones quedan en dos días.
	cot := w.Clock.Now().In(time.FixedZone("COT", -5*3600))
	day, prev := cot.Format(time.DateOnly), cot.AddDate(0, 0, -1).Format(time.DateOnly)
	path := "/v1/emergency/times?site_id=" + w.SiteID + "&from=" + prev + "&to=" + day
	code, out = w.Do(testkit.Request{Method: "GET", Path: path, Token: w.Login("gerencia@clinica.example")})
	require.Equal(t, http.StatusOK, code, out)
	l3 := out.([]any)[2].(map[string]any)
	assert.EqualValues(t, 2, l3["count"])
	assert.EqualValues(t, 10, l3["arrival_to_triage_minutes"])
	assert.EqualValues(t, 65, l3["triage_to_attention_minutes"])
	assert.EqualValues(t, 0.5, l3["within_target"])
	code, _ = w.Do(testkit.Request{Method: "GET", Path: path, Token: w.Login("enfermera@clinica.example")})
	assert.Equal(t, http.StatusForbidden, code, "los tiempos agregados son de gerencia")
}

func TestASignedTriageCannotBeChanged(t *testing.T) {
	w := setup(t)
	enc := w.open(t, "emergency")["id"].(string)
	code, out := w.triage(t, w.nurse, enc, map[string]any{"level": 4, "reason": "Esguince de tobillo"})
	require.Equal(t, http.StatusCreated, code)
	_, err := w.Pool.Exec(t.Context(), `UPDATE encounters.triage SET level = 5 WHERE id = $1`, out.(map[string]any)["id"])
	assert.ErrorContains(t, err, "no se cambia")
}
