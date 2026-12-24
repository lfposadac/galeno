package records_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lfposadac/galeno/internal/modules/access"
	"github.com/lfposadac/galeno/internal/platform/audit"
	"github.com/lfposadac/galeno/internal/testkit"
)

type world struct {
	*testkit.Env
	adm, doctor, nurse, other string
	patient, encounter        string
}

// setup: un paciente ficticio con una consulta abierta; la médica es la
// tratante y la enfermera está en el equipo. Otro médico de la sede no.
func setup(t *testing.T) *world {
	e := testkit.New(t)
	w := &world{Env: e}
	w.adm = e.Staff("admisiones@clinica.example", access.Admissions)
	w.doctor = e.Staff("medica@clinica.example", access.Doctor)
	w.nurse = e.Staff("enfermera@clinica.example", access.Nurse)
	w.other = e.Staff("otro.medico@clinica.example", access.Doctor)
	w.patient = e.Patient(w.adm, "1000000003")
	code, out := e.Do(testkit.Request{Method: "POST", Path: "/v1/encounters", Token: w.adm, Site: e.SiteID, Body: map[string]string{
		"patient_id": w.patient, "scope": "outpatient", "service": "Medicina general", "attending_id": e.UserID("medica@clinica.example")}})
	require.Equal(t, http.StatusCreated, code, out)
	w.encounter = out.(map[string]any)["id"].(string)
	code, _ = e.Do(testkit.Request{Method: "POST", Path: "/v1/encounters/" + w.encounter + "/care-team", Token: w.adm, Site: e.SiteID,
		Body: map[string]string{"user_id": e.UserID("enfermera@clinica.example"), "role": "nursing"}})
	require.Equal(t, http.StatusNoContent, code)
	return w
}

func consultation() map[string]any {
	return map[string]any{
		"kind":    "consultation",
		"content": map[string]string{"reason": "Dolor de cabeza de tres días", "physical_exam": "Sin hallazgos de alarma", "plan": "Analgesia y control"},
		"diagnoses": []map[string]string{
			{"code": "r51.x", "role": "principal", "type": "confirmed_new"},
		},
	}
}

func (w *world) note(t *testing.T, token string, body map[string]any) map[string]any {
	t.Helper()
	code, out := w.Do(testkit.Request{Method: "POST", Path: "/v1/encounters/" + w.encounter + "/notes", Token: token, Site: w.SiteID, Body: body})
	require.Equal(t, http.StatusCreated, code, out)
	return out.(map[string]any)
}

func (w *world) post(token, path string, body any) (int, any) {
	return w.Do(testkit.Request{Method: "POST", Path: path, Token: token, Site: w.SiteID, Body: body})
}

func TestWriteSignAndReadANote(t *testing.T) {
	w := setup(t)
	n := w.note(t, w.doctor, consultation())
	assert.Equal(t, "draft", n["status"])
	dx := n["diagnoses"].([]any)[0].(map[string]any)
	assert.Equal(t, "R51X", dx["code"], "el código se normaliza al formato de SISPRO")
	assert.Equal(t, "Cefalea", dx["description"])

	code, out := w.post(w.doctor, "/v1/notes/"+n["id"].(string)+"/sign", nil)
	require.Equal(t, 200, code, out)
	assert.Equal(t, "signed", out.(map[string]any)["status"])

	code, out = w.Do(testkit.Request{Method: "GET", Path: "/v1/patients/" + w.patient + "/record", Token: w.nurse, Site: w.SiteID})
	require.Equal(t, 200, code, out)
	require.Len(t, out, 1)
	assert.Equal(t, "records.read", w.LastAction())
}

func TestDraftsBelongToTheirAuthor(t *testing.T) {
	w := setup(t)
	id := w.note(t, w.doctor, consultation())["id"].(string)
	code, _ := w.Do(testkit.Request{Method: "GET", Path: "/v1/notes/" + id, Token: w.nurse, Site: w.SiteID})
	assert.Equal(t, http.StatusNotFound, code, "un borrador ajeno no se ve")
	code, _ = w.Do(testkit.Request{Method: "PUT", Path: "/v1/notes/" + id, Token: w.nurse, Site: w.SiteID,
		Body: map[string]any{"content": map[string]string{"plan": "otro"}}})
	assert.Equal(t, http.StatusForbidden, code)
	code, _ = w.post(w.nurse, "/v1/notes/"+id+"/sign", nil)
	assert.Equal(t, http.StatusForbidden, code)

	code, out := w.Do(testkit.Request{Method: "PUT", Path: "/v1/notes/" + id, Token: w.doctor, Site: w.SiteID,
		Body: map[string]any{"content": map[string]string{"reason": "Cefalea", "plan": "Control en 8 días"},
			"diagnoses": []map[string]string{{"code": "R51X", "role": "principal", "type": "confirmed_new"}, {"code": "I10X", "role": "related", "type": "confirmed_repeat"}}}})
	require.Equal(t, 200, code, out)
	assert.Len(t, out.(map[string]any)["diagnoses"], 2)
}

func TestSignedNotesNeverChange(t *testing.T) {
	w := setup(t)
	id := w.note(t, w.doctor, consultation())["id"].(string)
	code, _ := w.post(w.doctor, "/v1/notes/"+id+"/sign", nil)
	require.Equal(t, 200, code)

	code, _ = w.Do(testkit.Request{Method: "PUT", Path: "/v1/notes/" + id, Token: w.doctor, Site: w.SiteID,
		Body: map[string]any{"content": map[string]string{"plan": "otro"}}})
	assert.Equal(t, http.StatusConflict, code)

	// Ni siquiera con acceso directo a la base.
	ctx := context.Background()
	for _, sql := range []string{
		`UPDATE records.notes SET content = '{"plan":"alterado"}' WHERE id = $1`,
		`DELETE FROM records.notes WHERE id = $1`,
		`DELETE FROM records.diagnoses WHERE note_id = $1`,
		`INSERT INTO records.diagnoses (note_id, code, role, type) VALUES ($1, 'I10X', 'related', 'presumptive')`,
	} {
		_, err := w.Pool.Exec(ctx, sql, id)
		assert.Error(t, err, sql)
	}
}

func TestAmendmentsReplaceWithoutErasing(t *testing.T) {
	w := setup(t)
	id := w.note(t, w.doctor, consultation())["id"].(string)
	w.post(w.doctor, "/v1/notes/"+id+"/sign", nil)

	fix := consultation()
	fix["reason"] = "corto"
	code, _ := w.post(w.doctor, "/v1/notes/"+id+"/amend", fix)
	assert.Equal(t, http.StatusBadRequest, code, "la corrección se explica")

	fix["reason"] = "Se había registrado mal el tiempo de evolución"
	fix["content"] = map[string]string{"reason": "Dolor de cabeza de una semana", "plan": "Analgesia y control"}
	delete(fix, "kind")
	code, out := w.post(w.doctor, "/v1/notes/"+id+"/amend", fix)
	require.Equal(t, http.StatusCreated, code, out)
	amended := out.(map[string]any)
	assert.Equal(t, id, amended["supersedes"])
	w.post(w.doctor, "/v1/notes/"+amended["id"].(string)+"/sign", nil)

	code, _ = w.post(w.doctor, "/v1/notes/"+id+"/amend", fix)
	assert.Equal(t, http.StatusConflict, code, "se corrige la versión más reciente")

	_, rec := w.Do(testkit.Request{Method: "GET", Path: "/v1/patients/" + w.patient + "/record", Token: w.doctor, Site: w.SiteID})
	require.Len(t, rec, 2, "la versión corregida sigue en la historia")
	var original map[string]any
	for _, n := range rec.([]any) {
		if n.(map[string]any)["id"] == id {
			original = n.(map[string]any)
		}
	}
	require.NotNil(t, original)
	assert.Equal(t, amended["id"], original["superseded_by"])
}

func TestRulesForSigningAndKinds(t *testing.T) {
	w := setup(t)
	noDx := consultation()
	delete(noDx, "diagnoses")
	id := w.note(t, w.doctor, noDx)["id"].(string)
	code, _ := w.post(w.doctor, "/v1/notes/"+id+"/sign", nil)
	assert.Equal(t, http.StatusConflict, code, "una consulta se firma con diagnóstico principal")

	code, _ = w.post(w.nurse, "/v1/encounters/"+w.encounter+"/notes", consultation())
	assert.Equal(t, http.StatusForbidden, code, "enfermería no escribe consultas médicas")
	nursing := w.note(t, w.nurse, map[string]any{"kind": "nursing", "content": map[string]string{"nursing_note": "Signos vitales estables"}})
	code, _ = w.post(w.nurse, "/v1/notes/"+nursing["id"].(string)+"/sign", nil)
	assert.Equal(t, 200, code, "la nota de enfermería se firma sin diagnóstico")

	bad := consultation()
	bad["diagnoses"] = []map[string]string{{"code": "Z999", "role": "principal", "type": "confirmed_new"}}
	code, _ = w.post(w.doctor, "/v1/encounters/"+w.encounter+"/notes", bad)
	assert.Equal(t, http.StatusBadRequest, code, "código CIE-10 desconocido")
	bad = consultation()
	bad["content"] = map[string]string{"opinion_personal": "x"}
	code, _ = w.post(w.doctor, "/v1/encounters/"+w.encounter+"/notes", bad)
	assert.Equal(t, http.StatusBadRequest, code, "sección desconocida")
}

func TestReadingRequiresTheCareRelationship(t *testing.T) {
	w := setup(t)
	id := w.note(t, w.doctor, consultation())["id"].(string)
	w.post(w.doctor, "/v1/notes/"+id+"/sign", nil)

	code, _ := w.Do(testkit.Request{Method: "GET", Path: "/v1/notes/" + id, Token: w.other, Site: w.SiteID})
	assert.Equal(t, http.StatusForbidden, code, "otro médico de la sede, sin relación con el paciente")
	assert.Equal(t, "records.read_denied", w.LastAction(), "el intento queda registrado")

	code, _ = w.Do(testkit.Request{Method: "GET", Path: "/v1/patients/" + w.patient + "/record", Token: w.adm, Site: w.SiteID})
	assert.Equal(t, http.StatusForbidden, code, "admisiones no lee historias")

	code, _ = w.post(w.other, "/v1/patients/"+w.patient+"/emergency-access",
		map[string]string{"reason": "Paciente con crisis convulsiva en sala de espera, tratante ausente"})
	require.Equal(t, http.StatusCreated, code)
	code, _ = w.Do(testkit.Request{Method: "GET", Path: "/v1/notes/" + id, Token: w.other, Site: w.SiteID})
	assert.Equal(t, 200, code)
	assert.Equal(t, "records.read_emergency", w.LastAction(), "la lectura con acceso de emergencia queda marcada")
	code, _ = w.post(w.other, "/v1/encounters/"+w.encounter+"/notes", consultation())
	assert.Equal(t, http.StatusForbidden, code, "el acceso de emergencia permite leer, no escribir")

	broken, err := audit.Verify(context.Background(), w.Pool)
	require.NoError(t, err)
	assert.Zero(t, broken)
}

func TestClosedEncountersTakeNoNewNotes(t *testing.T) {
	w := setup(t)
	code, _ := w.post(w.doctor, "/v1/encounters/"+w.encounter+"/close", nil)
	require.Equal(t, 200, code)
	code, _ = w.post(w.doctor, "/v1/encounters/"+w.encounter+"/notes", consultation())
	assert.Equal(t, http.StatusConflict, code)
}

func TestICD10Search(t *testing.T) {
	w := setup(t)
	for q, want := range map[string]string{"i10": "I10X", "hipertension": "I10X", "J06.9": "J069"} {
		code, out := w.Do(testkit.Request{Method: "GET", Path: "/v1/reference/icd10?q=" + q, Token: w.doctor, Site: w.SiteID})
		require.Equal(t, 200, code, q)
		require.NotEmpty(t, out, q)
		assert.Equal(t, want, out.([]any)[0].(map[string]any)["code"], q)
	}
}
