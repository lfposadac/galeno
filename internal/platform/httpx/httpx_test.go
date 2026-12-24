package httpx

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecodeIsStrict(t *testing.T) {
	type body struct {
		Name string `json:"name"`
	}
	cases := map[string]struct {
		in     string
		status int
	}{
		"válido":            {`{"name":"x"}`, 0},
		"campo desconocido": {`{"name":"x","tenant":"otro"}`, http.StatusBadRequest},
		"basura al final":   {`{"name":"x"} {}`, http.StatusBadRequest},
		"no es JSON":        {`name=x`, http.StatusBadRequest},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "/", strings.NewReader(tc.in))
			var b body
			err := Decode(r, &b)
			if tc.status == 0 {
				require.NoError(t, err)
				return
			}
			var e *Error
			require.ErrorAs(t, err, &e)
			assert.Equal(t, tc.status, e.Status)
		})
	}
}

func TestDecodeRejectsOversizedBodies(t *testing.T) {
	h := BodyLimit(16, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var v map[string]string
		err := Decode(r, &v)
		var e *Error
		require.ErrorAs(t, err, &e)
		w.WriteHeader(e.Status)
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/", strings.NewReader(`{"name":"`+strings.Repeat("x", 64)+`"}`)))
	assert.Equal(t, http.StatusRequestEntityTooLarge, rec.Code)
}

func TestFailHidesInternalErrors(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logs, nil))
	r := httptest.NewRequest("GET", "/", nil).WithContext(WithRequestID(t.Context(), "req-12345678"))

	rec := httptest.NewRecorder()
	Fail(rec, r, log, errors.New("pq: relation clinical.notes does not exist"))
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.NotContains(t, rec.Body.String(), "clinical.notes")
	assert.Contains(t, logs.String(), "clinical.notes", "el detalle queda en el log del servidor")

	rec = httptest.NewRecorder()
	Fail(rec, r, log, Errf(http.StatusConflict, "Cama ocupada", "Elige otra cama"))
	var p Problem
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &p))
	assert.Equal(t, Problem{Type: "about:blank", Title: "Cama ocupada", Status: 409, Detail: "Elige otra cama", Instance: "req-12345678"}, p)
}

func TestRequestIDAcceptsOnlySafeIDs(t *testing.T) {
	var seen string
	h := RequestIDs(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { seen = RequestID(r.Context()) }))

	for in, keep := range map[string]bool{"req-12345678": true, "corto": false, "<script>alert(1)</script>": false, strings.Repeat("a", 65): false} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("X-Request-ID", in)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if keep {
			assert.Equal(t, in, seen)
		} else {
			assert.NotEqual(t, in, seen)
			assert.Len(t, seen, 24)
		}
		assert.Equal(t, seen, rec.Header().Get("X-Request-ID"))
	}
}

func TestRecoverAnswers500WithoutDetails(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	h := Recover(log, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("paciente 123 sin cama") }))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.NotContains(t, rec.Body.String(), "paciente")
}
