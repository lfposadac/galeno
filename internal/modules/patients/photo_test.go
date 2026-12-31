package patients_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lfposadac/galeno/internal/modules/access"
	"github.com/lfposadac/galeno/internal/testkit"
)

// sendRaw envía un cuerpo binario (la API de pruebas solo manda JSON).
func sendRaw(e *testkit.Env, method, path, token, site, contentType string, body []byte) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	req.RemoteAddr = "192.0.2.30:1234"
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Site-ID", site)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	rec := httptest.NewRecorder()
	e.Handler.ServeHTTP(rec, req)
	return rec
}

func samplePhoto(t *testing.T, w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x % 256), uint8(y % 256), 120, 255})
		}
	}
	var b bytes.Buffer
	require.NoError(t, jpeg.Encode(&b, img, nil))
	return b.Bytes()
}

func TestPatientPhoto(t *testing.T) {
	e := testkit.New(t)
	adm := e.Staff("admisiones@clinica.example", access.Admissions)
	doctor := e.Staff("medica@clinica.example", access.Doctor)
	id := register(t, e, adm, ana())["id"].(string)
	path := "/v1/patients/" + id + "/photo"

	rec := sendRaw(e, "GET", path, doctor, e.SiteID, "", nil)
	assert.Equal(t, http.StatusNotFound, rec.Code, "todavía no hay foto")

	rec = sendRaw(e, "PUT", path, adm, e.SiteID, "image/jpeg", samplePhoto(t, 1200, 900))
	assert.Equal(t, http.StatusConflict, rec.Code, "sin autorización del paciente no hay foto")
	consent(t, e, adm, id, true)
	rec = sendRaw(e, "PUT", path, adm, e.SiteID, "image/jpeg", samplePhoto(t, 1200, 900))
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	assert.Equal(t, "patients.photo_set", e.LastAction())

	code, out := e.Do(testkit.Request{Method: "GET", Path: "/v1/patients/" + id, Token: doctor, Site: e.SiteID})
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, true, out.(map[string]any)["has_photo"])
	code, out = e.Do(testkit.Request{Method: "GET", Path: "/v1/patients?document_type=CC&document_number=1000000001", Token: doctor, Site: e.SiteID})
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, true, out.([]any)[0].(map[string]any)["has_photo"])

	rec = sendRaw(e, "GET", path, doctor, e.SiteID, "", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "image/jpeg", rec.Header().Get("Content-Type"))
	assert.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"))
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(rec.Body.Bytes()))
	require.NoError(t, err)
	assert.Equal(t, [2]int{480, 360}, [2]int{cfg.Width, cfg.Height}, "se guarda reducida")
	assert.Equal(t, "patients.photo_read", e.LastAction(), "quien mira la foto queda en la bitácora")

	rec = sendRaw(e, "DELETE", path, adm, e.SiteID, "", nil)
	assert.Equal(t, http.StatusNoContent, rec.Code)
	rec = sendRaw(e, "GET", path, doctor, e.SiteID, "", nil)
	assert.Equal(t, http.StatusNotFound, rec.Code)
	assert.Equal(t, "patients.photo_delete", lastActionBefore(t, e, "patients.photo_delete"))
}

func consent(t *testing.T, e *testkit.Env, token, id string, granted bool) {
	t.Helper()
	code, out := e.Do(testkit.Request{Method: "POST", Path: "/v1/patients/" + id + "/consents", Token: token, Site: e.SiteID,
		Body: map[string]any{"purpose": "photo", "granted": granted}})
	require.Equal(t, http.StatusCreated, code, out)
}

func TestRevokingPhotoConsentDeletesThePhoto(t *testing.T) {
	e := testkit.New(t)
	adm := e.Staff("admisiones@clinica.example", access.Admissions)
	id := register(t, e, adm, ana())["id"].(string)
	path := "/v1/patients/" + id + "/photo"
	consent(t, e, adm, id, true)
	require.Equal(t, http.StatusNoContent, sendRaw(e, "PUT", path, adm, e.SiteID, "image/jpeg", samplePhoto(t, 200, 200)).Code)

	consent(t, e, adm, id, false)
	assert.Equal(t, http.StatusNotFound, sendRaw(e, "GET", path, adm, e.SiteID, "", nil).Code, "revocar la autorización borra la foto")
	assert.Equal(t, http.StatusConflict, sendRaw(e, "PUT", path, adm, e.SiteID, "image/jpeg", samplePhoto(t, 200, 200)).Code)
	var n int
	require.NoError(t, e.Pool.QueryRow(context.Background(), `SELECT count(*) FROM patients.photos`).Scan(&n))
	assert.Zero(t, n)
}

func lastActionBefore(t *testing.T, e *testkit.Env, action string) string {
	var got string
	require.NoError(t, e.Pool.QueryRow(context.Background(), `SELECT action FROM audit.events WHERE action = $1 ORDER BY seq DESC LIMIT 1`, action).Scan(&got))
	return got
}

func TestPatientPhotoRejectsAbuse(t *testing.T) {
	e := testkit.New(t)
	adm := e.Staff("admisiones@clinica.example", access.Admissions)
	doctor := e.Staff("medica@clinica.example", access.Doctor)
	accountant := e.Staff("contador@clinica.example", access.Accounting)
	id := register(t, e, adm, ana())["id"].(string)
	path := "/v1/patients/" + id + "/photo"
	photo := samplePhoto(t, 300, 300)
	consent(t, e, adm, id, true)

	assert.Equal(t, http.StatusForbidden, sendRaw(e, "PUT", path, doctor, e.SiteID, "image/jpeg", photo).Code, "la foto la toma admisiones")
	assert.Equal(t, http.StatusForbidden, sendRaw(e, "PUT", path, e.Admin, e.SiteID, "image/jpeg", photo).Code)
	require.Equal(t, http.StatusNoContent, sendRaw(e, "PUT", path, adm, e.SiteID, "image/jpeg", photo).Code)
	assert.Equal(t, http.StatusForbidden, sendRaw(e, "GET", path, accountant, e.SiteID, "", nil).Code, "contabilidad no ve pacientes")
	assert.Equal(t, http.StatusBadRequest, sendRaw(e, "GET", path, doctor, "", "", nil).Code, "sin sede no hay acceso")

	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`)
	assert.Equal(t, http.StatusUnsupportedMediaType, sendRaw(e, "PUT", path, adm, e.SiteID, "image/svg+xml", svg).Code)
	assert.Equal(t, http.StatusUnsupportedMediaType, sendRaw(e, "PUT", path, adm, e.SiteID, "image/jpeg", svg).Code,
		"el tipo declarado no basta: se revisa el contenido")
	big := append(append([]byte{}, photo...), bytes.Repeat([]byte{0}, 5<<20)...)
	assert.Equal(t, http.StatusRequestEntityTooLarge, sendRaw(e, "PUT", path, adm, e.SiteID, "image/jpeg", big).Code)

	other := "/v1/patients/6f1c1a52-0000-4000-8000-000000000099/photo"
	assert.Equal(t, http.StatusNotFound, sendRaw(e, "PUT", other, adm, e.SiteID, "image/jpeg", photo).Code)
	assert.Equal(t, http.StatusNotFound, sendRaw(e, "GET", "/v1/patients/no-es-un-id/photo", doctor, e.SiteID, "", nil).Code)

	// La foto rechazada no reemplazó la buena.
	rec := sendRaw(e, "GET", path, doctor, e.SiteID, "", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	got, _ := io.ReadAll(rec.Body)
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(got))
	require.NoError(t, err)
	assert.Equal(t, 300, cfg.Width)
}
