package surgery_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lfposadac/galeno/internal/modules/access"
	"github.com/lfposadac/galeno/internal/testkit"
)

type world struct {
	*testkit.Env
	adm, surgeon, anesth, nurse, other, manager string
	encounter, room                             string
}

func (w *world) req(method, path, token string, body any) (int, any) {
	return w.Do(testkit.Request{Method: method, Path: path, Token: token, Site: w.SiteID, Body: body})
}

func setup(t *testing.T) *world {
	e := testkit.New(t)
	w := &world{Env: e}
	w.adm = e.Staff("admisiones@clinica.example", access.Admissions)
	w.surgeon = e.Staff("cirujano@clinica.example", access.Doctor)
	w.anesth = e.Staff("anestesia@clinica.example", access.Doctor)
	w.nurse = e.Staff("instrumentadora@clinica.example", access.Nurse)
	w.other = e.Staff("otro@clinica.example", access.Doctor)
	w.manager = e.Staff("gerencia@clinica.example", access.Management)
	patient := e.Patient(w.adm, "1000000009")
	code, out := w.req("POST", "/v1/encounters", w.adm, map[string]string{"patient_id": patient, "scope": "inpatient",
		"service": "Cirugía general", "attending_id": e.UserID("cirujano@clinica.example")})
	require.Equal(t, http.StatusCreated, code, out)
	w.encounter = out.(map[string]any)["id"].(string)
	code, out = w.req("POST", "/v1/surgery-rooms", w.adm, map[string]any{"code": "QX-1", "name": "Quirófano 1", "hours_per_day": 12})
	require.Equal(t, http.StatusCreated, code, out)
	w.room = out.(map[string]any)["id"].(string)
	return w
}

func (w *world) schedule(t *testing.T, start time.Time, minutes int) (int, map[string]any) {
	t.Helper()
	code, out := w.req("POST", "/v1/surgeries", w.adm, map[string]any{
		"encounter_id": w.encounter, "room_id": w.room, "priority": "elective", "scheduled_start": start, "duration_minutes": minutes,
		"pre_diagnosis": "K35.8", "procedures": []string{"472101"},
		"team": []map[string]string{
			{"user_id": w.UserID("cirujano@clinica.example"), "role": "surgeon"},
			{"user_id": w.UserID("anestesia@clinica.example"), "role": "anesthesiologist"},
			{"user_id": w.UserID("instrumentadora@clinica.example"), "role": "instrument"},
		},
	})
	m, _ := out.(map[string]any)
	return code, m
}

func TestSurgeryFromScheduleToDescription(t *testing.T) {
	w := setup(t)
	start := w.Clock.Now().Add(time.Hour)

	code, g := w.schedule(t, start, 90)
	require.Equal(t, http.StatusCreated, code, g)
	id := g["id"].(string)
	assert.Equal(t, "scheduled", g["status"])
	assert.Equal(t, "472101", g["procedures"].([]any)[0].(map[string]any)["code"])
	assert.Len(t, g["team"].([]any), 3)

	// La sala no se cruza, ni el cirujano está en dos cirugías a la vez.
	code, _ = w.schedule(t, start.Add(30*time.Minute), 60)
	assert.Equal(t, http.StatusConflict, code)

	// El equipo quirúrgico quedó en el equipo de la atención.
	code, out := w.req("GET", "/v1/encounters/"+w.encounter, w.anesth, nil)
	require.Equal(t, http.StatusOK, code, out)

	// Tablero del día y reglas de lectura.
	day := start.In(time.FixedZone("COT", -5*3600)).Format(time.DateOnly)
	code, out = w.req("GET", "/v1/surgeries?date="+day, w.nurse, nil)
	require.Equal(t, http.StatusOK, code, out)
	assert.Len(t, out.([]any), 1)
	code, _ = w.req("GET", "/v1/surgeries/"+id, w.other, nil)
	assert.Equal(t, http.StatusForbidden, code, "sin relación de cuidado")

	// Terminar exige entrar a sala; la anestesia, también.
	desc := map[string]any{"ended_at": start, "description": "Apendicectomía por laparoscopia con tres puertos sin incidentes",
		"findings": "Apéndice inflamado sin perforación", "specimens": 1, "specimens_note": "Apéndice cecal a patología",
		"post_diagnosis": "K358", "condition": "alive"}
	code, _ = w.req("POST", "/v1/surgeries/"+id+"/complete", w.surgeon, desc)
	assert.Equal(t, http.StatusConflict, code)
	code, _ = w.req("POST", "/v1/surgeries/"+id+"/start", w.other, nil)
	assert.Equal(t, http.StatusForbidden, code, "solo el equipo marca la entrada")
	code, out = w.req("POST", "/v1/surgeries/"+id+"/start", w.surgeon, nil)
	require.Equal(t, http.StatusOK, code, out)

	w.Clock.Advance(80 * time.Minute)
	w.surgeon, w.anesth = w.Login("cirujano@clinica.example"), w.Login("anestesia@clinica.example")
	w.nurse, w.manager, w.adm = w.Login("instrumentadora@clinica.example"), w.Login("gerencia@clinica.example"), w.Login("admisiones@clinica.example")
	now := w.Clock.Now()
	anes := map[string]any{"technique": "general", "asa_class": 2, "started_at": now.Add(-85 * time.Minute), "ended_at": now,
		"medications": "Propofol 150 mg IV; fentanilo 100 mcg IV; cefazolina 2 g IV", "condition": "alive"}
	code, _ = w.req("POST", "/v1/surgeries/"+id+"/anesthesia", w.surgeon, anes)
	assert.Equal(t, http.StatusForbidden, code, "la anestesia la registra el anestesiólogo")
	code, out = w.req("POST", "/v1/surgeries/"+id+"/anesthesia", w.anesth, anes)
	require.Equal(t, http.StatusCreated, code, out)
	code, _ = w.req("POST", "/v1/surgeries/"+id+"/anesthesia", w.anesth, anes)
	assert.Equal(t, http.StatusConflict, code, "para cambiarla se corrige")

	desc["ended_at"] = now
	for _, bad := range []map[string]any{
		{"specimens": 0},
		{"condition": "stable"},
		{"description": "corta"},
		{"ended_at": now.Add(time.Hour)},
	} {
		body := map[string]any{}
		for k, v := range desc {
			body[k] = v
		}
		for k, v := range bad {
			body[k] = v
		}
		code, _ = w.req("POST", "/v1/surgeries/"+id+"/complete", w.surgeon, body)
		assert.Equal(t, http.StatusBadRequest, code, bad)
	}
	code, _ = w.req("POST", "/v1/surgeries/"+id+"/complete", w.anesth, desc)
	assert.Equal(t, http.StatusForbidden, code, "la descripción la escribe el cirujano")
	code, out = w.req("POST", "/v1/surgeries/"+id+"/complete", w.surgeon, desc)
	require.Equal(t, http.StatusOK, code, out)
	assert.Equal(t, "completed", out.(map[string]any)["status"])

	// Detalle con descripción y anestesia; los registros no cambian.
	code, out = w.req("GET", "/v1/surgeries/"+id, w.nurse, nil)
	require.Equal(t, http.StatusOK, code, out)
	d := out.(map[string]any)
	first := d["description"].(map[string]any)["id"].(string)
	assert.Equal(t, "general", d["anesthesia"].(map[string]any)["technique"])
	_, err := w.Pool.Exec(context.Background(), `UPDATE surgery.descriptions SET findings = 'otro'`)
	assert.ErrorContains(t, err, "no se modifica")

	// Corrección de la descripción con motivo.
	fix := map[string]any{}
	for k, v := range desc {
		fix[k] = v
	}
	fix["findings"] = "Apéndice inflamado con plastrón localizado"
	fix["supersedes"], fix["correction_reason"] = first, "Se omitió el plastrón en los hallazgos"
	code, out = w.req("POST", "/v1/surgeries/"+id+"/description", w.surgeon, fix)
	require.Equal(t, http.StatusCreated, code, out)
	assert.Equal(t, first, out.(map[string]any)["supersedes"])
	code, _ = w.req("POST", "/v1/surgeries/"+id+"/description", w.surgeon, fix)
	assert.Equal(t, http.StatusConflict, code)

	// Indicadores: una sala, una cirugía cumplida de 80 minutos.
	code, out = w.req("GET", "/v1/reports/surgery?site_id="+w.SiteID+"&from="+day+"&to="+day, w.manager, nil)
	require.Equal(t, http.StatusOK, code, out)
	r := out.(map[string]any)
	room := r["rooms"].([]any)[0].(map[string]any)
	assert.EqualValues(t, 1, room["completed"])
	assert.InDelta(t, 80, room["used_minutes"], 5, "el reloj de prueba sigue corriendo")
	assert.EqualValues(t, 720, room["available_minutes"])
	assert.EqualValues(t, 1, r["surgeons"].([]any)[0].(map[string]any)["completed"])
	code, _ = w.req("GET", "/v1/reports/surgery?site_id="+w.SiteID+"&from="+day+"&to="+day, w.adm, nil)
	assert.Equal(t, http.StatusForbidden, code)
}

func TestSurgeryCancellation(t *testing.T) {
	w := setup(t)
	code, g := w.schedule(t, w.Clock.Now().Add(2*time.Hour), 60)
	require.Equal(t, http.StatusCreated, code, g)
	id := g["id"].(string)
	code, _ = w.req("POST", "/v1/surgeries/"+id+"/cancel", w.other, map[string]string{"reason": "El paciente no cumplió el ayuno"})
	assert.Equal(t, http.StatusForbidden, code, "cancela admisiones o el cirujano")
	code, _ = w.req("POST", "/v1/surgeries/"+id+"/cancel", w.surgeon, map[string]string{"reason": "corto"})
	assert.Equal(t, http.StatusBadRequest, code)
	code, out := w.req("POST", "/v1/surgeries/"+id+"/cancel", w.surgeon, map[string]string{"reason": "El paciente no cumplió el ayuno"})
	require.Equal(t, http.StatusOK, code, out)
	assert.Equal(t, "cancelled", out.(map[string]any)["status"])
	// Una cancelada libera la sala.
	code, _ = w.schedule(t, w.Clock.Now().Add(2*time.Hour), 60)
	assert.Equal(t, http.StatusCreated, code)
	code, _ = w.req("POST", "/v1/surgeries/"+id+"/start", w.surgeon, nil)
	assert.Equal(t, http.StatusConflict, code)
}
