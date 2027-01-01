package records_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lfposadac/galeno/internal/testkit"
)

func sofa() map[string]any {
	return map[string]any{"pao2_mmhg": 80, "fio2": 0.5, "respiratory_support": true, "platelets_k_ul": 90, "bilirubin_mg_dl": 2.5,
		"map_mmhg": 65, "norepinephrine_ug_kg_min": 0.08, "gcs": 13, "creatinine_mg_dl": 1.6, "urine_output_ml_day": 900}
}

func TestRiskScoresAreComputedByTheServer(t *testing.T) {
	w := setup(t)
	enc, _ := w.inpatient(t)
	path := "/v1/encounters/" + enc + "/assessments"
	now := w.Clock.Now()

	// El cliente manda valores; el servidor calcula. PaO2/FiO2 = 160 con soporte: 3.
	code, out := w.post(w.doctor, path, map[string]any{"scale": "sofa", "measured_at": now, "sofa": sofa(), "total": 0})
	require.Equal(t, http.StatusBadRequest, code, "el total no lo manda el cliente")
	code, out = w.post(w.doctor, path, map[string]any{"scale": "sofa", "measured_at": now, "sofa": sofa()})
	require.Equal(t, http.StatusCreated, code, out)
	a := out.(map[string]any)
	assert.Equal(t, "vincent-1996", a["version"])
	assert.Equal(t, map[string]any{"respiration": 3.0, "coagulation": 2.0, "liver": 2.0, "cardiovascular": 3.0, "cns": 1.0, "renal": 1.0}, a["components"])
	assert.EqualValues(t, 12, a["total"])
	assert.Equal(t, "records.assessment", w.LastAction())

	// APACHE II suma la edad del paciente en la fecha de la medición.
	apache := map[string]any{"temperature_c": 38.6, "map_mmhg": 65, "heart_rate": 115, "respiratory_rate": 26, "fio2": 0.4, "pao2_mmhg": 65,
		"arterial_ph": 7.3, "sodium_mmol_l": 134, "potassium_mmol_l": 3.3, "creatinine_mg_dl": 1.7, "acute_renal_failure": true,
		"hematocrit_pct": 28, "wbc_k_ul": 17, "gcs": 13, "chronic_health": "nonoperative"}
	code, out = w.post(w.doctor, path, map[string]any{"scale": "apache2", "measured_at": now, "apache2": apache})
	require.Equal(t, http.StatusCreated, code, out)
	c := out.(map[string]any)["components"].(map[string]any)
	// 1 + 2 + 2 + 1 + 1 + 2 + 0 + 1 + 4 + 2 + 1 + 2 = 19 fisiológicos, más 5 de salud crónica y la edad.
	aps := 0.0
	for k, v := range c {
		if k != "age" && k != "chronic_health" {
			aps += v.(float64)
		}
	}
	assert.EqualValues(t, 19, aps)
	assert.EqualValues(t, 5, c["chronic_health"])
	assert.EqualValues(t, 19+5+c["age"].(float64), out.(map[string]any)["total"])

	// Reglas: escala desconocida, valores fuera de rango, medición futura, valores de otra escala.
	for _, body := range []map[string]any{
		{"scale": "glasgow", "measured_at": now},
		{"scale": "sofa", "measured_at": now, "sofa": map[string]any{"pao2_mmhg": 80, "fio2": 0.1, "gcs": 15}},
		{"scale": "sofa", "measured_at": now.Add(2 * 60 * 60 * 1e9), "sofa": sofa()},
		{"scale": "sofa", "measured_at": now, "apache2": apache},
		{"scale": "apache2", "measured_at": now, "apache2": map[string]any{"temperature_c": 37, "fio2": 0.6, "pao2_mmhg": 90}},
	} {
		code, _ = w.post(w.doctor, path, body)
		assert.Equal(t, http.StatusBadRequest, code, body)
	}

	// Enfermería no registra escalas médicas; un médico fuera del equipo tampoco.
	code, _ = w.post(w.nurse, path, map[string]any{"scale": "sofa", "measured_at": now, "sofa": sofa()})
	assert.Equal(t, http.StatusForbidden, code)
	code, _ = w.post(w.other, path, map[string]any{"scale": "sofa", "measured_at": now, "sofa": sofa()})
	assert.Equal(t, http.StatusForbidden, code)

	// Corregir no borra: la nueva apunta a la anterior.
	fixed := sofa()
	fixed["gcs"] = 15
	code, out = w.post(w.doctor, path, map[string]any{"scale": "sofa", "measured_at": now, "sofa": fixed,
		"supersedes": a["id"], "correction_reason": "El Glasgow se tomó bajo sedación"})
	require.Equal(t, http.StatusCreated, code, out)
	assert.EqualValues(t, 11, out.(map[string]any)["total"])
	assert.Equal(t, "records.assessment_correct", w.LastAction())
	code, _ = w.post(w.doctor, path, map[string]any{"scale": "sofa", "measured_at": now, "sofa": fixed,
		"supersedes": a["id"], "correction_reason": "Segunda corrección de la misma"})
	assert.Equal(t, http.StatusConflict, code)

	_, err := w.Pool.Exec(context.Background(), `UPDATE records.assessments SET total = 0`)
	assert.ErrorContains(t, err, "no se modifica")

	// La enfermera del equipo las lee; un médico sin relación de cuidado no.
	code, out = w.Do(testkit.Request{Method: "GET", Path: path, Token: w.nurse, Site: w.SiteID})
	require.Equal(t, http.StatusOK, code, out)
	assert.Len(t, out.([]any), 3)
	code, _ = w.Do(testkit.Request{Method: "GET", Path: path, Token: w.other, Site: w.SiteID})
	assert.Equal(t, http.StatusForbidden, code)
	assert.Equal(t, "records.read_denied", w.LastAction())
}

func TestRiskScoresOnlyInEmergencyAndInpatient(t *testing.T) {
	w := setup(t)
	code, _ := w.post(w.doctor, "/v1/encounters/"+w.encounter+"/assessments", map[string]any{"scale": "sofa", "measured_at": w.Clock.Now(), "sofa": sofa()})
	assert.Equal(t, http.StatusConflict, code)
}
