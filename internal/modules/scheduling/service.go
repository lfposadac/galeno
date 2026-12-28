// Package scheduling maneja la consulta externa: servicios, consultorios,
// agendas de los profesionales, citas y demanda insatisfecha, con los
// indicadores de oportunidad de la Res. 1552 de 2013.
package scheduling

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"
	_ "time/tzdata" // la hora de Colombia, aunque el sistema no tenga la base de zonas
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lfposadac/galeno/internal/modules/access"
	"github.com/lfposadac/galeno/internal/modules/patients"
	"github.com/lfposadac/galeno/internal/platform/audit"
	"github.com/lfposadac/galeno/internal/platform/httpx"
)

// Bogota es la zona de las agendas: un bloque de 8:00 a 12:00 es hora de Colombia.
var Bogota = func() *time.Location {
	l, err := time.LoadLocation("America/Bogota")
	if err != nil {
		panic(err)
	}
	return l
}()

// Patients es lo que las citas necesitan del índice de pacientes.
type Patients interface {
	Summaries(ctx context.Context, ids []string) (map[string]patients.Summary, error)
}

// Clinicians dice quién atiende en una sede.
type Clinicians interface {
	Clinicians(ctx context.Context, siteID string) ([]access.Clinician, error)
}

type Service struct {
	db         *pgxpool.Pool
	patients   Patients
	clinicians Clinicians
	now        func() time.Time
}

func NewService(db *pgxpool.Pool, p Patients, c Clinicians, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{db: db, patients: p, clinicians: c, now: now}
}

func bad(field, detail string) error {
	return httpx.Errf(http.StatusBadRequest, "Dato inválido: "+field, detail)
}

var (
	errNotFound = httpx.Errf(http.StatusNotFound, "No encontrado", "")
	repsCodeRe  = regexp.MustCompile(`^[0-9]{3,4}$`)
	roomCodeRe  = regexp.MustCompile(`^[A-Z0-9-]{1,12}$`)
	clockRe     = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)
	channels    = map[string]bool{"in_person": true, "phone": true, "web": true}
)

func record(ctx context.Context, tx pgx.Tx, action, resourceType, resourceID, patientID string) error {
	pr, _ := httpx.PrincipalFrom(ctx)
	return audit.Record(ctx, tx, audit.Event{ActorID: pr.UserID, Action: action, ResourceType: resourceType,
		ResourceID: resourceID, PatientID: patientID, SiteID: pr.SiteID, RequestID: httpx.RequestID(ctx)})
}

func principal(ctx context.Context) httpx.Principal {
	pr, _ := httpx.PrincipalFrom(ctx)
	return pr
}

func isExclusion(err error, constraint string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23P01" && pgErr.ConstraintName == constraint
}

func isUnique(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// ---------- servicios y consultorios ----------

// ClinicService es un servicio de consulta externa de la sede.
type ClinicService struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	RepsCode *string `json:"reps_code"`
	Active   bool    `json:"active"`
}

type ServiceInput struct {
	Name     string  `json:"name"`
	RepsCode *string `json:"reps_code"`
}

func (s *Service) Services(ctx context.Context) ([]ClinicService, error) {
	rows, err := s.db.Query(ctx, `SELECT id, name, reps_code, active FROM scheduling.services WHERE site_id = $1 ORDER BY active DESC, name`,
		principal(ctx).SiteID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[ClinicService])
}

func (s *Service) CreateService(ctx context.Context, in ServiceInput) (ClinicService, error) {
	in.Name = strings.TrimSpace(in.Name)
	if n := utf8.RuneCountInString(in.Name); n < 2 || n > 120 {
		return ClinicService{}, bad("nombre", "Entre 2 y 120 caracteres")
	}
	if in.RepsCode != nil {
		c := strings.TrimSpace(*in.RepsCode)
		if c == "" {
			in.RepsCode = nil
		} else if !repsCodeRe.MatchString(c) {
			return ClinicService{}, bad("código REPS", "El código del servicio habilitado: 3 o 4 dígitos")
		} else {
			in.RepsCode = &c
		}
	}
	var out ClinicService
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `INSERT INTO scheduling.services (site_id, name, reps_code, created_by) VALUES ($1, $2, $3, $4)
			RETURNING id, name, reps_code, active`, principal(ctx).SiteID, in.Name, in.RepsCode, principal(ctx).UserID).
			Scan(&out.ID, &out.Name, &out.RepsCode, &out.Active)
		if isUnique(err) {
			return httpx.Errf(http.StatusConflict, "Ya existe un servicio con ese nombre en la sede", "")
		}
		if err != nil {
			return err
		}
		return record(ctx, tx, "scheduling.service_create", "service", out.ID, "")
	})
	return out, err
}

// Room es un consultorio.
type Room struct {
	ID     string `json:"id"`
	Code   string `json:"code"`
	Name   string `json:"name"`
	Active bool   `json:"active"`
}

type RoomInput struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

func (s *Service) Rooms(ctx context.Context) ([]Room, error) {
	rows, err := s.db.Query(ctx, `SELECT id, code, name, active FROM scheduling.rooms WHERE site_id = $1 ORDER BY active DESC, code`,
		principal(ctx).SiteID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Room])
}

func (s *Service) CreateRoom(ctx context.Context, in RoomInput) (Room, error) {
	in.Code = strings.ToUpper(strings.TrimSpace(in.Code))
	in.Name = strings.TrimSpace(in.Name)
	if !roomCodeRe.MatchString(in.Code) {
		return Room{}, bad("código", "1 a 12 letras, números o guiones")
	}
	if n := utf8.RuneCountInString(in.Name); n < 2 || n > 80 {
		return Room{}, bad("nombre", "Entre 2 y 80 caracteres")
	}
	var out Room
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `INSERT INTO scheduling.rooms (site_id, code, name, created_by) VALUES ($1, $2, $3, $4)
			RETURNING id, code, name, active`, principal(ctx).SiteID, in.Code, in.Name, principal(ctx).UserID).
			Scan(&out.ID, &out.Code, &out.Name, &out.Active)
		if isUnique(err) {
			return httpx.Errf(http.StatusConflict, "Ya existe un consultorio con ese código en la sede", "")
		}
		if err != nil {
			return err
		}
		return record(ctx, tx, "scheduling.room_create", "room", out.ID, "")
	})
	return out, err
}

// ---------- agendas ----------

// Block es una franja de agenda.
type Block struct {
	ID           string    `json:"id"`
	ServiceID    string    `json:"service_id"`
	ServiceName  string    `json:"service_name"`
	RoomCode     string    `json:"room_code"`
	Practitioner Person    `json:"practitioner"`
	StartsAt     time.Time `json:"starts_at"`
	EndsAt       time.Time `json:"ends_at"`
	SlotMinutes  int       `json:"slot_minutes"`
	Booked       int       `json:"booked"`
	Capacity     int       `json:"capacity"`
}

// Person es un profesional en una agenda o cita.
type Person struct {
	ID       string `json:"id"`
	FullName string `json:"full_name"`
}

// BlocksInput abre la agenda de un profesional en un rango de fechas, los
// días de la semana indicados (1 lunes … 7 domingo), de start a end.
type BlocksInput struct {
	ServiceID      string `json:"service_id"`
	RoomID         string `json:"room_id"`
	PractitionerID string `json:"practitioner_id"`
	From           string `json:"from"`
	To             string `json:"to"`
	Weekdays       []int  `json:"weekdays"`
	Start          string `json:"start"`
	End            string `json:"end"`
	SlotMinutes    int    `json:"slot_minutes"`
}

const maxAgendaDays = 92

// spans calcula las franjas de un BlocksInput en hora de Colombia. No toca la base.
func (in BlocksInput) spans() ([][2]time.Time, error) {
	from, err := time.ParseInLocation(time.DateOnly, in.From, Bogota)
	if err != nil {
		return nil, bad("desde", "Formato AAAA-MM-DD")
	}
	to, err := time.ParseInLocation(time.DateOnly, in.To, Bogota)
	if err != nil {
		return nil, bad("hasta", "Formato AAAA-MM-DD")
	}
	if to.Before(from) || to.Sub(from) > (maxAgendaDays-1)*24*time.Hour {
		return nil, bad("hasta", "El rango va de 1 a 92 días")
	}
	if !clockRe.MatchString(in.Start) || !clockRe.MatchString(in.End) || in.End <= in.Start {
		return nil, bad("horario", "Hora de inicio y de fin en formato HH:MM, el fin después del inicio")
	}
	if in.SlotMinutes < 5 || in.SlotMinutes > 240 {
		return nil, bad("duración del cupo", "Entre 5 y 240 minutos")
	}
	days := map[time.Weekday]bool{}
	for _, d := range in.Weekdays {
		if d < 1 || d > 7 {
			return nil, bad("días", "1 (lunes) a 7 (domingo)")
		}
		days[time.Weekday(d%7)] = true
	}
	if len(days) == 0 {
		return nil, bad("días", "Elige al menos un día de la semana")
	}
	sh, sm := clock(in.Start)
	eh, em := clock(in.End)
	length := time.Duration((eh*60+em)-(sh*60+sm)) * time.Minute
	if length%(time.Duration(in.SlotMinutes)*time.Minute) != 0 {
		return nil, bad("duración del cupo", "La franja debe partirse en cupos enteros")
	}
	var out [][2]time.Time
	for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
		if !days[d.Weekday()] {
			continue
		}
		start := time.Date(d.Year(), d.Month(), d.Day(), sh, sm, 0, 0, Bogota)
		out = append(out, [2]time.Time{start, start.Add(length)})
	}
	if len(out) == 0 {
		return nil, bad("días", "Ningún día del rango cae en los días elegidos")
	}
	return out, nil
}

func clock(s string) (int, int) {
	t, _ := time.Parse("15:04", s)
	return t.Hour(), t.Minute()
}

// belongs verifica que el servicio y el consultorio sean de la sede y estén
// activos, y que el profesional atienda en ella.
func (s *Service) belongs(ctx context.Context, tx pgx.Tx, site string, in BlocksInput) error {
	for _, c := range []struct{ table, id, field string }{{"services", in.ServiceID, "servicio"}, {"rooms", in.RoomID, "consultorio"}} {
		if !httpx.ValidUUID(c.id) {
			return bad(c.field, "No existe en la sede")
		}
		var active bool
		err := tx.QueryRow(ctx, `SELECT active FROM scheduling.`+c.table+` WHERE id = $1 AND site_id = $2`, c.id, site).Scan(&active)
		if errors.Is(err, pgx.ErrNoRows) {
			return bad(c.field, "No existe en la sede")
		}
		if err != nil {
			return err
		}
		if !active {
			return bad(c.field, "Está inactivo")
		}
	}
	if !httpx.ValidUUID(in.PractitionerID) {
		return bad("profesional", "No atiende en esta sede")
	}
	list, err := s.clinicians.Clinicians(ctx, site)
	if err != nil {
		return err
	}
	for _, c := range list {
		if c.UserID == in.PractitionerID {
			return nil
		}
	}
	return bad("profesional", "No atiende en esta sede")
}

// OpenAgenda crea las franjas de un BlocksInput. Si alguna se cruza con otra
// del profesional o del consultorio, no crea ninguna y dice cuál.
func (s *Service) OpenAgenda(ctx context.Context, in BlocksInput) ([]Block, error) {
	spans, err := in.spans()
	if err != nil {
		return nil, err
	}
	pr := principal(ctx)
	var ids []string
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := s.belongs(ctx, tx, pr.SiteID, in); err != nil {
			return err
		}
		for _, sp := range spans {
			var id string
			err := tx.QueryRow(ctx, `INSERT INTO scheduling.blocks (site_id, service_id, room_id, practitioner_id, starts_at, ends_at, slot_minutes, created_by)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id`,
				pr.SiteID, in.ServiceID, in.RoomID, in.PractitionerID, sp[0], sp[1], in.SlotMinutes, pr.UserID).Scan(&id)
			day := sp[0].Format("2006-01-02 15:04")
			switch {
			case isExclusion(err, "blocks_practitioner_free"):
				return httpx.Errf(http.StatusConflict, "El profesional ya tiene agenda en ese horario", "Se cruza la franja del "+day)
			case isExclusion(err, "blocks_room_free"):
				return httpx.Errf(http.StatusConflict, "El consultorio ya está ocupado en ese horario", "Se cruza la franja del "+day)
			case err != nil:
				return err
			}
			ids = append(ids, id)
		}
		return record(ctx, tx, "scheduling.agenda_open", "practitioner", in.PractitionerID, "")
	})
	if err != nil {
		return nil, err
	}
	return s.blocks(ctx, `b.id = ANY($2)`, pr.SiteID, ids)
}

// Blocks lista las franjas vigentes de la sede entre dos fechas.
func (s *Service) Blocks(ctx context.Context, from, to, practitionerID string) ([]Block, error) {
	start, end, err := dayRange(from, to)
	if err != nil {
		return nil, err
	}
	if practitionerID != "" {
		if !httpx.ValidUUID(practitionerID) {
			return []Block{}, nil
		}
		return s.blocks(ctx, `b.starts_at >= $2 AND b.starts_at < $3 AND b.practitioner_id = $4`, principal(ctx).SiteID, start, end, practitionerID)
	}
	return s.blocks(ctx, `b.starts_at >= $2 AND b.starts_at < $3`, principal(ctx).SiteID, start, end)
}

func dayRange(from, to string) (time.Time, time.Time, error) {
	f, err := time.ParseInLocation(time.DateOnly, from, Bogota)
	if err != nil {
		return f, f, bad("desde", "Formato AAAA-MM-DD")
	}
	t, err := time.ParseInLocation(time.DateOnly, to, Bogota)
	if err != nil || t.Before(f) || t.Sub(f) > (maxAgendaDays-1)*24*time.Hour {
		return f, f, bad("hasta", "El rango va de 1 a 92 días")
	}
	return f, t.AddDate(0, 0, 1), nil
}

func (s *Service) blocks(ctx context.Context, where string, args ...any) ([]Block, error) {
	rows, err := s.db.Query(ctx, `SELECT b.id, b.service_id, sv.name, r.code, b.practitioner_id, b.starts_at, b.ends_at, b.slot_minutes,
			(SELECT count(*) FROM scheduling.appointments a WHERE a.block_id = b.id AND a.status <> 'cancelled')::int
		FROM scheduling.blocks b
		JOIN scheduling.services sv ON sv.id = b.service_id
		JOIN scheduling.rooms r ON r.id = b.room_id
		WHERE b.site_id = $1 AND b.cancelled_at IS NULL AND `+where+` ORDER BY b.starts_at, r.code`, args...)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Block, error) {
		var b Block
		err := r.Scan(&b.ID, &b.ServiceID, &b.ServiceName, &b.RoomCode, &b.Practitioner.ID, &b.StartsAt, &b.EndsAt, &b.SlotMinutes, &b.Booked)
		b.Capacity = int(b.EndsAt.Sub(b.StartsAt) / (time.Duration(b.SlotMinutes) * time.Minute))
		return b, err
	})
	if err != nil {
		return nil, err
	}
	names, err := s.names(ctx, args[0].(string))
	for i := range out {
		out[i].Practitioner.FullName = names[out[i].Practitioner.ID]
	}
	return out, err
}

func (s *Service) names(ctx context.Context, site string) (map[string]string, error) {
	list, err := s.clinicians.Clinicians(ctx, site)
	out := make(map[string]string, len(list))
	for _, c := range list {
		out[c.UserID] = c.FullName
	}
	return out, err
}

// CancelBlock retira una franja sin citas activas.
func (s *Service) CancelBlock(ctx context.Context, id string) error {
	pr := principal(ctx)
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var booked int
		err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM scheduling.appointments a WHERE a.block_id = b.id AND a.status = 'booked')::int
			FROM scheduling.blocks b WHERE b.id = $1 AND b.site_id = $2 AND b.cancelled_at IS NULL FOR UPDATE`, id, pr.SiteID).Scan(&booked)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		if booked > 0 {
			return httpx.Errf(http.StatusConflict, "La franja tiene citas asignadas", "Cancélalas o reprográmalas primero")
		}
		if _, err := tx.Exec(ctx, `UPDATE scheduling.blocks SET cancelled_at = now(), cancelled_by = $2 WHERE id = $1`, id, pr.UserID); err != nil {
			return err
		}
		return record(ctx, tx, "scheduling.block_cancel", "block", id, "")
	})
}

// Slot es un cupo libre.
type Slot struct {
	BlockID      string    `json:"block_id"`
	StartsAt     time.Time `json:"starts_at"`
	EndsAt       time.Time `json:"ends_at"`
	ServiceName  string    `json:"service_name"`
	RoomCode     string    `json:"room_code"`
	Practitioner Person    `json:"practitioner"`
}

// Slots devuelve los cupos libres de un servicio desde ahora, entre dos fechas.
func (s *Service) Slots(ctx context.Context, serviceID, from, to string) ([]Slot, error) {
	if !httpx.ValidUUID(serviceID) {
		return nil, bad("servicio", "No existe en la sede")
	}
	start, end, err := dayRange(from, to)
	if err != nil {
		return nil, err
	}
	blocks, err := s.blocks(ctx, `b.service_id = $2 AND b.ends_at > $3 AND b.starts_at < $4`, principal(ctx).SiteID, serviceID, start, end)
	if err != nil {
		return nil, err
	}
	taken := map[string]map[int64]bool{}
	ids := make([]string, len(blocks))
	for i, b := range blocks {
		ids[i] = b.ID
		taken[b.ID] = map[int64]bool{}
	}
	rows, err := s.db.Query(ctx, `SELECT block_id, starts_at FROM scheduling.appointments WHERE block_id = ANY($1) AND status <> 'cancelled'`, ids)
	if err != nil {
		return nil, err
	}
	var bid string
	var at time.Time
	if _, err := pgx.ForEachRow(rows, []any{&bid, &at}, func() error { taken[bid][at.Unix()] = true; return nil }); err != nil {
		return nil, err
	}
	now := s.now()
	out := []Slot{}
	for _, b := range blocks {
		step := time.Duration(b.SlotMinutes) * time.Minute
		for t := b.StartsAt; t.Before(b.EndsAt); t = t.Add(step) {
			if !t.After(now) || t.Before(start) || !t.Before(end) || taken[b.ID][t.Unix()] {
				continue
			}
			out = append(out, Slot{BlockID: b.ID, StartsAt: t, EndsAt: t.Add(step), ServiceName: b.ServiceName, RoomCode: b.RoomCode, Practitioner: b.Practitioner})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].StartsAt.Before(out[j].StartsAt) })
	return out, nil
}
