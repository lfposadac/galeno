package records_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lfposadac/galeno/internal/testkit"
)

func epicrisis() map[string]any {
	return map[string]any{
		"kind": "epicrisis",
		"content": map[string]string{
			"reason": "Dolor de cabeza intenso", "current_illness": "Tres días de cefalea que no cede con analgesia oral",
			"history": "Hipertensión arterial", "review_of_systems": "Sin fiebre ni déficit neurológico",
			"physical_exam": "Alerta, sin signos meníngeos", "vital_signs": "PA 150/95, FC 88, FR 16, T 36,8, SatO2 96 %",
			"conduct": "Hospitalización, analgesia endovenosa y control de presión", "course": "Mejoría en 48 horas",
			"discharge_plan": "Control por medicina general en una semana",
		},
		"diagnoses": []map[string]string{{"code": "R51X", "role": "principal", "type": "confirmed_new"}},
		"discharge": map[string]any{"condition": "alive", "incapacity_days": 5},
	}
}

func TestEpicrisisClosesAnInpatientStay(t *testing.T) {
	w := setup(t)
	enc, _ := w.inpatient(t)
	w.encounter = enc
	adm := w.note(t, w.doctor, consultation())
	_, _ = w.post(w.doctor, "/v1/notes/"+adm["id"].(string)+"/sign", nil)

	// Sin epicrisis firmada la hospitalización no se cierra.
	code, out := w.post(w.doctor, "/v1/encounters/"+enc+"/close", nil)
	require.Equal(t, http.StatusConflict, code, out)

	// Solo la médica del equipo la escribe; enfermería no.
	code, _ = w.post(w.nurse, "/v1/encounters/"+enc+"/notes", epicrisis())
	assert.Equal(t, http.StatusForbidden, code)

	// Un borrador incompleto no se firma y tampoco deja cerrar.
	partial := epicrisis()
	delete(partial["content"].(map[string]string), "discharge_plan")
	delete(partial, "discharge")
	e := w.note(t, w.doctor, partial)
	id := e["id"].(string)
	code, out = w.post(w.doctor, "/v1/notes/"+id+"/sign", nil)
	require.Equal(t, http.StatusConflict, code)
	assert.Contains(t, out.(map[string]any)["detail"], "plan de manejo ambulatorio")
	assert.Contains(t, out.(map[string]any)["detail"], "condición al egreso")
	code, _ = w.post(w.doctor, "/v1/encounters/"+enc+"/close", nil)
	assert.Equal(t, http.StatusConflict, code)

	// Una sola epicrisis por atención.
	code, _ = w.post(w.doctor, "/v1/encounters/"+enc+"/notes", epicrisis())
	assert.Equal(t, http.StatusConflict, code)

	// Reglas de los datos de egreso y de las secciones.
	for _, bad := range []func(m map[string]any){
		func(m map[string]any) { m["discharge"] = map[string]any{"condition": "transferred"} },
		func(m map[string]any) { m["discharge"] = map[string]any{"condition": "dead", "incapacity_days": 3} },
		func(m map[string]any) { m["discharge"] = map[string]any{"condition": "alive", "incapacity_days": 0} },
		func(m map[string]any) { m["content"].(map[string]string)["nursing_note"] = "no va aquí" },
	} {
		body := epicrisis()
		delete(body, "kind")
		bad(body)
		code, _ = w.Do(testkit.Request{Method: "PUT", Path: "/v1/notes/" + id, Token: w.doctor, Site: w.SiteID, Body: body})
		assert.Equal(t, http.StatusBadRequest, code, body)
	}
	full := epicrisis()
	delete(full, "kind")
	code, out = w.Do(testkit.Request{Method: "PUT", Path: "/v1/notes/" + id, Token: w.doctor, Site: w.SiteID, Body: full})
	require.Equal(t, http.StatusOK, code, out)
	code, out = w.post(w.doctor, "/v1/notes/"+id+"/sign", nil)
	require.Equal(t, http.StatusOK, code, out)
	assert.Equal(t, map[string]any{"condition": "alive", "incapacity_days": float64(5)}, out.(map[string]any)["discharge"])

	_, err := w.Pool.Exec(context.Background(), `UPDATE records.discharges SET condition = 'dead', incapacity_days = NULL`)
	assert.ErrorContains(t, err, "no cambian")

	// El documento reúne ingreso, paciente y egreso.
	code, out = w.Do(testkit.Request{Method: "GET", Path: "/v1/encounters/" + enc + "/epicrisis", Token: w.nurse, Site: w.SiteID})
	require.Equal(t, http.StatusOK, code, out)
	doc := out.(map[string]any)
	assert.Equal(t, "inpatient", doc["scope"])
	assert.Equal(t, "R51X", doc["admission_diagnoses"].([]any)[0].(map[string]any)["code"])
	assert.Equal(t, id, doc["note"].(map[string]any)["id"])
	assert.NotEmpty(t, doc["patient"].(map[string]any)["document_number"])
	assert.NotNil(t, doc["author_rethus"])

	code, out = w.post(w.doctor, "/v1/encounters/"+enc+"/close", nil)
	require.Equal(t, http.StatusOK, code, out)

	// Después del egreso se corrige con una versión nueva que la reemplaza.
	fix := epicrisis()
	fix["discharge"] = map[string]any{"condition": "alive", "incapacity_days": 7}
	fix["reason"] = "La incapacidad acordada fue de siete días"
	delete(fix, "kind")
	code, out = w.post(w.doctor, "/v1/notes/"+id+"/amend", fix)
	require.Equal(t, http.StatusCreated, code, out)
	amended := out.(map[string]any)["id"].(string)
	code, out = w.post(w.doctor, "/v1/notes/"+amended+"/sign", nil)
	require.Equal(t, http.StatusOK, code, out)
	code, out = w.Do(testkit.Request{Method: "GET", Path: "/v1/encounters/" + enc + "/epicrisis", Token: w.doctor, Site: w.SiteID})
	require.Equal(t, http.StatusOK, code, out)
	assert.Equal(t, amended, out.(map[string]any)["note"].(map[string]any)["id"])
}

func TestEpicrisisRulesAndAccess(t *testing.T) {
	w := setup(t)
	// En consulta externa no hay epicrisis.
	code, _ := w.post(w.doctor, "/v1/encounters/"+w.encounter+"/notes", epicrisis())
	assert.Equal(t, http.StatusConflict, code)

	enc, _ := w.inpatient(t)
	w.encounter = enc
	code, _ = w.Do(testkit.Request{Method: "GET", Path: "/v1/encounters/" + enc + "/epicrisis", Token: w.doctor, Site: w.SiteID})
	assert.Equal(t, http.StatusNotFound, code, "aún no hay epicrisis firmada")
	id := w.note(t, w.doctor, epicrisis())["id"].(string)
	_, _ = w.post(w.doctor, "/v1/notes/"+id+"/sign", nil)

	// Un médico sin relación de cuidado no la lee, y la negación queda en la bitácora.
	code, _ = w.Do(testkit.Request{Method: "GET", Path: "/v1/encounters/" + enc + "/epicrisis", Token: w.other, Site: w.SiteID})
	assert.Equal(t, http.StatusForbidden, code)
	assert.Equal(t, "records.read_denied", w.LastAction())
}
