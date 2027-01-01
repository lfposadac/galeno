package encounters_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lfposadac/galeno/internal/modules/access"
	"github.com/lfposadac/galeno/internal/modules/encounters"
	"github.com/lfposadac/galeno/internal/testkit"
)

type world struct {
	*testkit.Env
	adm, doctor, nurse, other string
	doctorID, nurseID         string
	patient                   string
}

func setup(t *testing.T) *world {
	e := testkit.New(t)
	w := &world{Env: e}
	w.adm = e.Staff("admisiones@clinica.example", access.Admissions)
	w.doctor = e.Staff("medica@clinica.example", access.Doctor)
	w.nurse = e.Staff("enfermera@clinica.example", access.Nurse)
	w.other = e.Staff("otro.medico@clinica.example", access.Doctor)
	w.doctorID, w.nurseID = e.UserID("medica@clinica.example"), e.UserID("enfermera@clinica.example")
	w.patient = e.Patient(w.adm, "1000000002")
	return w
}

func (w *world) open(t *testing.T, scope string) map[string]any {
	t.Helper()
	code, out := w.Do(testkit.Request{Method: "POST", Path: "/v1/encounters", Token: w.adm, Site: w.SiteID,
		Body: map[string]string{"patient_id": w.patient, "scope": scope, "service": "Medicina general", "attending_id": w.doctorID}})
	require.Equal(t, http.StatusCreated, code, out)
	return out.(map[string]any)
}

func (w *world) care(t *testing.T, email string) encounters.Care {
	t.Helper()
	c, err := w.Encounters.HasCare(context.Background(), w.UserID(email), w.patient, w.SiteID)
	require.NoError(t, err)
	return c
}

func TestOpeningAnEncounterCreatesTheCareRelationship(t *testing.T) {
	w := setup(t)
	assert.Equal(t, encounters.NoCare, w.care(t, "medica@clinica.example"))

	enc := w.open(t, "outpatient")
	assert.Equal(t, "open", enc["status"])
	team := enc["care_team"].([]any)
	require.Len(t, team, 1)
	assert.Equal(t, "attending", team[0].(map[string]any)["role"])

	assert.Equal(t, encounters.CareTeam, w.care(t, "medica@clinica.example"))
	assert.Equal(t, encounters.NoCare, w.care(t, "otro.medico@clinica.example"), "otro médico de la sede no tiene relación con este paciente")
	assert.Equal(t, encounters.NoCare, w.care(t, "enfermera@clinica.example"))

	code, _ := w.Do(testkit.Request{Method: "POST", Path: "/v1/encounters/" + enc["id"].(string) + "/care-team", Token: w.adm, Site: w.SiteID,
		Body: map[string]string{"user_id": w.nurseID, "role": "nursing"}})
	require.Equal(t, http.StatusNoContent, code)
	assert.Equal(t, encounters.CareTeam, w.care(t, "enfermera@clinica.example"))

	code, out := w.Do(testkit.Request{Method: "GET", Path: "/v1/encounters/mine", Token: w.nurse, Site: w.SiteID})
	require.Equal(t, 200, code)
	assert.Len(t, out, 1)
}

func TestOnlyClinicalStaffCanBeAttendingOrTeamMembers(t *testing.T) {
	w := setup(t)
	code, _ := w.Do(testkit.Request{Method: "POST", Path: "/v1/encounters", Token: w.adm, Site: w.SiteID,
		Body: map[string]string{"patient_id": w.patient, "scope": "outpatient", "service": "Medicina general", "attending_id": w.nurseID}})
	assert.Equal(t, http.StatusConflict, code, "enfermería no es tratante (no tiene clinical.write)")

	enc := w.open(t, "emergency")
	accountant := w.Staff("contador@clinica.example", access.Accounting)
	_ = accountant
	code, _ = w.Do(testkit.Request{Method: "POST", Path: "/v1/encounters/" + enc["id"].(string) + "/care-team", Token: w.adm, Site: w.SiteID,
		Body: map[string]string{"user_id": w.UserID("contador@clinica.example"), "role": "support"}})
	assert.Equal(t, http.StatusConflict, code, "contabilidad no entra a un equipo tratante")

	code, _ = w.Do(testkit.Request{Method: "POST", Path: "/v1/encounters", Token: w.doctor, Site: w.SiteID,
		Body: map[string]string{"patient_id": w.patient, "scope": "outpatient", "service": "Medicina general", "attending_id": w.doctorID}})
	assert.Equal(t, http.StatusForbidden, code, "abrir atenciones es de admisiones")
}

func TestCareLastsSeventyTwoHoursAfterClosing(t *testing.T) {
	w := setup(t)
	enc := w.open(t, "outpatient")
	id := enc["id"].(string)

	code, _ := w.Do(testkit.Request{Method: "POST", Path: "/v1/encounters/" + id + "/close", Token: w.other, Site: w.SiteID})
	assert.Equal(t, http.StatusConflict, code, "solo el tratante cierra")
	code, out := w.Do(testkit.Request{Method: "POST", Path: "/v1/encounters/" + id + "/close", Token: w.doctor, Site: w.SiteID})
	require.Equal(t, 200, code, out)
	assert.Equal(t, "closed", out.(map[string]any)["status"])

	w.Clock.Advance(71 * time.Hour)
	assert.Equal(t, encounters.CareTeam, w.care(t, "medica@clinica.example"))
	w.Clock.Advance(2 * time.Hour)
	assert.Equal(t, encounters.NoCare, w.care(t, "medica@clinica.example"))
}

func TestRemovedMembersLoseCare(t *testing.T) {
	w := setup(t)
	id := w.open(t, "inpatient")["id"].(string)
	w.Do(testkit.Request{Method: "POST", Path: "/v1/encounters/" + id + "/care-team", Token: w.adm, Site: w.SiteID,
		Body: map[string]string{"user_id": w.nurseID, "role": "nursing"}})
	code, _ := w.Do(testkit.Request{Method: "DELETE", Path: "/v1/encounters/" + id + "/care-team/" + w.nurseID, Token: w.adm, Site: w.SiteID})
	require.Equal(t, http.StatusNoContent, code)
	assert.Equal(t, encounters.NoCare, w.care(t, "enfermera@clinica.example"))

	code, _ = w.Do(testkit.Request{Method: "DELETE", Path: "/v1/encounters/" + id + "/care-team/" + w.doctorID, Token: w.adm, Site: w.SiteID})
	assert.Equal(t, http.StatusNotFound, code, "al tratante no se le retira: se cierra la atención")
}

func TestEmergencyAccessIsJustifiedTemporaryAndReviewed(t *testing.T) {
	w := setup(t)
	path := "/v1/patients/" + w.patient + "/emergency-access"
	code, _ := w.Do(testkit.Request{Method: "POST", Path: path, Token: w.other, Site: w.SiteID, Body: map[string]string{"reason": "urgente"}})
	assert.Equal(t, http.StatusBadRequest, code, "la justificación tiene que explicar la urgencia")

	reason := "Paciente inconsciente traído a urgencias, sin atención abierta todavía"
	code, out := w.Do(testkit.Request{Method: "POST", Path: path, Token: w.other, Site: w.SiteID, Body: map[string]string{"reason": reason}})
	require.Equal(t, http.StatusCreated, code, out)
	accessID := out.(map[string]any)["id"].(string)
	assert.Equal(t, encounters.EmergencyCare, w.care(t, "otro.medico@clinica.example"))
	assert.Equal(t, "records.emergency_access", w.LastAction())

	var stored string
	require.NoError(t, w.Pool.QueryRow(context.Background(), `SELECT reason FROM audit.events ORDER BY seq DESC LIMIT 1`).Scan(&stored))
	assert.Equal(t, reason, stored, "la justificación queda en la bitácora encadenada")

	w.Clock.Advance(2*time.Hour + time.Minute)
	assert.Equal(t, encounters.NoCare, w.care(t, "otro.medico@clinica.example"), "vence a las 2 horas")

	// Pasaron dos horas: los access tokens (10 minutos) vencieron, se vuelve a entrar.
	w.adm, w.Admin = w.Login("admisiones@clinica.example"), w.Login("admin@clinica.example")

	code, _ = w.Do(testkit.Request{Method: "POST", Path: path, Token: w.adm, Site: w.SiteID, Body: map[string]string{"reason": reason}})
	assert.Equal(t, http.StatusForbidden, code, "admisiones no tiene acceso clínico, ni de emergencia")

	auditor := w.Staff("auditora@clinica.example", access.InternalAudit)
	code, out = w.Do(testkit.Request{Method: "GET", Path: "/v1/emergency-access", Token: auditor})
	require.Equal(t, 200, code)
	require.Len(t, out, 1)
	code, _ = w.Do(testkit.Request{Method: "POST", Path: "/v1/emergency-access/" + accessID + "/review", Token: auditor,
		Body: map[string]any{"justified": true, "note": "Urgencia vital confirmada con la historia de triage"}})
	assert.Equal(t, http.StatusNoContent, code)
	code, out = w.Do(testkit.Request{Method: "GET", Path: "/v1/emergency-access", Token: auditor})
	require.Equal(t, 200, code)
	assert.Empty(t, out)
}

func TestNobodyReviewsTheirOwnEmergencyAccess(t *testing.T) {
	w := setup(t)
	both := w.Staff("doble@clinica.example", access.Doctor, access.InternalAudit)
	code, out := w.Do(testkit.Request{Method: "POST", Path: "/v1/patients/" + w.patient + "/emergency-access", Token: both, Site: w.SiteID,
		Body: map[string]string{"reason": "Paciente inconsciente traído a urgencias, sin atención abierta"}})
	require.Equal(t, http.StatusCreated, code, out)
	code, _ = w.Do(testkit.Request{Method: "POST", Path: "/v1/emergency-access/" + out.(map[string]any)["id"].(string) + "/review", Token: both,
		Body: map[string]any{"justified": true, "note": "Me reviso a mí misma"}})
	assert.Equal(t, http.StatusForbidden, code)
}

func TestEncountersAreScopedToTheSite(t *testing.T) {
	w := setup(t)
	id := w.open(t, "outpatient")["id"].(string)
	code, out := w.Do(testkit.Request{Method: "POST", Path: "/v1/sites", Token: w.Admin,
		Body: map[string]string{"code": "SEDE-NORTE", "name": "Sede norte", "municipality_code": "05088"}})
	require.Equal(t, http.StatusCreated, code)
	north := out.(map[string]any)["id"].(string)
	admID := w.UserID("admisiones@clinica.example")
	code, _ = w.Do(testkit.Request{Method: "POST", Path: "/v1/users/" + admID + "/roles", Token: w.Admin, Body: map[string]string{"role": "admissions", "site_id": north}})
	require.Equal(t, http.StatusCreated, code)

	code, _ = w.Do(testkit.Request{Method: "POST", Path: "/v1/encounters/" + id + "/care-team", Token: w.adm, Site: north,
		Body: map[string]string{"user_id": w.nurseID, "role": "nursing"}})
	assert.Equal(t, http.StatusNotFound, code, "desde otra sede la atención no existe")
	code, _ = w.Do(testkit.Request{Method: "GET", Path: "/v1/encounters/" + id, Token: w.adm, Site: north})
	assert.Equal(t, http.StatusNotFound, code, "ni se puede leer")
	c, err := w.Encounters.HasCare(context.Background(), w.doctorID, w.patient, north)
	require.NoError(t, err)
	assert.Equal(t, encounters.NoCare, c, "la relación de cuidado es de la sede de la atención")
}

func TestPractitionerData(t *testing.T) {
	w := setup(t)
	hr := w.Staff("talento@clinica.example", access.HumanResources)
	code, out := w.Do(testkit.Request{Method: "PUT", Path: "/v1/practitioners/" + w.doctorID, Token: hr,
		Body: map[string]any{"profession": "medicine", "rethus": "ab-12345", "specialty": "Medicina interna"}})
	require.Equal(t, 200, code, out)
	assert.Equal(t, "AB-12345", out.(map[string]any)["rethus"])
	code, _ = w.Do(testkit.Request{Method: "PUT", Path: "/v1/practitioners/" + w.doctorID, Token: hr, Body: map[string]any{"profession": "astrology"}})
	assert.Equal(t, http.StatusBadRequest, code)
	code, _ = w.Do(testkit.Request{Method: "PUT", Path: "/v1/practitioners/" + w.doctorID, Token: w.Admin, Body: map[string]any{"profession": "medicine"}})
	assert.Equal(t, http.StatusForbidden, code, "los datos profesionales son de talento humano")

	// El documento de identidad va con su tipo y su número.
	code, out = w.Do(testkit.Request{Method: "PUT", Path: "/v1/practitioners/" + w.doctorID, Token: hr,
		Body: map[string]any{"profession": "medicine", "document_type": "cc", "document_number": " 1000000042 "}})
	require.Equal(t, 200, code, out)
	assert.Equal(t, "CC", out.(map[string]any)["document_type"])
	assert.Equal(t, "1000000042", out.(map[string]any)["document_number"])
	for _, body := range []map[string]any{
		{"profession": "medicine", "document_type": "CC"},
		{"profession": "medicine", "document_type": "TI", "document_number": "1000000042"},
	} {
		code, _ = w.Do(testkit.Request{Method: "PUT", Path: "/v1/practitioners/" + w.doctorID, Token: hr, Body: body})
		assert.Equal(t, http.StatusBadRequest, code, body)
	}
}

func TestViewingAnEncounterNeedsCareOrAdmissions(t *testing.T) {
	w := setup(t)
	id := w.open(t, "outpatient")["id"].(string)
	view := func(token string) (int, any) {
		return w.Do(testkit.Request{Method: "GET", Path: "/v1/encounters/" + id, Token: token, Site: w.SiteID})
	}
	code, out := view(w.doctor)
	require.Equal(t, http.StatusOK, code, out)
	patient := out.(map[string]any)["patient"].(map[string]any)
	assert.Equal(t, "1000000002", patient["document_number"])
	assert.Regexp(t, `^\d{4}-\d{2}-\d{2}$`, patient["birth_date"], "la banda del paciente muestra la edad")
	assert.Contains(t, []any{"M", "F", "I"}, patient["sex"])
	assert.NotEmpty(t, patient["full_name"])

	code, _ = view(w.adm)
	assert.Equal(t, http.StatusOK, code, "admisiones ve las atenciones de su sede")
	code, _ = view(w.other)
	assert.Equal(t, http.StatusNotFound, code, "otro médico sin relación de cuidado no la ve")
	code, _ = w.Do(testkit.Request{Method: "GET", Path: "/v1/encounters/00000000-0000-4000-8000-000000000000", Token: w.doctor, Site: w.SiteID})
	assert.Equal(t, http.StatusNotFound, code)
}

func TestWorklistsShowWhoThePatientIs(t *testing.T) {
	w := setup(t)
	w.open(t, "outpatient")
	for _, token := range []string{w.doctor, w.adm} {
		path := "/v1/encounters/mine"
		if token == w.adm {
			path = "/v1/encounters"
		}
		code, out := w.Do(testkit.Request{Method: "GET", Path: path, Token: token, Site: w.SiteID})
		require.Equal(t, http.StatusOK, code, out)
		require.Len(t, out, 1)
		assert.Equal(t, "1000000002", out.([]any)[0].(map[string]any)["patient"].(map[string]any)["document_number"])
	}
}

func TestClinicianListForAdmissions(t *testing.T) {
	w := setup(t)
	code, out := w.Do(testkit.Request{Method: "GET", Path: "/v1/clinicians", Token: w.adm, Site: w.SiteID})
	require.Equal(t, http.StatusOK, code, out)
	ids := map[string][]any{}
	for _, c := range out.([]any) {
		m := c.(map[string]any)
		ids[m["user_id"].(string)] = m["roles"].([]any)
	}
	assert.Equal(t, []any{"doctor"}, ids[w.doctorID])
	assert.Equal(t, []any{"nurse"}, ids[w.nurseID])
	assert.NotContains(t, ids, w.UserID("admisiones@clinica.example"), "admisiones no atiende")

	code, _ = w.Do(testkit.Request{Method: "GET", Path: "/v1/clinicians", Token: w.doctor, Site: w.SiteID})
	assert.Equal(t, http.StatusForbidden, code)
}
