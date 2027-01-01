package lab_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lfposadac/galeno/internal/testkit"
)

func (w *world) sampleFor(t *testing.T, cups string) map[string]any {
	t.Helper()
	o := w.order(t, cups, "routine")
	return w.ok(t, "POST", "/v1/orders/"+o+"/samples", w.lab, map[string]any{}, http.StatusCreated)
}

func TestCultureWithAntibiogram(t *testing.T) {
	w := setup(t)
	s := w.sampleFor(t, "901235")
	assert.Equal(t, "culture", s["test"].(map[string]any)["report_kind"])
	path := "/v1/samples/" + s["id"].(string) + "/results"
	growth := []map[string]string{{"parameter": "GROWTH", "value": "Crecimiento"}}

	code, _ := w.req("POST", path, w.lab, map[string]any{"values": growth})
	assert.Equal(t, http.StatusBadRequest, code, "con crecimiento hay que decir qué creció")
	code, _ = w.req("POST", path, w.lab, map[string]any{"values": []map[string]string{{"parameter": "GROWTH", "value": "Sin crecimiento"}},
		"isolates": []map[string]any{{"organism": "Escherichia coli", "count": "100000 UFC/mL"}}})
	assert.Equal(t, http.StatusBadRequest, code)
	iso := func(interp string) []map[string]any {
		return []map[string]any{{"organism": "Escherichia coli", "count": ">100.000 UFC/mL", "susceptibilities": []map[string]any{
			{"antibiotic": "cip", "interpretation": "R", "mic": 4}, {"antibiotic": "NIT", "interpretation": interp}}}}
	}
	code, _ = w.req("POST", path, w.lab, map[string]any{"values": growth, "isolates": iso("X")})
	assert.Equal(t, http.StatusBadRequest, code, "S, I o R")
	code, _ = w.req("POST", path, w.lab, map[string]any{"values": growth, "narrative": map[string]string{"macroscopic": "abc", "microscopic": "abc", "diagnosis": "abc"}, "isolates": iso("S")})
	assert.Equal(t, http.StatusBadRequest, code, "un cultivo no lleva descripción")

	out := w.ok(t, "POST", path, w.lab, map[string]any{"values": growth, "isolates": iso("S")}, http.StatusCreated)
	r := out["results"].([]any)[0].(map[string]any)
	isolates := r["isolates"].([]any)
	require.Len(t, isolates, 1)
	i := isolates[0].(map[string]any)
	assert.Equal(t, "Escherichia coli", i["organism"])
	sus := i["susceptibilities"].([]any)
	require.Len(t, sus, 2)
	assert.Equal(t, "Ciprofloxacina", sus[0].(map[string]any)["name"])
	assert.Equal(t, "R", sus[0].(map[string]any)["interpretation"])
	assert.EqualValues(t, 4, sus[0].(map[string]any)["mic"])
	assert.Nil(t, r["narrative"])

	_, ab := w.req("GET", "/v1/lab/antibiotics", w.lab, nil)
	assert.GreaterOrEqual(t, len(ab.([]any)), 5)
}

func TestPathologyNarrative(t *testing.T) {
	w := setup(t)
	s := w.sampleFor(t, "898101")
	path := "/v1/samples/" + s["id"].(string) + "/results"
	code, _ := w.req("POST", path, w.lab, map[string]any{"values": []any{}})
	assert.Equal(t, http.StatusBadRequest, code, "la descripción es obligatoria")
	n := map[string]string{"macroscopic": "Fragmento de tejido de 1 × 0,5 cm, pardo.", "microscopic": "Mucosa con inflamación crónica leve.",
		"diagnosis": "Gastritis crónica leve, sin displasia."}
	out := w.ok(t, "POST", path, w.lab, map[string]any{"values": []any{}, "narrative": n}, http.StatusCreated)
	got := out["results"].([]any)[0].(map[string]any)["narrative"].(map[string]any)
	assert.Equal(t, n["diagnosis"], got["diagnosis"])
	assert.Equal(t, n["macroscopic"], got["macroscopic"])
}

func TestHL7OrderAndResult(t *testing.T) {
	w := setup(t)
	s := w.sampleFor(t, "902210")
	id, acc := s["id"].(string), s["accession"].(string)

	resp := w.Raw(testkit.Request{Method: "GET", Path: "/v1/samples/" + id + "/hl7", Token: w.lab, Site: w.SiteID})
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	orm := resp.Body.String()
	assert.Contains(t, resp.Header().Get("Content-Type"), "hl7-v2")
	assert.True(t, strings.HasPrefix(orm, `MSH|^~\&|GALENO|`))
	assert.Contains(t, orm, "|ORM^O01^ORM_O01|")
	assert.Contains(t, orm, "\rORC|NW|"+s["order_id"].(string)+"|"+acc)
	assert.Contains(t, orm, "|902210^")
	assert.Equal(t, "lab.send_order", w.LastAction())
	code, _ := w.req("GET", "/v1/samples/"+id+"/hl7", w.doctor, nil)
	assert.Equal(t, http.StatusForbidden, code)

	oru := func(status, hgb string) string {
		return fmt.Sprintf("MSH|^~\\&|LIS|LAB|GALENO||20261231120000||ORU^R01|M%s|P|2.5.1\r"+
			"PID|1||1000000003\rOBR|1||%s|902210^Hemograma\r"+
			"OBX|1|NM|HGB^Hemoglobina||%s|g/dL|||||%s\rOBX|2|NM|HCT||41|%%|||||%s\r"+
			"OBX|3|NM|WBC||7.2||||||%s\rOBX|4|NM|PLT||250||||||%s\rNTE|1||Muestra procesada en el analizador 2\r", status, acc, hgb, status, status, status, status)
	}
	code, _ = w.req("POST", "/v1/lab/hl7", w.lab, map[string]string{"message": "hola"})
	assert.Equal(t, http.StatusBadRequest, code)
	code, _ = w.req("POST", "/v1/lab/hl7", w.lab, map[string]string{"message": strings.Replace(oru("F", "13.5"), acc, "L000000-0000", 1)})
	assert.Equal(t, http.StatusNotFound, code)

	out := w.ok(t, "POST", "/v1/lab/hl7", w.lab, map[string]string{"message": oru("F", "13.5")}, http.StatusCreated)
	assert.Contains(t, out["ack"], "MSA|AA|MF")
	smp := out["sample"].(map[string]any)
	assert.Equal(t, "preliminary", smp["status"], "entra preliminar: lo valida bacteriología")
	r := smp["results"].([]any)[0].(map[string]any)
	assert.Equal(t, "Muestra procesada en el analizador 2", r["comment"])
	assert.EqualValues(t, 13.5, r["values"].([]any)[0].(map[string]any)["numeric_value"])

	code, _ = w.req("POST", "/v1/lab/hl7", w.lab, map[string]string{"message": oru("F", "14.0")})
	assert.Equal(t, http.StatusConflict, code, "un segundo final no reemplaza el primero")
	out = w.ok(t, "POST", "/v1/lab/hl7", w.lab, map[string]string{"message": oru("C", "14.0")}, http.StatusCreated)
	r = out["sample"].(map[string]any)["results"].([]any)[0].(map[string]any)
	assert.EqualValues(t, 2, r["version"])
	assert.Contains(t, r["correction_reason"], "Corrección enviada por el LIS")

	cult := w.sampleFor(t, "901235")
	msg := strings.ReplaceAll(oru("F", "1"), acc, cult["accession"].(string))
	msg = strings.Replace(msg, "902210^Hemograma", "901235", 1)
	code, _ = w.req("POST", "/v1/lab/hl7", w.lab, map[string]string{"message": msg})
	assert.Equal(t, http.StatusBadRequest, code, "el cultivo se reporta en la consola")
}
