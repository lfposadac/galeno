package interop

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lfposadac/galeno/internal/modules/access"
	"github.com/lfposadac/galeno/internal/modules/encounters"
	"github.com/lfposadac/galeno/internal/modules/patients"
	"github.com/lfposadac/galeno/internal/modules/records"
	"github.com/lfposadac/galeno/internal/platform/audit"
	"github.com/lfposadac/galeno/internal/platform/outbox"
)

// Fuentes: las interfaces de los demás módulos que usa el RDA.
type (
	EncounterSource interface {
		Get(ctx context.Context, id string) (encounters.Encounter, error)
		PractitionerOf(ctx context.Context, userID string) (*encounters.Practitioner, error)
	}
	PatientSource interface {
		ForExport(ctx context.Context, id string) (patients.Patient, error)
	}
	NoteSource interface {
		CurrentSigned(ctx context.Context, encounterID string) ([]records.Note, error)
	}
	OrganizationSource interface {
		Organization(ctx context.Context, siteID string) (access.Organization, error)
	}
)

type Service struct {
	db     *pgxpool.Pool
	enc    EncounterSource
	pat    PatientSource
	notes  NoteSource
	org    OrganizationSource
	sender Sender // nil: el documento se guarda y queda listo para enviar
	now    func() time.Time
	newID  IDs
}

func NewService(db *pgxpool.Pool, enc EncounterSource, pat PatientSource, notes NoteSource, org OrganizationSource,
	sender Sender, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{db: db, enc: enc, pat: pat, notes: notes, org: org, sender: sender, now: now, newID: NewUUID}
}

// ErrNotClosed: el RDA solo se arma de una atención cerrada.
var ErrNotClosed = errors.New("la atención no está cerrada")

func (s *Service) source(ctx context.Context, encounterID string) (Source, error) {
	var src Source
	var err error
	if src.Encounter, err = s.enc.Get(ctx, encounterID); err != nil {
		return src, err
	}
	if src.Encounter.Status != "closed" {
		return src, ErrNotClosed
	}
	if src.Patient, err = s.pat.ForExport(ctx, src.Encounter.PatientID); err != nil {
		return src, err
	}
	if src.Organization, err = s.org.Organization(ctx, src.Encounter.SiteID); err != nil {
		return src, err
	}
	if src.Notes, err = s.notes.CurrentSigned(ctx, encounterID); err != nil {
		return src, err
	}
	src.Practitioners = map[string]*encounters.Practitioner{}
	for _, n := range src.Notes {
		if _, ok := src.Practitioners[n.AuthorID]; ok {
			continue
		}
		if src.Practitioners[n.AuthorID], err = s.enc.PractitionerOf(ctx, n.AuthorID); err != nil {
			return src, err
		}
	}
	return src, nil
}

// document devuelve el RDA guardado de la atención, o lo arma y lo guarda.
// Así cada reintento envía exactamente el mismo documento.
func (s *Service) document(ctx context.Context, encounterID string) (id string, body []byte, delivered bool, err error) {
	var deliveredAt *time.Time
	err = s.db.QueryRow(ctx, `SELECT id, body, delivered_at FROM interop.documents WHERE kind = 'rda' AND encounter_id = $1`, encounterID).
		Scan(&id, &body, &deliveredAt)
	if err == nil {
		return id, body, deliveredAt != nil, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", nil, false, err
	}
	src, err := s.source(ctx, encounterID)
	if errors.Is(err, ErrNotClosed) {
		return "", nil, false, errors.Join(outbox.ErrPermanent, err)
	}
	if err != nil {
		return "", nil, false, err
	}
	if body, err = json.Marshal(Assemble(src, s.now(), s.newID)); err != nil {
		return "", nil, false, errors.Join(outbox.ErrPermanent, err)
	}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `INSERT INTO interop.documents (kind, encounter_id, patient_id, body, created_at)
			VALUES ('rda', $1, $2, $3, $4) RETURNING id`, encounterID, src.Encounter.PatientID, body, s.now()).Scan(&id)
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{Action: "interop.rda_built", ResourceType: "clinical_document",
			ResourceID: id, PatientID: src.Encounter.PatientID, SiteID: src.Encounter.SiteID})
	})
	return id, body, false, err
}

// HandleClosed es el manejador del evento encounters.closed.
func (s *Service) HandleClosed(ctx context.Context, encounterID string) error {
	id, body, delivered, err := s.document(ctx, encounterID)
	if err != nil || delivered || s.sender == nil {
		return err
	}
	if err := s.sender.Send(ctx, body); err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var patient string
		err := tx.QueryRow(ctx, `UPDATE interop.documents SET delivered_at = $2, destination = $3 WHERE id = $1 RETURNING patient_id`,
			id, s.now(), s.sender.Destination()).Scan(&patient)
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{Action: "interop.rda_sent", ResourceType: "clinical_document",
			ResourceID: id, PatientID: patient})
	})
}

// Register conecta el servicio con el despachador del outbox.
func (s *Service) Register(d *outbox.Dispatcher) {
	d.Handle(encounters.TopicClosed, s.HandleClosed)
}
