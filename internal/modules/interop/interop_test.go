package interop_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lfposadac/galeno/internal/modules/access"
	"github.com/lfposadac/galeno/internal/modules/interop"
	"github.com/lfposadac/galeno/internal/platform/outbox"
	"github.com/lfposadac/galeno/internal/testkit"
)

// fhir es un servidor FHIR de prueba que guarda lo que recibe.
type fhir struct {
	mu       sync.Mutex
	status   int
	received [][]byte
	auth     []string
}

func (f *fhir) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Method != http.MethodPost || r.URL.Path != "/fhir/Bundle" || r.Header.Get("Content-Type") != "application/fhir+json" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	body, _ := io.ReadAll(r.Body)
	f.received = append(f.received, body)
	f.auth = append(f.auth, r.Header.Get("Authorization"))
	w.WriteHeader(f.status)
}

func (f *fhir) count() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.received) }

type world struct {
	*testkit.Env
	adm, doctor, encounter, patient string
	dispatch                        *outbox.Dispatcher
	fhir                            *fhir
}

func setup(t *testing.T) *world {
	e := testkit.New(t)
	w := &world{Env: e, fhir: &fhir{status: http.StatusCreated}}
	w.adm = e.Staff("admisiones@clinica.example", access.Admissions)
	w.doctor = e.Staff("medica@clinica.example", access.Doctor)
	w.patient = e.Patient(w.adm, "1000000003")
	code, out := e.Do(testkit.Request{Method: "POST", Path: "/v1/encounters", Token: w.adm, Site: e.SiteID, Body: map[string]string{
		"patient_id": w.patient, "scope": "outpatient", "service": "Medicina general", "attending_id": e.UserID("medica@clinica.example")}})
	require.Equal(t, http.StatusCreated, code, out)
	w.encounter = out.(map[string]any)["id"].(string)

	srv := httptest.NewServer(w.fhir)
	t.Cleanup(srv.Close)
	w.dispatch = outbox.NewDispatcher(e.Pool, slog.New(slog.DiscardHandler), e.Clock.Now)
	interop.NewService(e.Pool, e.Encounters, e.Patients, e.Records, e.Access, interop.NewHTTPSender(srv.URL+"/fhir", "token-de-prueba"), e.Clock.Now).
		Register(w.dispatch)
	return w
}

func (w *world) post(t *testing.T, path string, body any) map[string]any {
	t.Helper()
	code, out := w.Do(testkit.Request{Method: "POST", Path: path, Token: w.doctor, Site: w.SiteID, Body: body})
	require.Less(t, code, 300, out)
	if out == nil {
		return nil
	}
	return out.(map[string]any)
}

func (w *world) signedNote(t *testing.T, reason string) string {
	n := w.post(t, "/v1/encounters/"+w.encounter+"/notes", map[string]any{
		"kind": "consultation", "content": map[string]string{"reason": reason},
		"diagnoses": []map[string]string{{"code": "R51X", "role": "principal", "type": "confirmed_new"}}})
	w.post(t, "/v1/notes/"+n["id"].(string)+"/sign", nil)
	return n["id"].(string)
}

func (w *world) run(t *testing.T) {
	t.Helper()
	_, err := w.dispatch.RunOnce(context.Background())
	require.NoError(t, err)
}

func narrative(t *testing.T, body []byte) string {
	var b struct {
		Entry []struct {
			Resource struct {
				ResourceType string `json:"resourceType"`
				Section      []struct {
					Text struct{ Div string } `json:"text"`
				} `json:"section"`
			} `json:"resource"`
		} `json:"entry"`
	}
	require.NoError(t, json.Unmarshal(body, &b))
	require.Equal(t, "Composition", b.Entry[0].Resource.ResourceType)
	return b.Entry[0].Resource.Section[0].Text.Div
}

func TestClosingAnEncounterSendsItsRDA(t *testing.T) {
	w := setup(t)
	original := w.signedNote(t, "Dolor de cabeza de tres días")
	fix := w.post(t, "/v1/notes/"+original+"/amend", map[string]any{
		"reason": "Se había registrado mal el tiempo de evolución", "content": map[string]string{"reason": "Dolor de cabeza de una semana"},
		"diagnoses": []map[string]string{{"code": "R51X", "role": "principal", "type": "confirmed_new"}}})
	w.post(t, "/v1/notes/"+fix["id"].(string)+"/sign", nil)
	w.post(t, "/v1/encounters/"+w.encounter+"/notes", map[string]any{"kind": "evolution", "content": map[string]string{"plan": "borrador sin firmar"}})

	w.run(t)
	assert.Zero(t, w.fhir.count(), "una atención abierta no genera RDA")

	w.post(t, "/v1/encounters/"+w.encounter+"/close", nil)
	w.run(t)
	require.Equal(t, 1, w.fhir.count())
	assert.Equal(t, "Bearer token-de-prueba", w.fhir.auth[0])

	div := narrative(t, w.fhir.received[0])
	assert.Contains(t, div, "una semana", "va la versión corregida")
	assert.NotContains(t, div, "tres días", "no va la versión reemplazada")
	assert.NotContains(t, div, "borrador", "los borradores no salen del hospital")

	var delivered bool
	require.NoError(t, w.Pool.QueryRow(context.Background(),
		`SELECT delivered_at IS NOT NULL FROM interop.documents WHERE encounter_id = $1`, w.encounter).Scan(&delivered))
	assert.True(t, delivered)
	assert.Subset(t, w.Actions(), []string{"interop.rda_built", "interop.rda_sent"})

	w.run(t)
	assert.Equal(t, 1, w.fhir.count(), "se envía una sola vez")
}

func TestRetriesSendTheSameDocument(t *testing.T) {
	w := setup(t)
	w.signedNote(t, "Dolor de cabeza")
	w.fhir.status = http.StatusServiceUnavailable
	w.post(t, "/v1/encounters/"+w.encounter+"/close", nil)
	w.run(t)
	require.Equal(t, 1, w.fhir.count())

	w.fhir.status = http.StatusOK
	w.Clock.Advance(outboxWait)
	w.run(t)
	require.Equal(t, 2, w.fhir.count())
	assert.JSONEq(t, string(w.fhir.received[0]), string(w.fhir.received[1]), "el reintento repite el mismo documento")
}

func TestRejectedDocumentsAreNotRetried(t *testing.T) {
	w := setup(t)
	w.signedNote(t, "Dolor de cabeza")
	w.fhir.status = http.StatusUnprocessableEntity
	w.post(t, "/v1/encounters/"+w.encounter+"/close", nil)
	w.run(t)
	w.Clock.Advance(outboxWait)
	w.run(t)
	assert.Equal(t, 1, w.fhir.count())

	var dead bool
	var lastError string
	require.NoError(t, w.Pool.QueryRow(context.Background(), `SELECT dead_at IS NOT NULL, last_error FROM platform.outbox`).Scan(&dead, &lastError))
	assert.True(t, dead)
	assert.NotContains(t, lastError, "Dolor", "el error guardado no lleva datos clínicos")
}

func TestSignedDocumentsCannotBeChanged(t *testing.T) {
	w := setup(t)
	w.signedNote(t, "Dolor de cabeza")
	w.post(t, "/v1/encounters/"+w.encounter+"/close", nil)
	w.run(t)
	ctx := context.Background()
	_, err := w.Pool.Exec(ctx, `UPDATE interop.documents SET body = '{}'`)
	assert.ErrorContains(t, err, "solo cambia al marcar su entrega")
	_, err = w.Pool.Exec(ctx, `UPDATE interop.documents SET delivered_at = now() + interval '1 day'`)
	assert.Error(t, err, "la entrega se marca una vez")
	_, err = w.Pool.Exec(ctx, `DELETE FROM interop.documents`)
	assert.ErrorContains(t, err, "no se borran")
}

func TestOutboxStatsNeedAuditPermission(t *testing.T) {
	w := setup(t)
	auditor := w.Staff("auditoria@clinica.example", access.InternalAudit)
	w.signedNote(t, "Dolor de cabeza")
	w.post(t, "/v1/encounters/"+w.encounter+"/close", nil)

	code, out := w.Do(testkit.Request{Method: "GET", Path: "/v1/interop/outbox", Token: auditor})
	require.Equal(t, http.StatusOK, code, out)
	assert.Equal(t, []any{map[string]any{"topic": "encounters.closed", "pending": float64(1), "sent": float64(0), "dead": float64(0)}}, out)

	code, _ = w.Do(testkit.Request{Method: "GET", Path: "/v1/interop/outbox", Token: w.doctor, Site: w.SiteID})
	assert.Equal(t, http.StatusForbidden, code)
}
