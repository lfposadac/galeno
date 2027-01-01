package inpatient_test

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
	adm, doctor, nurse string
	doctorID           string
	patient            string
}

func setup(t *testing.T) *world {
	e := testkit.New(t)
	w := &world{Env: e}
	w.adm = e.Staff("admisiones@clinica.example", access.Admissions)
	w.doctor = e.Staff("medica@clinica.example", access.Doctor)
	w.nurse = e.Staff("enfermera@clinica.example", access.Nurse)
	w.doctorID = e.UserID("medica@clinica.example")
	w.patient = e.Patient(w.adm, "1000000002")
	return w
}

func (w *world) req(t *testing.T, method, path, token string, body any) (int, any) {
	t.Helper()
	return w.Do(testkit.Request{Method: method, Path: path, Token: token, Site: w.SiteID, Body: body})
}

// epicrisis escribe y firma la epicrisis, sin la cual no se cierra una hospitalización.
func (w *world) epicrisis(t *testing.T, encounter string) {
	t.Helper()
	code, out := w.req(t, "POST", "/v1/encounters/"+encounter+"/notes", w.doctor, map[string]any{
		"kind": "epicrisis",
		"content": map[string]string{"reason": "Cefalea", "current_illness": "Tres días", "history": "Ninguno", "review_of_systems": "Negativa",
			"physical_exam": "Normal", "vital_signs": "Normales", "conduct": "Observación", "discharge_plan": "Control en una semana"},
		"diagnoses": []map[string]string{{"code": "R51X", "role": "principal", "type": "confirmed_new"}},
		"discharge": map[string]any{"condition": "alive"},
	})
	require.Equal(t, http.StatusCreated, code, out)
	code, out = w.req(t, "POST", "/v1/notes/"+out.(map[string]any)["id"].(string)+"/sign", w.doctor, nil)
	require.Equal(t, http.StatusOK, code, out)
}

func (w *world) create(t *testing.T, path string, body any) string {
	t.Helper()
	code, out := w.req(t, "POST", path, w.adm, body)
	require.Equal(t, http.StatusCreated, code, out)
	return out.(map[string]any)["id"].(string)
}

func (w *world) open(t *testing.T, patient, scope string) string {
	t.Helper()
	return w.create(t, "/v1/encounters", map[string]string{"patient_id": patient, "scope": scope, "service": "Medicina interna",
		"attending_id": w.doctorID})
}

func (w *world) beds(t *testing.T, token string) map[string]map[string]any {
	t.Helper()
	code, out := w.req(t, "GET", "/v1/beds", token, nil)
	require.Equal(t, http.StatusOK, code, out)
	by := map[string]map[string]any{}
	for _, b := range out.([]any) {
		m := b.(map[string]any)
		by[m["code"].(string)] = m
	}
	return by
}

func (w *world) census(t *testing.T, day string) map[string]any {
	t.Helper()
	code, out := w.req(t, "GET", "/v1/reports/census?date="+day, w.adm, nil)
	require.Equal(t, http.StatusOK, code, out)
	require.Len(t, out, 1)
	return out.([]any)[0].(map[string]any)
}

func TestBedsAssignTransferDischargeAndCensus(t *testing.T) {
	w := setup(t)
	// Todo el caso cabe en un día de Colombia: si es tarde, empieza mañana temprano.
	bogota := time.FixedZone("COT", -5*3600)
	if now := w.Clock.Now().In(bogota); now.Hour() >= 18 {
		next := time.Date(now.Year(), now.Month(), now.Day()+1, 6, 0, 0, 0, bogota)
		w.Clock.Advance(next.Sub(now))
		w.adm, w.doctor, w.nurse = w.Login("admisiones@clinica.example"), w.Login("medica@clinica.example"), w.Login("enfermera@clinica.example")
	}
	floor := w.create(t, "/v1/wards", map[string]string{"code": "PISO-3", "name": "Hospitalización adultos piso 3",
		"care_type": "adult", "complexity": "medium"})
	a := w.create(t, "/v1/beds", map[string]any{"ward_id": floor, "code": "301-a", "room": "301"})
	b := w.create(t, "/v1/beds", map[string]any{"ward_id": floor, "code": "301-B", "room": "301"})
	assert.Equal(t, "available", w.beds(t, w.nurse)["301-A"]["state"], "el código queda en mayúsculas")

	enc := w.open(t, w.patient, "inpatient")
	code, out := w.req(t, "PUT", "/v1/encounters/"+enc+"/bed", w.adm, map[string]any{"bed_id": a})
	require.Equal(t, http.StatusOK, code, out)
	assert.Equal(t, "inpatient.bed_assign", w.LastAction())
	bed := w.beds(t, w.doctor)["301-A"]
	assert.Equal(t, "occupied", bed["state"])
	occupant := bed["occupant"].(map[string]any)
	assert.Equal(t, enc, occupant["encounter_id"])
	assert.Equal(t, "Paciente Ficticio", occupant["full_name"])
	assert.Equal(t, "inpatient.bed_map", w.LastAction(), "el mapa muestra nombres: queda en la bitácora")

	// Una cama ocupada no cambia de estado ni recibe a otro paciente.
	code, _ = w.req(t, "POST", "/v1/beds/"+a+"/state", w.adm, map[string]string{"state": "maintenance"})
	assert.Equal(t, http.StatusConflict, code)
	other := w.Patient(w.adm, "1000000003")
	enc2 := w.open(t, other, "inpatient")
	code, _ = w.req(t, "PUT", "/v1/encounters/"+enc2+"/bed", w.adm, map[string]any{"bed_id": a})
	assert.Equal(t, http.StatusConflict, code)

	// Traslado: pide motivo, cierra la estancia y deja la cama anterior en desinfección.
	w.Clock.Advance(3 * time.Hour)
	w.adm, w.doctor, w.nurse = w.Login("admisiones@clinica.example"), w.Login("medica@clinica.example"), w.Login("enfermera@clinica.example")
	code, _ = w.req(t, "PUT", "/v1/encounters/"+enc+"/bed", w.adm, map[string]any{"bed_id": b})
	assert.Equal(t, http.StatusBadRequest, code, "sin motivo no hay traslado")
	code, _ = w.req(t, "PUT", "/v1/encounters/"+enc+"/bed", w.adm, map[string]any{"bed_id": a, "reason": "Cambio"})
	assert.Equal(t, http.StatusConflict, code, "ya está en esa cama")
	code, out = w.req(t, "PUT", "/v1/encounters/"+enc+"/bed", w.adm, map[string]any{"bed_id": b, "reason": "Aislamiento por contacto"})
	require.Equal(t, http.StatusOK, code, out)
	stays := out.([]any)
	require.Len(t, stays, 2)
	assert.Equal(t, "301-B", stays[0].(map[string]any)["bed_code"])
	assert.Equal(t, "Aislamiento por contacto", stays[0].(map[string]any)["transfer_reason"])
	assert.Equal(t, "transfer", stays[1].(map[string]any)["end_reason"])
	assert.Equal(t, "inpatient.transfer", w.LastAction())
	assert.Equal(t, "cleaning", w.beds(t, w.adm)["301-A"]["state"])

	// En desinfección no se asigna; lista, sí.
	code, _ = w.req(t, "PUT", "/v1/encounters/"+enc2+"/bed", w.adm, map[string]any{"bed_id": a})
	assert.Equal(t, http.StatusConflict, code)
	code, out = w.req(t, "POST", "/v1/beds/"+a+"/state", w.adm, map[string]string{"state": "available", "note": "Desinfección terminal"})
	require.Equal(t, http.StatusOK, code, out)
	code, _ = w.req(t, "POST", "/v1/beds/"+a+"/state", w.adm, map[string]string{"state": "available"})
	assert.Equal(t, http.StatusConflict, code, "ya está disponible")
	code, out = w.req(t, "PUT", "/v1/encounters/"+enc2+"/bed", w.adm, map[string]any{"bed_id": a, "reason": "se ignora en la primera cama"})
	require.Equal(t, http.StatusOK, code, out)
	assert.Nil(t, out.([]any)[0].(map[string]any)["transfer_reason"])

	// Egreso: cerrar la atención cierra la estancia y la cama queda en desinfección.
	w.epicrisis(t, enc)
	code, out = w.req(t, "POST", "/v1/encounters/"+enc+"/close", w.doctor, nil)
	require.Equal(t, http.StatusOK, code, out)
	assert.Equal(t, "cleaning", w.beds(t, w.adm)["301-B"]["state"])
	code, out = w.req(t, "GET", "/v1/encounters/"+enc+"/stays", w.doctor, nil)
	require.Equal(t, http.StatusOK, code, out)
	assert.Equal(t, "discharge", out.([]any)[0].(map[string]any)["end_reason"])

	day := w.Clock.Now().In(bogota).Format(time.DateOnly)
	c := w.census(t, day)
	assert.EqualValues(t, 2, c["beds"])
	assert.EqualValues(t, 2, c["admissions"])
	assert.EqualValues(t, 1, c["transfers_in"])
	assert.EqualValues(t, 1, c["transfers_out"])
	assert.EqualValues(t, 1, c["discharges"])
	assert.EqualValues(t, 1, c["census"], "queda uno en cama")
	assert.EqualValues(t, 0.5, c["occupancy"])
}

func TestBedRulesAndAccess(t *testing.T) {
	w := setup(t)
	ward := w.create(t, "/v1/wards", map[string]string{"code": "UCI", "name": "UCI adultos", "care_type": "intensive_adult", "complexity": "high"})
	bed := w.create(t, "/v1/beds", map[string]any{"ward_id": ward, "code": "UCI-1"})
	code, _ := w.req(t, "POST", "/v1/wards", w.adm, map[string]string{"code": "UCI", "name": "Otra", "care_type": "adult", "complexity": "low"})
	assert.Equal(t, http.StatusConflict, code)
	code, _ = w.req(t, "POST", "/v1/wards", w.adm, map[string]string{"code": "X", "name": "Otra", "care_type": "spa", "complexity": "low"})
	assert.Equal(t, http.StatusBadRequest, code)
	code, _ = w.req(t, "POST", "/v1/beds", w.adm, map[string]any{"ward_id": ward, "code": "UCI 1"})
	assert.Equal(t, http.StatusBadRequest, code)

	// Consulta externa no usa cama; enfermería no asigna.
	enc := w.open(t, w.patient, "outpatient")
	code, _ = w.req(t, "PUT", "/v1/encounters/"+enc+"/bed", w.adm, map[string]any{"bed_id": bed})
	assert.Equal(t, http.StatusConflict, code)
	er := w.open(t, w.Patient(w.adm, "1000000004"), "emergency")
	code, _ = w.req(t, "PUT", "/v1/encounters/"+er+"/bed", w.nurse, map[string]any{"bed_id": bed})
	assert.Equal(t, http.StatusForbidden, code)
	code, _ = w.req(t, "POST", "/v1/beds/"+bed+"/state", w.nurse, map[string]string{"state": "maintenance"})
	assert.Equal(t, http.StatusForbidden, code)
	code, _ = w.req(t, "PUT", "/v1/encounters/"+er+"/bed", w.adm, map[string]any{"bed_id": bed})
	assert.Equal(t, http.StatusOK, code, "observación de urgencias sí usa cama")

	// Sin relación de cuidado, la historia de camas no existe para otro médico.
	other := w.Staff("otro.medico@clinica.example", access.Doctor)
	code, _ = w.req(t, "GET", "/v1/encounters/"+er+"/stays", other, nil)
	assert.Equal(t, http.StatusNotFound, code)
	code, _ = w.req(t, "GET", "/v1/encounters/"+er+"/stays", w.doctor, nil)
	assert.Equal(t, http.StatusOK, code)

	// Una estancia no se borra ni se reescribe, ni con SQL directo.
	_, err := w.Pool.Exec(context.Background(), `DELETE FROM inpatient.stays`)
	assert.ErrorContains(t, err, "una estancia no se borra")
	_, err = w.Pool.Exec(context.Background(), `UPDATE inpatient.stays SET bed_id = bed_id, started_at = started_at - interval '1 day'`)
	assert.ErrorContains(t, err, "una estancia solo se cierra")

	// Fecha inválida o futura en el censo.
	code, _ = w.req(t, "GET", "/v1/reports/census?date=ayer", w.adm, nil)
	assert.Equal(t, http.StatusBadRequest, code)
	code, _ = w.req(t, "GET", "/v1/reports/census?date="+w.Clock.Now().AddDate(0, 0, 3).Format(time.DateOnly), w.adm, nil)
	assert.Equal(t, http.StatusBadRequest, code)
	code, _ = w.req(t, "GET", "/v1/reports/census?date="+w.Clock.Now().Format(time.DateOnly), w.nurse, nil)
	assert.Equal(t, http.StatusForbidden, code)
}

func TestBedsAreIsolatedBySite(t *testing.T) {
	w := setup(t)
	ward := w.create(t, "/v1/wards", map[string]string{"code": "PISO-2", "name": "Piso 2", "care_type": "pediatric", "complexity": "low"})
	bed := w.create(t, "/v1/beds", map[string]any{"ward_id": ward, "code": "201"})
	enc := w.open(t, w.patient, "inpatient")

	code, out := w.Do(testkit.Request{Method: "POST", Path: "/v1/sites", Token: w.Admin, Site: w.SiteID,
		Body: map[string]string{"code": "SEDE-2", "name": "Sede norte", "municipality_code": "05001"}})
	require.Equal(t, http.StatusCreated, code, out)
	north := out.(map[string]any)["id"].(string)
	adm2 := w.Staff("admisiones.norte@clinica.example")
	code, out = w.Do(testkit.Request{Method: "POST", Path: "/v1/users/" + w.UserID("admisiones.norte@clinica.example") + "/roles",
		Token: w.Admin, Site: w.SiteID, Body: map[string]string{"site_id": north, "role": "admissions"}})
	require.Equal(t, http.StatusCreated, code, out)

	as2 := func(method, path string, body any) (int, any) {
		return w.Do(testkit.Request{Method: method, Path: path, Token: adm2, Site: north, Body: body})
	}
	code, out = as2("GET", "/v1/beds", nil)
	require.Equal(t, http.StatusOK, code, out)
	assert.Empty(t, out, "no ve las camas de otra sede")
	code, _ = as2("POST", "/v1/beds/"+bed+"/state", map[string]string{"state": "maintenance"})
	assert.Equal(t, http.StatusNotFound, code)
	code, _ = as2("POST", "/v1/beds", map[string]any{"ward_id": ward, "code": "N-1"})
	assert.Equal(t, http.StatusBadRequest, code, "la unidad es de otra sede")
	code, _ = as2("PUT", "/v1/encounters/"+enc+"/bed", map[string]any{"bed_id": bed})
	assert.Equal(t, http.StatusNotFound, code, "la atención es de otra sede")

	// Y una atención de la sede norte no ocupa una cama de la principal.
	p2 := w.Patient(w.adm, "1000000009")
	code, out = w.Do(testkit.Request{Method: "POST", Path: "/v1/users/" + w.doctorID + "/roles", Token: w.Admin, Site: w.SiteID,
		Body: map[string]string{"site_id": north, "role": "doctor"}})
	require.Equal(t, http.StatusCreated, code, out)
	code, out = as2("POST", "/v1/encounters", map[string]string{"patient_id": p2, "scope": "inpatient", "service": "Pediatría", "attending_id": w.doctorID})
	require.Equal(t, http.StatusCreated, code, out)
	code, _ = as2("PUT", "/v1/encounters/"+out.(map[string]any)["id"].(string)+"/bed", map[string]any{"bed_id": bed})
	assert.Equal(t, http.StatusBadRequest, code, "la cama es de otra sede")
}

func TestBedIndicators(t *testing.T) {
	w := setup(t)
	w.Staff("gerencia@clinica.example", access.Management)
	bogota := time.FixedZone("COT", -5*3600)
	// El caso dura dos días de Colombia: empieza temprano.
	now := w.Clock.Now().In(bogota)
	start := time.Date(now.Year(), now.Month(), now.Day()+1, 2, 0, 0, 0, bogota)
	w.Clock.Advance(start.Sub(now))
	relogin := func() {
		w.adm, w.doctor = w.Login("admisiones@clinica.example"), w.Login("medica@clinica.example")
	}
	relogin()

	ward := w.create(t, "/v1/wards", map[string]string{"code": "PISO-4", "name": "Piso 4", "care_type": "adult", "complexity": "medium"})
	a := w.create(t, "/v1/beds", map[string]any{"ward_id": ward, "code": "401"})
	b := w.create(t, "/v1/beds", map[string]any{"ward_id": ward, "code": "402"})
	first := w.open(t, w.patient, "inpatient")
	code, _ := w.req(t, "PUT", "/v1/encounters/"+first+"/bed", w.adm, map[string]any{"bed_id": a})
	require.Equal(t, http.StatusOK, code)

	// Un día en la 401, traslado a la 402 y egreso medio día después: 1,5 días de estancia.
	w.Clock.Advance(24 * time.Hour)
	relogin()
	code, _ = w.req(t, "PUT", "/v1/encounters/"+first+"/bed", w.adm, map[string]any{"bed_id": b, "reason": "Cambio de habitación"})
	require.Equal(t, http.StatusOK, code)
	w.Clock.Advance(12 * time.Hour)
	relogin()
	w.epicrisis(t, first)
	code, _ = w.req(t, "POST", "/v1/encounters/"+first+"/close", w.doctor, nil)
	require.Equal(t, http.StatusOK, code)

	day := start.Format(time.DateOnly)
	last := w.Clock.Now().In(bogota).Format(time.DateOnly)
	boss := w.Login("gerencia@clinica.example")
	path := "/v1/reports/bed-indicators?site_id=" + w.SiteID + "&from=" + day + "&to=" + last
	code, out := w.Do(testkit.Request{Method: "GET", Path: path, Token: boss})
	require.Equal(t, http.StatusOK, code, out)
	report := out.(map[string]any)
	site := report["site"].(map[string]any)
	row := report["wards"].([]any)[0].(map[string]any)
	assert.EqualValues(t, 2, row["beds"])
	assert.EqualValues(t, 1.5, row["patient_days"], "1 día en la 401 y medio en la 402")
	assert.EqualValues(t, 1, row["discharges"])
	assert.EqualValues(t, 0.5, row["bed_turnover"])
	assert.EqualValues(t, 1.5, row["average_stay_days"])
	// Días cama: 2 camas × (2 h del primer día + 36 h) = 76 h, 3,2 días; ocupación 1,5 / 3,17.
	// El reloj de las pruebas sigue corriendo unos segundos: de ahí el margen.
	assert.EqualValues(t, 3.2, row["bed_days"])
	assert.InDelta(t, 0.474, row["occupancy"], 0.002)
	assert.Equal(t, row["occupancy"], site["occupancy"])

	// Solo gerencia; periodo y sede válidos.
	code, _ = w.Do(testkit.Request{Method: "GET", Path: path, Token: w.adm, Site: w.SiteID})
	assert.Equal(t, http.StatusForbidden, code)
	for _, bad := range []string{
		"/v1/reports/bed-indicators?site_id=x&from=" + day + "&to=" + day,
		"/v1/reports/bed-indicators?site_id=" + w.SiteID + "&from=" + last + "&to=" + day,
		"/v1/reports/bed-indicators?site_id=" + w.SiteID + "&from=" + w.Clock.Now().AddDate(0, 0, 5).Format(time.DateOnly) + "&to=" + w.Clock.Now().AddDate(0, 0, 6).Format(time.DateOnly),
	} {
		code, _ = w.Do(testkit.Request{Method: "GET", Path: bad, Token: boss})
		assert.Equal(t, http.StatusBadRequest, code, bad)
	}
}
