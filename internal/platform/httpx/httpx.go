// Package httpx reúne lo que todo módulo HTTP necesita: errores en formato
// RFC 9457, JSON estricto y el ID de la petición. Ningún detalle interno sale
// al cliente: los errores inesperados se registran y responden 500 sin texto.
package httpx

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"regexp"
)

// Problem es un error en formato RFC 9457 (application/problem+json).
type Problem struct {
	Type     string `json:"type"`
	Title    string `json:"title"`
	Status   int    `json:"status"`
	Detail   string `json:"detail,omitempty"`
	Instance string `json:"instance,omitempty"`
}

// Error es un error con un mensaje apto para el usuario.
type Error struct {
	Status int
	Title  string
	Detail string
}

func (e *Error) Error() string { return e.Title + ": " + e.Detail }

// Errf crea un error de usuario.
func Errf(status int, title, detail string) error {
	return &Error{Status: status, Title: title, Detail: detail}
}

// WriteProblem responde un problema RFC 9457 con el ID de la petición.
func WriteProblem(w http.ResponseWriter, r *http.Request, status int, title, detail string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(Problem{Type: "about:blank", Title: title, Status: status, Detail: detail, Instance: RequestID(r.Context())})
}

// Fail traduce un error a su respuesta. Los errores de usuario salen tal cual;
// cualquier otro se registra (sin el cuerpo de la petición) y sale como 500.
func Fail(w http.ResponseWriter, r *http.Request, log *slog.Logger, err error) {
	var e *Error
	if errors.As(err, &e) {
		WriteProblem(w, r, e.Status, e.Title, e.Detail)
		return
	}
	log.ErrorContext(r.Context(), "error interno", "err", err, "route", r.Pattern, "request_id", RequestID(r.Context()))
	WriteProblem(w, r, http.StatusInternalServerError, "Error interno", "")
}

// WriteJSON responde un objeto JSON.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// Decode lee JSON estricto: campos desconocidos y contenido al final son error.
func Decode(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return Errf(http.StatusRequestEntityTooLarge, "Cuerpo demasiado grande", "")
		}
		return Errf(http.StatusBadRequest, "JSON inválido", "Revisa el formato y los nombres de los campos")
	}
	if dec.Decode(&struct{}{}) != io.EOF {
		return Errf(http.StatusBadRequest, "JSON inválido", "Hay contenido después del objeto")
	}
	return nil
}

type ctxKey int

const requestIDKey ctxKey = iota

// RequestID devuelve el ID de la petición (cabecera X-Request-ID).
func RequestID(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey).(string)
	return id
}

// WithRequestID guarda el ID de la petición en el contexto.
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDKey, id)
}

var uuidRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// ValidUUID dice si s es un UUID en minúsculas (como los genera PostgreSQL).
func ValidUUID(s string) bool { return uuidRe.MatchString(s) }

// PathID lee un UUID de la ruta; si no es válido responde 404, como si no existiera.
func PathID(r *http.Request, name string) (string, error) {
	id := r.PathValue(name)
	if !ValidUUID(id) {
		return "", Errf(http.StatusNotFound, "No encontrado", "")
	}
	return id, nil
}
