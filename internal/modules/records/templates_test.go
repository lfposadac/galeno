package records_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lfposadac/galeno/internal/testkit"
)

func generalNote(fields map[string]string) map[string]any {
	n := consultation()
	n["template"] = map[string]any{"code": "medicina-general", "version": 1}
	n["fields"] = fields
	return n
}

func vitals() map[string]string {
	return map[string]string{"weight_kg": "70", "height_cm": "175", "systolic_mmhg": "120", "diastolic_mmhg": "80",
		"heart_rate": "72", "tobacco": "No fuma", "temperature_c": "36,8"}
}

func TestTemplatesAreListedByKind(t *testing.T) {
	w := setup(t)
	code, out := w.Do(testkit.Request{Method: "GET", Path: "/v1/templates?kind=consultation", Token: w.doctor, Site: w.SiteID})
	require.Equal(t, http.StatusOK, code, out)
	var codes []string
	for _, x := range out.([]any) {
		codes = append(codes, x.(map[string]any)["code"].(string))
	}
	assert.ElementsMatch(t, []string{"ginecologia", "medicina-general", "pediatria"}, codes)
	code, out = w.Do(testkit.Request{Method: "GET", Path: "/v1/templates/pediatria/versions/1", Token: w.doctor, Site: w.SiteID})
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, "Pediatría", out.(map[string]any)["specialty"])
	code, _ = w.Do(testkit.Request{Method: "GET", Path: "/v1/templates/pediatria/versions/9", Token: w.doctor, Site: w.SiteID})
	assert.Equal(t, http.StatusNotFound, code)
}

func TestTemplateFieldsAreValidatedAndFormulasComputedByTheServer(t *testing.T) {
	w := setup(t)
	f := vitals()
	f["bmi"] = "10" // lo que mande el cliente en una fórmula se ignora: la calcula el servidor
	delete(f, "bmi")
	n := w.note(t, w.doctor, generalNote(f))
	fields := n["fields"].(map[string]any)
	assert.Equal(t, "22.9", fields["bmi"], "70 kg / 1,75 m²")
	assert.Equal(t, "93", fields["map_mmhg"], "(120 + 2 × 80) / 3")
	assert.Equal(t, "36.8", fields["temperature_c"], "la coma decimal se acepta")
	assert.Equal(t, map[string]any{"code": "medicina-general", "version": float64(1)}, n["template"])

	cases := map[string]func(map[string]string){
		"falta un obligatorio":   func(m map[string]string) { delete(m, "heart_rate") },
		"fuera de rango":         func(m map[string]string) { m["systolic_mmhg"] = "900" },
		"no es número":           func(m map[string]string) { m["weight_kg"] = "setenta" },
		"opción que no existe":   func(m map[string]string) { m["tobacco"] = "A veces" },
		"campo que no existe":    func(m map[string]string) { m["shoe_size"] = "42" },
		"fórmula enviada a mano": func(m map[string]string) { m["bmi"] = "10" },
	}
	for name, change := range cases {
		f := vitals()
		change(f)
		code, out := w.post(w.doctor, "/v1/encounters/"+w.encounter+"/notes", generalNote(f))
		if name == "fórmula enviada a mano" {
			require.Equal(t, http.StatusCreated, code, out)
			assert.Equal(t, "22.9", out.(map[string]any)["fields"].(map[string]any)["bmi"], "el valor del cliente no cuenta")
			continue
		}
		assert.Equal(t, http.StatusBadRequest, code, "%s: %v", name, out)
	}

	pedia := consultation()
	pedia["template"] = map[string]any{"code": "pediatria", "version": 1}
	pedia["fields"] = vitals()
	code, _ := w.post(w.doctor, "/v1/encounters/"+w.encounter+"/notes", pedia)
	assert.Equal(t, http.StatusBadRequest, code, "los campos se validan contra el modelo elegido")
	nursing := map[string]any{"kind": "nursing", "content": map[string]string{"nursing_note": "Paciente tranquila"},
		"template": map[string]any{"code": "medicina-general", "version": 1}, "fields": vitals()}
	code, _ = w.post(w.nurse, "/v1/encounters/"+w.encounter+"/notes", nursing)
	assert.Equal(t, http.StatusBadRequest, code, "el modelo es de consulta, no de enfermería")
}

func TestPublishedTemplateVersionsDoNotChange(t *testing.T) {
	w := setup(t)
	_, err := w.Pool.Exec(context.Background(), `UPDATE records.templates SET fields = '[{"key":"x","label":"X","type":"text"}]' WHERE code = 'pediatria'`)
	assert.ErrorContains(t, err, "no se modifica")
	_, err = w.Pool.Exec(context.Background(), `DELETE FROM records.templates WHERE code = 'pediatria'`)
	assert.ErrorContains(t, err, "no se modifica")

	n := w.note(t, w.doctor, generalNote(vitals()))
	_, err = w.Pool.Exec(context.Background(), `UPDATE records.templates SET active = false WHERE code = 'medicina-general'`)
	require.NoError(t, err, "una versión sí se puede retirar")
	code, _ := w.post(w.doctor, "/v1/encounters/"+w.encounter+"/notes", generalNote(vitals()))
	assert.Equal(t, http.StatusBadRequest, code, "una versión retirada no sirve para notas nuevas")
	code, out := w.Do(testkit.Request{Method: "GET", Path: "/v1/notes/" + n["id"].(string), Token: w.doctor, Site: w.SiteID})
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, "22.9", out.(map[string]any)["fields"].(map[string]any)["bmi"], "las notas viejas conservan su modelo y sus valores")
}
