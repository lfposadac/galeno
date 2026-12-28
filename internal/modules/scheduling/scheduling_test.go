package scheduling_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lfposadac/galeno/internal/modules/access"
	"github.com/lfposadac/galeno/internal/modules/scheduling"
	"github.com/lfposadac/galeno/internal/testkit"
)

type world struct {
	*testkit.Env
	adm, doctor   string
	doctorID      string
	service, room string
	patient       string
	tomorrow      time.Time
}

func m(v any) map[string]any { return v.(map[string]any) }

func setup(t *testing.T) *world {
	e := testkit.New(t)
	w := &world{Env: e,
		adm:    e.Staff("admisiones@clinica.example", access.Admissions),
		doctor: e.Staff("medica@clinica.example", access.Doctor)}
	w.doctorID = e.UserID("medica@clinica.example")
	code, out := w.do(w.adm, "POST", "/v1/services", map[string]any{"name": "Medicina general"})
	require.Equal(t, http.StatusCreated, code, out)
	w.service = m(out)["id"].(string)
	code, out = w.do(w.adm, "POST", "/v1/rooms", map[string]any{"code": "c-101", "name": "Consultorio 101"})
	require.Equal(t, http.StatusCreated, code, out)
	assert.Equal(t, "C-101", m(out)["code"])
	w.room = m(out)["id"].(string)
	w.patient = e.Patient(w.adm, "1000000201")
	n := e.Clock.Now().In(scheduling.Bogota)
	w.tomorrow = time.Date(n.Year(), n.Month(), n.Day()+1, 0, 0, 0, 0, scheduling.Bogota)
	return w
}

func (w *world) do(token, method, path string, body any) (int, any) {
	return w.Do(testkit.Request{Method: method, Path: path, Token: token, Site: w.SiteID, Body: body})
}

func day(t time.Time, add int) string { return t.AddDate(0, 0, add).Format(time.DateOnly) }

// openMorning abre la agenda de la médica mañana de 8:00 a 9:00, cupos de 20 minutos.
func (w *world) openMorning(t *testing.T) map[string]any {
	t.Helper()
	code, out := w.do(w.adm, "POST", "/v1/schedule/blocks", map[string]any{
		"service_id": w.service, "room_id": w.room, "practitioner_id": w.doctorID,
		"from": day(w.tomorrow, 0), "to": day(w.tomorrow, 0), "weekdays": []int{1, 2, 3, 4, 5, 6, 7},
		"start": "08:00", "end": "09:00", "slot_minutes": 20})
	require.Equal(t, http.StatusCreated, code, out)
	list := out.([]any)
	require.Len(t, list, 1)
	b := m(list[0])
	assert.EqualValues(t, 3, b["capacity"])
	return b
}

func at(t time.Time, hh, mm int) string {
	return time.Date(t.Year(), t.Month(), t.Day(), hh, mm, 0, 0, scheduling.Bogota).Format(time.RFC3339)
}

func TestAgendaBookingAndOpportunity(t *testing.T) {
	w := setup(t)
	block := w.openMorning(t)["id"].(string)

	// Tres cupos libres, en hora de Colombia.
	code, out := w.do(w.adm, "GET", "/v1/schedule/slots?service_id="+w.service+"&from="+day(w.tomorrow, 0)+"&to="+day(w.tomorrow, 0), nil)
	require.Equal(t, http.StatusOK, code, out)
	require.Len(t, out, 3)
	first, _ := time.Parse(time.RFC3339, m(out.([]any)[0])["starts_at"].(string))
	assert.Equal(t, 8, first.In(scheduling.Bogota).Hour())

	book := func(patient, start string) (int, any) {
		return w.do(w.adm, "POST", "/v1/appointments", map[string]any{"patient_id": patient, "block_id": block,
			"starts_at": start, "channel": "phone", "desired_date": day(w.tomorrow, 0)})
	}
	code, out = book(w.patient, at(w.tomorrow, 8, 20))
	require.Equal(t, http.StatusCreated, code, out)
	appt := m(out)
	assert.Equal(t, "booked", appt["status"])
	assert.Equal(t, "Persona de Prueba", m(appt["practitioner"])["full_name"])
	assert.Equal(t, "scheduling.book", w.LastAction())

	// El cupo no se asigna dos veces, ni el paciente queda con dos citas cruzadas.
	other := w.Patient(w.adm, "1000000202")
	code, _ = book(other, at(w.tomorrow, 8, 20))
	assert.Equal(t, http.StatusConflict, code)
	for name, start := range map[string]string{
		"fuera de la franja":   at(w.tomorrow, 9, 0),
		"no coincide con cupo": at(w.tomorrow, 8, 10),
		"cupo que ya pasó":     at(w.tomorrow.AddDate(0, 0, -2), 8, 0),
	} {
		code, _ = book(other, start)
		assert.Equal(t, http.StatusBadRequest, code, name)
	}
	code, out = w.do(w.adm, "GET", "/v1/schedule/slots?service_id="+w.service+"&from="+day(w.tomorrow, 0)+"&to="+day(w.tomorrow, 0), nil)
	require.Equal(t, http.StatusOK, code)
	assert.Len(t, out, 2, "el cupo asignado ya no aparece")

	// La médica ve su agenda del día.
	code, out = w.do(w.doctor, "GET", "/v1/appointments?date="+day(w.tomorrow, 0)+"&practitioner_id="+w.doctorID, nil)
	require.Equal(t, http.StatusOK, code, out)
	require.Len(t, out, 1)
	assert.Equal(t, "1000000201", m(m(out.([]any)[0])["patient"])["document_number"])

	// Reprogramación pedida por el paciente: la anterior queda cancelada y la
	// nueva cuenta como solicitud nueva.
	code, out = w.do(w.adm, "POST", "/v1/appointments/"+appt["id"].(string)+"/reschedule",
		map[string]any{"block_id": block, "starts_at": at(w.tomorrow, 8, 40), "by": "patient"})
	require.Equal(t, http.StatusCreated, code, out)
	moved := m(out)
	assert.Equal(t, appt["id"], moved["rescheduled_from"])
	code, out = w.do(w.adm, "GET", "/v1/patients/"+w.patient+"/appointments", nil)
	require.Equal(t, http.StatusOK, code)
	require.Len(t, out, 2)
	assert.Equal(t, "cancelled", m(out.([]any)[0])["status"])
	assert.Equal(t, "patient", m(out.([]any)[0])["cancelled_by"])

	// La asistencia se marca desde media hora antes.
	code, _ = w.do(w.adm, "POST", "/v1/appointments/"+moved["id"].(string)+"/attendance", map[string]any{"status": "attended"})
	assert.Equal(t, http.StatusConflict, code)
	// Otro paciente, cancelado por la institución.
	code, out = book(other, at(w.tomorrow, 8, 0))
	require.Equal(t, http.StatusCreated, code, out)
	code, _ = w.do(w.adm, "POST", "/v1/appointments/"+m(out)["id"].(string)+"/cancel", map[string]any{"reason": "Incapacidad de la médica", "by": "institution"})
	require.Equal(t, http.StatusOK, code)
	code, _ = w.do(w.adm, "POST", "/v1/unmet-demand", map[string]any{"patient_id": other, "service_id": w.service, "channel": "web", "desired_date": day(w.tomorrow, 0)})
	require.Equal(t, http.StatusNoContent, code)

	// Llega el día: la paciente asiste.
	w.Clock.Advance(w.tomorrow.Add(8*time.Hour + 35*time.Minute).Sub(w.Clock.Now()))
	adm := w.Login("admisiones@clinica.example")
	code, out = w.do(adm, "POST", "/v1/appointments/"+moved["id"].(string)+"/attendance", map[string]any{"status": "attended"})
	require.Equal(t, http.StatusOK, code, out)
	code, _ = w.do(adm, "POST", "/v1/appointments/"+moved["id"].(string)+"/attendance", map[string]any{"status": "no_show"})
	assert.Equal(t, http.StatusConflict, code, "la asistencia se marca una vez")

	// Indicadores del mes en que se asignaron (art. 3 de la Res. 1552 de 2013).
	month := w.tomorrow.AddDate(0, 0, -1).Format("2006-01")
	code, out = w.do(adm, "GET", "/v1/reports/appointment-opportunity?month="+month, nil)
	require.Equal(t, http.StatusOK, code, out)
	row := m(out.([]any)[0])
	assert.EqualValues(t, 3, row["assigned"], "tres asignaciones: la original, la reprogramada y la cancelada")
	assert.EqualValues(t, 1, row["attended"])
	assert.EqualValues(t, 1, row["cancelled_by_patient"])
	assert.EqualValues(t, 1, row["cancelled_by_institution"])
	assert.EqualValues(t, 1, row["unmet"])
	assert.EqualValues(t, 0, row["days_from_desired"])
	assert.EqualValues(t, 1, row["min_days"])
	assert.EqualValues(t, 1, row["max_days"])
	if month == w.tomorrow.Format("2006-01") {
		assert.EqualValues(t, 1.0, row["hours_offered"])
	}
}

func TestAgendaRules(t *testing.T) {
	w := setup(t)
	block := w.openMorning(t)["id"].(string)

	// Ni el profesional ni el consultorio quedan en dos franjas a la vez.
	code, out := w.do(w.adm, "POST", "/v1/rooms", map[string]any{"code": "C-102", "name": "Consultorio 102"})
	require.Equal(t, http.StatusCreated, code)
	room2 := m(out)["id"].(string)
	base := map[string]any{"service_id": w.service, "room_id": room2, "practitioner_id": w.doctorID,
		"from": day(w.tomorrow, 0), "to": day(w.tomorrow, 0), "weekdays": []int{1, 2, 3, 4, 5, 6, 7},
		"start": "08:30", "end": "09:30", "slot_minutes": 30}
	code, _ = w.do(w.adm, "POST", "/v1/schedule/blocks", base)
	assert.Equal(t, http.StatusConflict, code, "la médica ya atiende a esa hora")
	nurse := w.Staff("enfermero@clinica.example", access.Nurse)
	_ = nurse
	base["practitioner_id"], base["room_id"] = w.UserID("enfermero@clinica.example"), w.room
	code, _ = w.do(w.adm, "POST", "/v1/schedule/blocks", base)
	assert.Equal(t, http.StatusConflict, code, "el consultorio está ocupado")

	for name, change := range map[string]map[string]any{
		"cupo que no divide la franja":   {"room_id": room2, "slot_minutes": 25},
		"fin antes del inicio":           {"room_id": room2, "start": "10:00", "end": "09:00"},
		"rango de más de 92 días":        {"room_id": room2, "to": day(w.tomorrow, 120)},
		"sin días":                       {"room_id": room2, "weekdays": []int{}},
		"profesional sin rol en la sede": {"room_id": room2, "practitioner_id": w.UserID("admisiones@clinica.example")},
		"servicio inexistente":           {"room_id": room2, "service_id": "00000000-0000-4000-8000-000000000000"},
	} {
		body := map[string]any{}
		for k, v := range base {
			body[k] = v
		}
		for k, v := range change {
			body[k] = v
		}
		code, _ = w.do(w.adm, "POST", "/v1/schedule/blocks", body)
		assert.Equal(t, http.StatusBadRequest, code, name)
	}

	// Una semana de lunes a viernes crea cinco franjas.
	monday := w.tomorrow
	for monday.Weekday() != time.Monday {
		monday = monday.AddDate(0, 0, 1)
	}
	week := map[string]any{"service_id": w.service, "room_id": room2, "practitioner_id": w.doctorID,
		"from": day(monday, 0), "to": day(monday, 6), "weekdays": []int{1, 2, 3, 4, 5},
		"start": "14:00", "end": "18:00", "slot_minutes": 20}
	code, out = w.do(w.adm, "POST", "/v1/schedule/blocks", week)
	require.Equal(t, http.StatusCreated, code, out)
	assert.Len(t, out, 5)

	// Una franja con citas no se retira.
	code, _ = w.do(w.adm, "POST", "/v1/appointments", map[string]any{"patient_id": w.patient, "block_id": block,
		"starts_at": at(w.tomorrow, 8, 0), "channel": "in_person", "desired_date": day(w.tomorrow, 0)})
	require.Equal(t, http.StatusCreated, code)
	code, _ = w.do(w.adm, "POST", "/v1/schedule/blocks/"+block+"/cancel", nil)
	assert.Equal(t, http.StatusConflict, code)
	code, _ = w.do(w.adm, "POST", "/v1/schedule/blocks/"+m(out.([]any)[0])["id"].(string)+"/cancel", nil)
	assert.Equal(t, http.StatusNoContent, code)
}

// Acceso indebido: otro rol, otra sede, otro paciente.
func TestSchedulingAccess(t *testing.T) {
	w := setup(t)
	block := w.openMorning(t)["id"].(string)
	body := map[string]any{"patient_id": w.patient, "block_id": block, "starts_at": at(w.tomorrow, 8, 0), "channel": "web", "desired_date": day(w.tomorrow, 0)}

	code, _ := w.do(w.doctor, "POST", "/v1/appointments", body)
	assert.Equal(t, http.StatusForbidden, code, "la médica ve su agenda pero no asigna citas")
	code, _ = w.do(w.doctor, "POST", "/v1/services", map[string]any{"name": "Pediatría"})
	assert.Equal(t, http.StatusForbidden, code)
	billing := w.Staff("facturacion@clinica.example", access.Billing)
	code, _ = w.do(billing, "GET", "/v1/reports/appointment-opportunity?month=2026-01", nil)
	assert.Equal(t, http.StatusForbidden, code)
	auditor := w.Staff("auditoria@clinica.example", access.InternalAudit)
	code, _ = w.do(auditor, "GET", "/v1/appointments?date="+day(w.tomorrow, 0), nil)
	assert.Equal(t, http.StatusForbidden, code, "auditoría no lee agendas con pacientes")

	code, _ = w.do(w.adm, "POST", "/v1/appointments", map[string]any{"patient_id": "00000000-0000-4000-8000-000000000000", "block_id": block,
		"starts_at": at(w.tomorrow, 8, 0), "channel": "web", "desired_date": day(w.tomorrow, 0)})
	assert.Equal(t, http.StatusBadRequest, code, "paciente que no existe")
	code, out := w.do(w.adm, "POST", "/v1/appointments", body)
	require.Equal(t, http.StatusCreated, code, out)
	appt := m(out)["id"].(string)

	// Desde otra sede, la franja y la cita no existen.
	code, out = w.Do(testkit.Request{Method: "POST", Path: "/v1/sites", Token: w.Admin,
		Body: map[string]string{"code": "SEDE-NORTE", "name": "Sede norte", "municipality_code": "05088"}})
	require.Equal(t, http.StatusCreated, code)
	north := m(out)["id"].(string)
	code, _ = w.Do(testkit.Request{Method: "POST", Path: "/v1/users/" + w.UserID("admisiones@clinica.example") + "/roles", Token: w.Admin,
		Body: map[string]string{"role": "admissions", "site_id": north}})
	require.Equal(t, http.StatusCreated, code)
	other := w.Patient(w.adm, "1000000203")
	at8 := at(w.tomorrow, 8, 20)
	for name, req := range map[string]testkit.Request{
		"asignar en una franja de otra sede": {Method: "POST", Path: "/v1/appointments", Body: map[string]any{"patient_id": other, "block_id": block, "starts_at": at8, "channel": "web", "desired_date": day(w.tomorrow, 0)}},
		"cancelar una cita de otra sede":     {Method: "POST", Path: "/v1/appointments/" + appt + "/cancel", Body: map[string]any{"reason": "Prueba", "by": "patient"}},
		"retirar una franja de otra sede":    {Method: "POST", Path: "/v1/schedule/blocks/" + block + "/cancel"},
	} {
		req.Token, req.Site = w.adm, north
		code, _ = w.Do(req)
		assert.Contains(t, []int{http.StatusBadRequest, http.StatusNotFound}, code, name)
	}
	code, out = w.Do(testkit.Request{Method: "GET", Path: "/v1/appointments?date=" + day(w.tomorrow, 0), Token: w.adm, Site: north})
	require.Equal(t, http.StatusOK, code)
	assert.Empty(t, out, "la agenda de otra sede no aparece")
}
