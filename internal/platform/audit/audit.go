// Package audit registra quién vio o cambió qué, en una bitácora de solo
// inserción encadenada por hash (migración 0002). Un evento se registra en la
// misma transacción que la operación auditada: si la operación se revierte,
// el evento también, y si el evento falla, la operación no ocurre.
package audit

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Execer es lo que necesita Record: una transacción o una conexión.
type Execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// Querier es lo que necesita Verify.
type Querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Event describe un acceso o un cambio. Nunca lleva datos clínicos: solo
// identificadores y, en el acceso de emergencia, la justificación del usuario.
type Event struct {
	ActorID      string // vacío: acción del sistema
	Action       string // "records.read", "auth.login", "patients.update"…
	ResourceType string // "clinical_note", "patient", "session"…
	ResourceID   string
	PatientID    string
	SiteID       string
	Reason       string
	RequestID    string
}

var (
	actionRe   = regexp.MustCompile(`^[a-z_]+\.[a-z_]+$`)
	resourceRe = regexp.MustCompile(`^[a-z_]+$`)
)

// Validate revisa el evento antes de tocar la base, con mensajes útiles para
// quien programa el módulo (la base vuelve a revisar lo mismo).
func (e Event) Validate() error {
	var errs []error
	if !actionRe.MatchString(e.Action) {
		errs = append(errs, fmt.Errorf("action %q debe tener la forma modulo.verbo", e.Action))
	}
	if !resourceRe.MatchString(e.ResourceType) {
		errs = append(errs, fmt.Errorf("resource_type %q inválido", e.ResourceType))
	}
	if len(e.ResourceID) > 100 {
		errs = append(errs, errors.New("resource_id supera 100 caracteres"))
	}
	if r := strings.TrimSpace(e.Reason); r != "" {
		if n := utf8.RuneCountInString(r); n < 10 || n > 500 {
			errs = append(errs, errors.New("la justificación debe tener entre 10 y 500 caracteres"))
		}
	}
	return errors.Join(errs...)
}

// Record agrega el evento a la cadena dentro de la transacción tx.
func Record(ctx context.Context, tx Execer, e Event) error {
	if err := e.Validate(); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO audit.events
		(actor_id, action, resource_type, resource_id, patient_id, site_id, reason, request_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		nullable(e.ActorID), e.Action, e.ResourceType, nullable(e.ResourceID), nullable(e.PatientID),
		nullable(e.SiteID), nullable(strings.TrimSpace(e.Reason)), nullable(e.RequestID))
	if err != nil {
		return fmt.Errorf("registrar evento de auditoría: %w", err)
	}
	return nil
}

// Verify recorre la cadena. Devuelve 0 si está íntegra o el seq del primer
// evento alterado, borrado o fuera de orden.
func Verify(ctx context.Context, q Querier) (int64, error) {
	var broken *int64
	if err := q.QueryRow(ctx, `SELECT audit.verify()`).Scan(&broken); err != nil {
		return 0, err
	}
	if broken == nil {
		return 0, nil
	}
	return *broken, nil
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// Entry es un evento tal como lo ve auditoría interna.
type Entry struct {
	Seq          int64     `json:"seq"`
	At           time.Time `json:"at"`
	ActorID      *string   `json:"actor_id"`
	Action       string    `json:"action"`
	ResourceType string    `json:"resource_type"`
	ResourceID   *string   `json:"resource_id"`
	PatientID    *string   `json:"patient_id"`
	SiteID       *string   `json:"site_id"`
	Reason       *string   `json:"reason"`
	RequestID    *string   `json:"request_id"`
}

// Filter acota la consulta. BeforeSeq pagina hacia atrás (0: desde el último).
type Filter struct {
	ActorID   string
	PatientID string
	Action    string
	BeforeSeq int64
	Limit     int
}

// Rows es lo que necesita List.
type Rows interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// List devuelve los eventos más recientes primero.
func List(ctx context.Context, q Rows, f Filter) ([]Entry, error) {
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	rows, err := q.Query(ctx, `SELECT seq, at, actor_id::text, action, resource_type, resource_id, patient_id::text, site_id::text, reason, request_id
		FROM audit.events
		WHERE ($1 = '' OR actor_id::text = $1) AND ($2 = '' OR patient_id::text = $2) AND ($3 = '' OR action = $3)
		  AND ($4 = 0 OR seq < $4)
		ORDER BY seq DESC LIMIT $5`, f.ActorID, f.PatientID, f.Action, f.BeforeSeq, f.Limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Entry, error) {
		var e Entry
		err := r.Scan(&e.Seq, &e.At, &e.ActorID, &e.Action, &e.ResourceType, &e.ResourceID, &e.PatientID, &e.SiteID, &e.Reason, &e.RequestID)
		return e, err
	})
}
