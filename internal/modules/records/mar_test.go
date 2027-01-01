package records_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lfposadac/galeno/internal/testkit"
)

// inpatient abre una hospitalización con la médica y la enfermera en el equipo
// y una fórmula de acetaminofén cada 8 horas por 2 días (6 dosis).
func (w *world) inpatient(t *testing.T) (encounter, rxID string) {
	t.Helper()
	w.withRethus(t, "medica@clinica.example")
	code, out := w.post(w.adm, "/v1/encounters", map[string]string{"patient_id": w.patient, "scope": "inpatient",
		"service": "Medicina interna", "attending_id": w.UserID("medica@clinica.example")})
	require.Equal(t, http.StatusCreated, code, out)
	encounter = out.(map[string]any)["id"].(string)
	code, _ = w.post(w.adm, "/v1/encounters/"+encounter+"/care-team", map[string]string{"user_id": w.UserID("enfermera@clinica.example"), "role": "nursing"})
	require.Equal(t, http.StatusNoContent, code)
	rx := prescription()
	rx["items"].([]map[string]any)[0]["duration_days"] = 2
	rx["items"].([]map[string]any)[0]["total_units"] = 6
	code, out = w.post(w.doctor, "/v1/encounters/"+encounter+"/prescriptions", rx)
	require.Equal(t, http.StatusCreated, code, out)
	return encounter, out.(map[string]any)["id"].(string)
}

func (w *world) kardex(t *testing.T, token, encounter string) []any {
	t.Helper()
	code, out := w.Do(testkit.Request{Method: "GET", Path: "/v1/encounters/" + encounter + "/kardex", Token: token, Site: w.SiteID})
	require.Equal(t, http.StatusOK, code, out)
	return out.([]any)
}

func states(item any) []string {
	var out []string
	for _, d := range item.(map[string]any)["doses"].([]any) {
		out = append(out, d.(map[string]any)["state"].(string))
	}
	return out
}

func TestKardexRecordsAndCorrectsDoses(t *testing.T) {
	w := setup(t)
	enc, rx := w.inpatient(t)
	path := "/v1/prescriptions/" + rx + "/items/1/administrations"

	// La primera dosis toca ahora; la siguiente, en 8 horas.
	k := w.kardex(t, w.nurse, enc)
	require.Len(t, k, 1)
	assert.EqualValues(t, 6, k[0].(map[string]any)["total_doses"])
	assert.Equal(t, []string{"due", "pending"}, states(k[0]))

	now := w.Clock.Now()
	given := map[string]any{"dose_number": 0, "status": "given", "given_at": now, "dose_given": "1 tableta"}
	// Solo enfermería del equipo; la médica no registra administración.
	code, _ := w.post(w.doctor, path, given)
	assert.Equal(t, http.StatusForbidden, code)
	code, out := w.post(w.nurse, path, given)
	require.Equal(t, http.StatusCreated, code, out)
	first := out.(map[string]any)
	assert.Equal(t, "records.administration", w.LastAction())
	code, _ = w.post(w.nurse, path, given)
	assert.Equal(t, http.StatusConflict, code, "una dosis se registra una vez")

	// Reglas: hora futura, sin dosis, motivo inválido, dosis fuera del tratamiento.
	for _, bad := range []map[string]any{
		{"dose_number": 1, "status": "given", "given_at": now.Add(time.Hour), "dose_given": "1 tableta"},
		{"dose_number": 1, "status": "given", "given_at": now},
		{"dose_number": 1, "status": "not_given", "reason": "forgot"},
		{"dose_number": 1, "status": "not_given", "reason": "other"},
		{"dose_number": 6, "status": "not_given", "reason": "refused"},
		{"dose_number": 0, "status": "not_given", "reason": "refused", "correction_reason": "corto"},
	} {
		code, _ = w.post(w.nurse, path, bad)
		assert.Equal(t, http.StatusBadRequest, code, bad)
	}
	// Antes de su hora una dosis solo se suspende por orden médica.
	code, _ = w.post(w.nurse, path, map[string]any{"dose_number": 1, "status": "not_given", "reason": "refused"})
	assert.Equal(t, http.StatusBadRequest, code)
	code, _ = w.post(w.nurse, path, map[string]any{"dose_number": 1, "status": "not_given", "reason": "held", "notes": "Suspendida por la médica tratante"})
	assert.Equal(t, http.StatusCreated, code)

	// Corregir no borra: la fila nueva apunta a la anterior.
	code, out = w.post(w.nurse, path, map[string]any{"dose_number": 0, "status": "not_given", "reason": "refused",
		"correction_reason": "Se registró por error: el paciente la rechazó"})
	require.Equal(t, http.StatusCreated, code, out)
	assert.Equal(t, first["id"], out.(map[string]any)["supersedes"])
	assert.Equal(t, "records.administration_correct", w.LastAction())
	k = w.kardex(t, w.doctor, enc)
	d0 := k[0].(map[string]any)["doses"].([]any)[0].(map[string]any)
	assert.Equal(t, "not_given", d0["state"])
	assert.EqualValues(t, 1, d0["corrections"])

	_, err := w.Pool.Exec(context.Background(), `UPDATE records.administrations SET status = 'given'`)
	assert.ErrorContains(t, err, "no se modifica")

	// Nueve horas después la dosis 1 ya quedó (suspendida) y la 2 está atrasada si nadie la registra.
	w.Clock.Advance(17 * time.Hour)
	w.nurse = w.Login("enfermera@clinica.example")
	k = w.kardex(t, w.nurse, enc)
	assert.Contains(t, states(k[0]), "overdue")
	late := map[string]any{"dose_number": 2, "status": "given", "given_at": w.Clock.Now(), "dose_given": "1 tableta"}
	code, _ = w.post(w.nurse, path, late)
	require.Equal(t, http.StatusCreated, code)
	k = w.kardex(t, w.nurse, enc)
	for _, d := range k[0].(map[string]any)["doses"].([]any) {
		if d.(map[string]any)["number"] == float64(2) {
			assert.Equal(t, "late", d.(map[string]any)["state"], "dada más de una hora después de la programada")
		}
	}
}

func TestKardexAccess(t *testing.T) {
	w := setup(t)
	enc, rx := w.inpatient(t)
	// Sin relación de cuidado no se lee, como la historia; consulta externa no tiene kárdex.
	code, _ := w.Do(testkit.Request{Method: "GET", Path: "/v1/encounters/" + enc + "/kardex", Token: w.other, Site: w.SiteID})
	assert.Equal(t, http.StatusForbidden, code)
	code, out := w.post(w.doctor, "/v1/encounters/"+w.encounter+"/prescriptions", prescription())
	require.Equal(t, http.StatusCreated, code, out)
	code, _ = w.post(w.nurse, "/v1/prescriptions/"+out.(map[string]any)["id"].(string)+"/items/1/administrations",
		map[string]any{"dose_number": 0, "status": "given", "given_at": w.Clock.Now(), "dose_given": "1 tableta"})
	assert.Equal(t, http.StatusConflict, code)
	// Una fórmula anulada sale del kárdex y no recibe registros.
	code, _ = w.post(w.doctor, "/v1/prescriptions/"+rx+"/cancel", map[string]string{"reason": "Cambio de analgésico por alergia"})
	require.Equal(t, http.StatusNoContent, code)
	assert.Empty(t, w.kardex(t, w.nurse, enc))
	code, _ = w.post(w.nurse, "/v1/prescriptions/"+rx+"/items/1/administrations",
		map[string]any{"dose_number": 0, "status": "given", "given_at": w.Clock.Now(), "dose_given": "1 tableta"})
	assert.Equal(t, http.StatusConflict, code)
	// Ni un ítem que no existe ni una línea inválida.
	code, _ = w.post(w.nurse, "/v1/prescriptions/"+rx+"/items/9/administrations", map[string]any{"dose_number": 0, "status": "given"})
	assert.Equal(t, http.StatusNotFound, code)
}
