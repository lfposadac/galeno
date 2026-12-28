package scheduling

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/lfposadac/galeno/internal/platform/httpx"
)

// Appointment es una cita.
type Appointment struct {
	ID              string     `json:"id"`
	Patient         PatientRef `json:"patient"`
	BlockID         string     `json:"block_id"`
	ServiceID       string     `json:"service_id"`
	ServiceName     string     `json:"service_name"`
	RoomCode        string     `json:"room_code"`
	Practitioner    Person     `json:"practitioner"`
	StartsAt        time.Time  `json:"starts_at"`
	EndsAt          time.Time  `json:"ends_at"`
	Channel         string     `json:"channel"`
	RequestedAt     time.Time  `json:"requested_at"`
	DesiredDate     string     `json:"desired_date"`
	Status          string     `json:"status"`
	CancelReason    *string    `json:"cancel_reason"`
	CancelledBy     *string    `json:"cancelled_by"`
	RescheduledFrom *string    `json:"rescheduled_from"`
}

// PatientRef identifica al paciente en una lista de citas.
type PatientRef struct {
	ID             string `json:"id"`
	DocumentType   string `json:"document_type"`
	DocumentNumber string `json:"document_number"`
	FullName       string `json:"full_name"`
}

// BookInput asigna un cupo.
type BookInput struct {
	PatientID   string `json:"patient_id"`
	BlockID     string `json:"block_id"`
	StartsAt    string `json:"starts_at"`
	Channel     string `json:"channel"`
	DesiredDate string `json:"desired_date"`
}

const apptCols = `a.id, a.patient_id, a.block_id, sv.id, sv.name, r.code, b.practitioner_id, a.starts_at, a.ends_at, a.channel,
	a.requested_at, to_char(a.desired_date, 'YYYY-MM-DD'), a.status, a.cancel_reason, a.cancelled_by, a.rescheduled_from`

const apptFrom = ` FROM scheduling.appointments a
	JOIN scheduling.blocks b ON b.id = a.block_id
	JOIN scheduling.services sv ON sv.id = b.service_id
	JOIN scheduling.rooms r ON r.id = b.room_id`

func (s *Service) appointments(ctx context.Context, q pgx.Tx, where string, args ...any) ([]Appointment, error) {
	var rows pgx.Rows
	var err error
	sql := `SELECT ` + apptCols + apptFrom + ` WHERE ` + where + ` ORDER BY a.starts_at`
	if q != nil {
		rows, err = q.Query(ctx, sql, args...)
	} else {
		rows, err = s.db.Query(ctx, sql, args...)
	}
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Appointment, error) {
		var a Appointment
		err := r.Scan(&a.ID, &a.Patient.ID, &a.BlockID, &a.ServiceID, &a.ServiceName, &a.RoomCode, &a.Practitioner.ID, &a.StartsAt, &a.EndsAt,
			&a.Channel, &a.RequestedAt, &a.DesiredDate, &a.Status, &a.CancelReason, &a.CancelledBy, &a.RescheduledFrom)
		return a, err
	})
	if err != nil || len(out) == 0 {
		return out, err
	}
	ids := make([]string, len(out))
	for i, a := range out {
		ids[i] = a.Patient.ID
	}
	found, err := s.patients.Summaries(ctx, ids)
	if err != nil {
		return nil, err
	}
	names, err := s.names(ctx, principal(ctx).SiteID)
	for i := range out {
		p := found[out[i].Patient.ID]
		out[i].Patient = PatientRef{ID: out[i].Patient.ID, DocumentType: p.DocumentType, DocumentNumber: p.DocumentNumber, FullName: p.FullName}
		out[i].Practitioner.FullName = names[out[i].Practitioner.ID]
	}
	return out, err
}

func (s *Service) one(ctx context.Context, tx pgx.Tx, id string) (Appointment, error) {
	list, err := s.appointments(ctx, tx, `a.id = $1 AND b.site_id = $2`, id, principal(ctx).SiteID)
	if err == nil && len(list) == 0 {
		err = errNotFound
	}
	if err != nil {
		return Appointment{}, err
	}
	return list[0], nil
}

// Book asigna un cupo. requestedAt es la fecha de la solicitud (hoy, salvo en
// una reprogramación que pidió la institución, que conserva la original).
func (s *Service) Book(ctx context.Context, in BookInput) (Appointment, error) {
	var out Appointment
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		id, err := s.book(ctx, tx, in, s.now(), nil)
		if err != nil {
			return err
		}
		out, err = s.one(ctx, tx, id)
		return err
	})
	return out, err
}

func (s *Service) book(ctx context.Context, tx pgx.Tx, in BookInput, requestedAt time.Time, from *string) (string, error) {
	pr := principal(ctx)
	if !channels[in.Channel] {
		return "", bad("canal", "in_person, phone o web")
	}
	desired, err := time.ParseInLocation(time.DateOnly, in.DesiredDate, Bogota)
	if err != nil {
		return "", bad("fecha deseada", "La fecha que el paciente pidió, AAAA-MM-DD")
	}
	if desired.Before(dateOf(requestedAt)) {
		return "", bad("fecha deseada", "No puede ser anterior a la solicitud")
	}
	at, err := time.Parse(time.RFC3339, in.StartsAt)
	if err != nil {
		return "", bad("hora", "Fecha y hora RFC 3339 del cupo")
	}
	if !httpx.ValidUUID(in.PatientID) {
		return "", bad("paciente", "No existe")
	}
	found, err := s.patients.Summaries(ctx, []string{in.PatientID})
	if err != nil {
		return "", err
	}
	if _, ok := found[in.PatientID]; !ok {
		return "", bad("paciente", "No existe")
	}
	if !httpx.ValidUUID(in.BlockID) {
		return "", bad("cupo", "No existe en la sede")
	}
	var start, end time.Time
	var slot int
	err = tx.QueryRow(ctx, `SELECT starts_at, ends_at, slot_minutes FROM scheduling.blocks
		WHERE id = $1 AND site_id = $2 AND cancelled_at IS NULL FOR SHARE`, in.BlockID, pr.SiteID).Scan(&start, &end, &slot)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", bad("cupo", "No existe en la sede")
	}
	if err != nil {
		return "", err
	}
	step := time.Duration(slot) * time.Minute
	if at.Before(start) || !at.Before(end) || at.Sub(start)%step != 0 {
		return "", bad("cupo", "La hora no coincide con un cupo de la franja")
	}
	if !at.After(s.now()) {
		return "", bad("cupo", "Ese cupo ya pasó")
	}
	var id string
	err = tx.QueryRow(ctx, `INSERT INTO scheduling.appointments (block_id, patient_id, starts_at, ends_at, channel, requested_at, desired_date, rescheduled_from, booked_by, updated_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $9) RETURNING id`,
		in.BlockID, in.PatientID, at, at.Add(step), in.Channel, requestedAt, in.DesiredDate, from, pr.UserID).Scan(&id)
	switch {
	case isExclusion(err, "appointments_slot_free"):
		return "", httpx.Errf(http.StatusConflict, "Ese cupo ya está asignado", "Elige otro")
	case isExclusion(err, "appointments_patient_free"):
		return "", httpx.Errf(http.StatusConflict, "El paciente ya tiene una cita a esa hora", "")
	case err != nil:
		return "", err
	}
	return id, record(ctx, tx, "scheduling.book", "appointment", id, in.PatientID)
}

func dateOf(t time.Time) time.Time {
	l := t.In(Bogota)
	return time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, Bogota)
}

// CancelInput cancela una cita.
type CancelInput struct {
	Reason string `json:"reason"`
	By     string `json:"by"`
}

func (in *CancelInput) check() error {
	in.Reason = strings.TrimSpace(in.Reason)
	if n := utf8.RuneCountInString(in.Reason); n < 3 || n > 300 {
		return bad("motivo", "Entre 3 y 300 caracteres")
	}
	if in.By != "patient" && in.By != "institution" {
		return bad("quién cancela", "patient o institution")
	}
	return nil
}

// lockBooked bloquea una cita asignada de la sede.
func lockBooked(ctx context.Context, tx pgx.Tx, id string) (patientID string, requestedAt time.Time, desired string, err error) {
	var status string
	err = tx.QueryRow(ctx, `SELECT a.patient_id, a.requested_at, to_char(a.desired_date, 'YYYY-MM-DD'), a.status
		FROM scheduling.appointments a JOIN scheduling.blocks b ON b.id = a.block_id
		WHERE a.id = $1 AND b.site_id = $2 FOR UPDATE OF a`, id, principal(ctx).SiteID).Scan(&patientID, &requestedAt, &desired, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", requestedAt, "", errNotFound
	}
	if err == nil && status != "booked" {
		err = httpx.Errf(http.StatusConflict, "La cita ya no está asignada", "Estado: "+status)
	}
	return
}

func (s *Service) Cancel(ctx context.Context, id string, in CancelInput) (Appointment, error) {
	if !httpx.ValidUUID(id) {
		return Appointment{}, errNotFound
	}
	if err := in.check(); err != nil {
		return Appointment{}, err
	}
	var out Appointment
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		patientID, _, _, err := lockBooked(ctx, tx, id)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE scheduling.appointments SET status = 'cancelled', cancel_reason = $2, cancelled_by = $3,
			updated_at = now(), updated_by = $4 WHERE id = $1`, id, in.Reason, in.By, principal(ctx).UserID); err != nil {
			return err
		}
		if err := record(ctx, tx, "scheduling.cancel", "appointment", id, patientID); err != nil {
			return err
		}
		out, err = s.one(ctx, tx, id)
		return err
	})
	return out, err
}

// RescheduleInput mueve una cita a otro cupo.
type RescheduleInput struct {
	BlockID  string `json:"block_id"`
	StartsAt string `json:"starts_at"`
	By       string `json:"by"`
}

// Reschedule cancela la cita y asigna otra en un solo paso. Si la pide el
// paciente es una solicitud nueva; si la pide la institución, la oportunidad
// se sigue midiendo desde la solicitud original.
func (s *Service) Reschedule(ctx context.Context, id string, in RescheduleInput) (Appointment, error) {
	if !httpx.ValidUUID(id) {
		return Appointment{}, errNotFound
	}
	if in.By != "patient" && in.By != "institution" {
		return Appointment{}, bad("quién reprograma", "patient o institution")
	}
	var out Appointment
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		patientID, requestedAt, desired, err := lockBooked(ctx, tx, id)
		if err != nil {
			return err
		}
		var channel string
		if err := tx.QueryRow(ctx, `SELECT channel FROM scheduling.appointments WHERE id = $1`, id).Scan(&channel); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE scheduling.appointments SET status = 'cancelled', cancel_reason = 'Reprogramada', cancelled_by = $2,
			updated_at = now(), updated_by = $3 WHERE id = $1`, id, in.By, principal(ctx).UserID); err != nil {
			return err
		}
		if in.By == "patient" {
			requestedAt = s.now()
			if d := dateOf(requestedAt).Format(time.DateOnly); desired < d {
				desired = d
			}
		}
		newID, err := s.book(ctx, tx, BookInput{PatientID: patientID, BlockID: in.BlockID, StartsAt: in.StartsAt, Channel: channel, DesiredDate: desired}, requestedAt, &id)
		if err != nil {
			return err
		}
		out, err = s.one(ctx, tx, newID)
		return err
	})
	return out, err
}

// MarkAttendance registra si el paciente llegó. Se marca desde media hora antes.
func (s *Service) MarkAttendance(ctx context.Context, id, status string) (Appointment, error) {
	if !httpx.ValidUUID(id) {
		return Appointment{}, errNotFound
	}
	if status != "attended" && status != "no_show" {
		return Appointment{}, bad("asistencia", "attended o no_show")
	}
	var out Appointment
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		patientID, _, _, err := lockBooked(ctx, tx, id)
		if err != nil {
			return err
		}
		var starts time.Time
		if err := tx.QueryRow(ctx, `SELECT starts_at FROM scheduling.appointments WHERE id = $1`, id).Scan(&starts); err != nil {
			return err
		}
		if s.now().Before(starts.Add(-30 * time.Minute)) {
			return httpx.Errf(http.StatusConflict, "Todavía no es la hora de la cita", "La asistencia se marca desde media hora antes")
		}
		if _, err := tx.Exec(ctx, `UPDATE scheduling.appointments SET status = $2, updated_at = now(), updated_by = $3 WHERE id = $1`,
			id, status, principal(ctx).UserID); err != nil {
			return err
		}
		if err := record(ctx, tx, "scheduling.attendance", "appointment", id, patientID); err != nil {
			return err
		}
		out, err = s.one(ctx, tx, id)
		return err
	})
	return out, err
}

// Agenda lista las citas de la sede en un día, de todos o de un profesional.
// La lectura queda en la bitácora sin paciente: es una lista de trabajo.
func (s *Service) Agenda(ctx context.Context, day, practitionerID string) ([]Appointment, error) {
	start, end, err := dayRange(day, day)
	if err != nil {
		return nil, err
	}
	where, args := `b.site_id = $1 AND a.starts_at >= $2 AND a.starts_at < $3`, []any{principal(ctx).SiteID, start, end}
	if practitionerID != "" {
		if !httpx.ValidUUID(practitionerID) {
			return []Appointment{}, nil
		}
		where += ` AND b.practitioner_id = $4`
		args = append(args, practitionerID)
	}
	var out []Appointment
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if out, err = s.appointments(ctx, tx, where, args...); err != nil {
			return err
		}
		return record(ctx, tx, "scheduling.agenda_read", "agenda", day, "")
	})
	return out, err
}

// ForPatient lista las citas de un paciente en la sede.
func (s *Service) ForPatient(ctx context.Context, patientID string) ([]Appointment, error) {
	found, err := s.patients.Summaries(ctx, []string{patientID})
	if err != nil {
		return nil, err
	}
	if _, ok := found[patientID]; !ok {
		return nil, errNotFound
	}
	var out []Appointment
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if out, err = s.appointments(ctx, tx, `a.patient_id = $1 AND b.site_id = $2`, patientID, principal(ctx).SiteID); err != nil {
			return err
		}
		return record(ctx, tx, "scheduling.read", "patient", patientID, patientID)
	})
	return out, err
}

// UnmetInput registra un pedido que no se pudo agendar.
type UnmetInput struct {
	PatientID   string `json:"patient_id"`
	ServiceID   string `json:"service_id"`
	Channel     string `json:"channel"`
	DesiredDate string `json:"desired_date"`
}

func (s *Service) RecordUnmet(ctx context.Context, in UnmetInput) error {
	if !channels[in.Channel] {
		return bad("canal", "in_person, phone o web")
	}
	if _, err := time.Parse(time.DateOnly, in.DesiredDate); err != nil {
		return bad("fecha deseada", "Formato AAAA-MM-DD")
	}
	if !httpx.ValidUUID(in.PatientID) {
		return bad("paciente", "No existe")
	}
	found, err := s.patients.Summaries(ctx, []string{in.PatientID})
	if err != nil {
		return err
	}
	if _, ok := found[in.PatientID]; !ok {
		return bad("paciente", "No existe")
	}
	pr := principal(ctx)
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var ok bool
		if !httpx.ValidUUID(in.ServiceID) {
			return bad("servicio", "No existe en la sede")
		}
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM scheduling.services WHERE id = $1 AND site_id = $2)`, in.ServiceID, pr.SiteID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return bad("servicio", "No existe en la sede")
		}
		var id string
		if err := tx.QueryRow(ctx, `INSERT INTO scheduling.unmet_demand (site_id, service_id, patient_id, channel, desired_date, recorded_by)
			VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`, pr.SiteID, in.ServiceID, in.PatientID, in.Channel, in.DesiredDate, pr.UserID).Scan(&id); err != nil {
			return err
		}
		return record(ctx, tx, "scheduling.unmet", "unmet_demand", id, in.PatientID)
	})
}

// OpportunityRow son las cifras de un servicio en un mes: las del art. 3 de la
// Res. 1552 de 2013 y las de cumplimiento.
type OpportunityRow struct {
	ServiceID           string   `json:"service_id"`
	ServiceName         string   `json:"service_name"`
	Assigned            int      `json:"assigned"`
	DaysFromRequest     int      `json:"days_from_request"`
	DaysFromDesired     int      `json:"days_from_desired"`
	AvgDaysFromRequest  *float64 `json:"avg_days_from_request"`
	AvgDaysFromDesired  *float64 `json:"avg_days_from_desired"`
	MinDays             *int     `json:"min_days"`
	MaxDays             *int     `json:"max_days"`
	HoursOffered        float64  `json:"hours_offered"`
	Attended            int      `json:"attended"`
	NoShow              int      `json:"no_show"`
	CancelledByPatient  int      `json:"cancelled_by_patient"`
	CancelledByProvider int      `json:"cancelled_by_institution"`
	Unmet               int      `json:"unmet"`
}

// Opportunity calcula las cifras del mes (AAAA-MM) para la sede. Las citas se
// cuentan por la fecha en que se asignaron; los días, en fechas de Colombia.
func (s *Service) Opportunity(ctx context.Context, month string) ([]OpportunityRow, error) {
	m, err := time.ParseInLocation("2006-01", month, Bogota)
	if err != nil {
		return nil, bad("mes", "Formato AAAA-MM")
	}
	from, to := m, m.AddDate(0, 1, 0)
	rows, err := s.db.Query(ctx, `
		SELECT sv.id, sv.name,
			count(a.id)::int,
			COALESCE(sum(a.starts_at::date - a.requested_at::date), 0)::int,
			COALESCE(sum(a.starts_at::date - a.desired_date), 0)::int,
			min(a.starts_at::date - a.requested_at::date), max(a.starts_at::date - a.requested_at::date),
			COALESCE((SELECT sum(extract(epoch FROM b2.ends_at - b2.starts_at)) / 3600 FROM scheduling.blocks b2
				WHERE b2.service_id = sv.id AND b2.cancelled_at IS NULL AND b2.starts_at >= $2 AND b2.starts_at < $3), 0)::float8,
			count(a.id) FILTER (WHERE a.status = 'attended')::int,
			count(a.id) FILTER (WHERE a.status = 'no_show')::int,
			count(a.id) FILTER (WHERE a.status = 'cancelled' AND a.cancelled_by = 'patient')::int,
			count(a.id) FILTER (WHERE a.status = 'cancelled' AND a.cancelled_by = 'institution')::int,
			(SELECT count(*) FROM scheduling.unmet_demand u WHERE u.service_id = sv.id AND u.recorded_at >= $2 AND u.recorded_at < $3)::int
		FROM scheduling.services sv
		LEFT JOIN scheduling.blocks b ON b.service_id = sv.id
		LEFT JOIN scheduling.appointments a ON a.block_id = b.id AND a.booked_at >= $2 AND a.booked_at < $3
		WHERE sv.site_id = $1
		GROUP BY sv.id, sv.name ORDER BY sv.name`, principal(ctx).SiteID, from, to)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (OpportunityRow, error) {
		var o OpportunityRow
		err := r.Scan(&o.ServiceID, &o.ServiceName, &o.Assigned, &o.DaysFromRequest, &o.DaysFromDesired, &o.MinDays, &o.MaxDays,
			&o.HoursOffered, &o.Attended, &o.NoShow, &o.CancelledByPatient, &o.CancelledByProvider, &o.Unmet)
		if o.Assigned > 0 {
			a, b := float64(o.DaysFromRequest)/float64(o.Assigned), float64(o.DaysFromDesired)/float64(o.Assigned)
			o.AvgDaysFromRequest, o.AvgDaysFromDesired = &a, &b
		}
		return o, err
	})
}
