package records_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lfposadac/galeno/internal/modules/access"
	"github.com/lfposadac/galeno/internal/testkit"
)

func (w *world) withRethus(t *testing.T, email string) {
	t.Helper()
	hr := w.Staff("talento@clinica.example", access.HumanResources)
	code, out := w.Do(testkit.Request{Method: "PUT", Path: "/v1/practitioners/" + w.UserID(email), Token: hr,
		Body: map[string]any{"profession": "medicine", "rethus": "RM-12345", "specialty": "Medicina general"}})
	require.Equal(t, http.StatusOK, code, out)
}

func order() map[string]any {
	return map[string]any{"cups_code": "903841", "quantity": 1, "priority": "routine", "diagnosis_code": "e119",
		"indication": "Control de glucemia en paciente con diabetes"}
}

func prescription() map[string]any {
	return map[string]any{"diagnosis_code": "R51X", "valid_days": 30, "notes": "Volver si el dolor no cede en 72 horas",
		"items": []map[string]any{{"medication_code": "muestra-001", "route": "oral", "dose": "1 tableta",
			"frequency_hours": 8, "duration_days": 5, "total_units": 15, "indications": "Después de las comidas"}}}
}

func TestOrdersAndPrescriptionsAreSignedAndReadable(t *testing.T) {
	w := setup(t)
	w.withRethus(t, "medica@clinica.example")
	code, out := w.post(w.doctor, "/v1/encounters/"+w.encounter+"/orders", order())
	require.Equal(t, http.StatusCreated, code, out)
	o := out.(map[string]any)
	assert.Equal(t, "903841", o["procedure"].(map[string]any)["code"])
	assert.Equal(t, "muestra", o["procedure"].(map[string]any)["version"], "cada orden guarda la versión de la CUPS que usó")
	assert.Equal(t, "E119", o["diagnosis_code"])
	assert.Equal(t, "records.order", w.LastAction())

	code, out = w.post(w.adm, "/v1/patients/"+w.patient+"/affiliations", map[string]any{
		"user_type": "12", "valid_from": w.Clock.Now().Format("2006-01-02")})
	require.Equal(t, http.StatusCreated, code, out)
	code, out = w.post(w.doctor, "/v1/encounters/"+w.encounter+"/prescriptions", prescription())
	require.Equal(t, http.StatusCreated, code, out)
	p := out.(map[string]any)
	assert.Equal(t, "12", p["user_type"], "el tipo de usuario es el de su afiliación en la fecha de la fórmula")
	assert.Equal(t, "RM-12345", p["prescriber_rethus"], "lleva el registro profesional de quien firma")
	assert.NotEmpty(t, p["prescriber_name"])
	assert.NotEmpty(t, p["patient_name"])
	assert.Equal(t, "CC 1000000003", p["patient_document"])
	assert.NotEmpty(t, p["site_name"])
	assert.Regexp(t, `^\d{4}-\d{2}-\d{2}$`, p["valid_until"])
	item := p["items"].([]any)[0].(map[string]any)
	assert.Equal(t, "Acetaminofén", item["dci"], "con el nombre genérico (DCI)")
	assert.Equal(t, "500 mg", item["concentration"])
	assert.Equal(t, "Tableta", item["form"])
	assert.Equal(t, "quince", item["total_units_words"], "el total va también en letras")
	assert.Equal(t, "muestra", item["medication_version"])

	for _, path := range []string{"/orders", "/prescriptions"} {
		code, out = w.Do(testkit.Request{Method: "GET", Path: "/v1/patients/" + w.patient + path, Token: w.nurse, Site: w.SiteID})
		require.Equal(t, http.StatusOK, code, out)
		assert.Len(t, out, 1, path)
	}
}

func TestSignedOrdersCannotChangeInTheDatabase(t *testing.T) {
	w := setup(t)
	code, out := w.post(w.doctor, "/v1/encounters/"+w.encounter+"/orders", order())
	require.Equal(t, http.StatusCreated, code, out)
	id := out.(map[string]any)["id"].(string)
	_, err := w.Pool.Exec(context.Background(), `UPDATE records.orders SET quantity = 5 WHERE id = $1`, id)
	assert.ErrorContains(t, err, "no se modifica")
	_, err = w.Pool.Exec(context.Background(), `DELETE FROM records.orders WHERE id = $1`, id)
	assert.ErrorContains(t, err, "no se modifica")
}

func TestCancellingKeepsTheRecordAndTheReason(t *testing.T) {
	w := setup(t)
	code, out := w.post(w.doctor, "/v1/encounters/"+w.encounter+"/orders", order())
	require.Equal(t, http.StatusCreated, code, out)
	id := out.(map[string]any)["id"].(string)

	code, _ = w.post(w.doctor, "/v1/orders/"+id+"/cancel", map[string]string{"reason": "corto"})
	assert.Equal(t, http.StatusBadRequest, code, "el motivo es obligatorio")
	code, _ = w.post(w.other, "/v1/orders/"+id+"/cancel", map[string]string{"reason": "No la pedí yo pero la anulo"})
	assert.Equal(t, http.StatusForbidden, code, "solo quien la firmó la anula")
	code, _ = w.post(w.doctor, "/v1/orders/"+id+"/cancel", map[string]string{"reason": "Se ordenó por error, era otro examen"})
	require.Equal(t, http.StatusNoContent, code)
	code, _ = w.post(w.doctor, "/v1/orders/"+id+"/cancel", map[string]string{"reason": "Se ordenó por error, era otro examen"})
	assert.Equal(t, http.StatusConflict, code)

	code, out = w.Do(testkit.Request{Method: "GET", Path: "/v1/patients/" + w.patient + "/orders", Token: w.doctor, Site: w.SiteID})
	require.Equal(t, http.StatusOK, code)
	o := out.([]any)[0].(map[string]any)
	assert.Equal(t, "Se ordenó por error, era otro examen", o["cancellation"].(map[string]any)["reason"], "la orden sigue, marcada como anulada")
}

func TestOrdersAndPrescriptionsRejectAbuse(t *testing.T) {
	w := setup(t)
	path := "/v1/encounters/" + w.encounter
	code, _ := w.post(w.nurse, path+"/orders", order())
	assert.Equal(t, http.StatusForbidden, code, "enfermería no ordena procedimientos")
	code, _ = w.post(w.nurse, path+"/prescriptions", prescription())
	assert.Equal(t, http.StatusForbidden, code, "ni formula")
	code, _ = w.post(w.other, path+"/orders", order())
	assert.Equal(t, http.StatusForbidden, code, "otro médico fuera del equipo no ordena")
	code, out := w.post(w.doctor, path+"/prescriptions", prescription())
	assert.Equal(t, http.StatusConflict, code, "sin ReTHUS no se firma una fórmula: %v", out)

	bad := order()
	bad["cups_code"] = "999999"
	code, _ = w.post(w.doctor, path+"/orders", bad)
	assert.Equal(t, http.StatusBadRequest, code, "código fuera de la CUPS")
	bad = order()
	bad["diagnosis_code"] = "Z999"
	code, _ = w.post(w.doctor, path+"/orders", bad)
	assert.Equal(t, http.StatusBadRequest, code, "diagnóstico fuera de la CIE-10")

	w.withRethus(t, "medica@clinica.example")
	p := prescription()
	p["items"] = []map[string]any{{"medication_code": "NO-EXISTE", "route": "oral", "dose": "1", "frequency_hours": 8, "duration_days": 1, "total_units": 3}}
	code, _ = w.post(w.doctor, path+"/prescriptions", p)
	assert.Equal(t, http.StatusBadRequest, code)
	var n int
	require.NoError(t, w.Pool.QueryRow(context.Background(), `SELECT count(*) FROM records.prescriptions`).Scan(&n))
	assert.Zero(t, n, "una fórmula con un medicamento inválido no queda a medias")

	code, _ = w.Do(testkit.Request{Method: "GET", Path: "/v1/patients/" + w.patient + "/prescriptions", Token: w.other, Site: w.SiteID})
	assert.Equal(t, http.StatusForbidden, code, "sin relación de cuidado no se leen")
	assert.Equal(t, "records.read_denied", w.LastAction())
	code, _ = w.Do(testkit.Request{Method: "GET", Path: "/v1/patients/" + w.patient + "/orders", Token: w.adm, Site: w.SiteID})
	assert.Equal(t, http.StatusForbidden, code, "admisiones no ve órdenes clínicas")

	code, out = w.Do(testkit.Request{Method: "POST", Path: "/v1/sites", Token: w.Admin,
		Body: map[string]string{"code": "SEDE-NORTE", "name": "Sede norte", "municipality_code": "05088"}})
	require.Equal(t, http.StatusCreated, code)
	north := out.(map[string]any)["id"].(string)
	code, _ = w.Do(testkit.Request{Method: "POST", Path: "/v1/users/" + w.UserID("medica@clinica.example") + "/roles", Token: w.Admin,
		Body: map[string]string{"role": "doctor", "site_id": north}})
	require.Equal(t, http.StatusCreated, code)
	code, _ = w.Do(testkit.Request{Method: "POST", Path: path + "/orders", Token: w.doctor, Site: north, Body: order()})
	assert.Equal(t, http.StatusNotFound, code, "desde otra sede la atención no existe")
}

func TestNonUPCMedicationNeedsMIPRES(t *testing.T) {
	w := setup(t)
	w.withRethus(t, "medica@clinica.example")
	code, out := w.Do(testkit.Request{Method: "GET", Path: "/v1/reference/medications?q=medicamento", Token: w.doctor, Site: w.SiteID})
	require.Equal(t, http.StatusOK, code, out)
	require.Len(t, out, 1)
	assert.Equal(t, false, out.([]any)[0].(map[string]any)["upc_funded"])

	item := map[string]any{"medication_code": "MUESTRA-008", "route": "oral", "dose": "1 tableta", "frequency_hours": 24,
		"duration_days": 30, "total_units": 30}
	rx := func(it map[string]any) (int, any) {
		return w.post(w.doctor, "/v1/encounters/"+w.encounter+"/prescriptions", map[string]any{"diagnosis_code": "I10X", "valid_days": 30,
			"items": []map[string]any{it}})
	}
	code, _ = rx(item)
	assert.Equal(t, http.StatusBadRequest, code, "sin número MIPRES no se formula")
	item["mipres_number"] = "2026123"
	item["mipres_justification"] = "Falla terapéutica documentada con dos alternativas del plan de beneficios"
	code, _ = rx(item)
	assert.Equal(t, http.StatusBadRequest, code, "el número MIPRES tiene 20 dígitos")
	item["mipres_number"] = "20261231123456789012"
	code, out = rx(item)
	require.Equal(t, http.StatusCreated, code, out)
	line := out.(map[string]any)["items"].([]any)[0].(map[string]any)
	assert.Equal(t, "20261231123456789012", line["mipres_number"])

	funded := prescription()
	funded["items"].([]map[string]any)[0]["mipres_number"] = "20261231123456789012"
	funded["items"].([]map[string]any)[0]["mipres_justification"] = "No aplica pero se envía por error"
	code, _ = w.post(w.doctor, "/v1/encounters/"+w.encounter+"/prescriptions", funded)
	assert.Equal(t, http.StatusBadRequest, code, "lo financiado con la UPC no va por MIPRES")

	code, out = w.Do(testkit.Request{Method: "GET", Path: "/v1/reference/medications?q=", Token: w.doctor, Site: w.SiteID})
	require.Equal(t, http.StatusOK, code)
	assert.GreaterOrEqual(t, len(out.([]any)), 8, "sin texto, el listado completo")
}
