// Package imaging es imágenes diagnósticas: lista de trabajo del tecnólogo
// con las órdenes de imágenes de la sede, realización del estudio con su
// número de accesión, el StudyInstanceUID del PACS y la dosis cuando hay
// radiación ionizante; lista de lectura e informe firmado por el médico, que
// se amplía o corrige con una versión nueva; y el enlace al visor DICOMweb.
package imaging

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"net/url"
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
	"github.com/lfposadac/galeno/internal/modules/encounters"
	"github.com/lfposadac/galeno/internal/modules/patients"
	"github.com/lfposadac/galeno/internal/modules/records"
	"github.com/lfposadac/galeno/internal/platform/audit"
	"github.com/lfposadac/galeno/internal/platform/httpx"
)

var bogota = func() *time.Location {
	l, err := time.LoadLocation("America/Bogota")
	if err != nil {
		panic(err)
	}
	return l
}()

const listDays = 14

// Records da las órdenes (módulo de historia clínica).
type Records interface {
	OrderAt(ctx context.Context, id string) (records.Order, string, error)
	SiteOrders(ctx context.Context, siteID string, codes []string, since time.Time) ([]records.Order, error)
}

// Patients da nombre y documento.
type Patients interface {
	Summaries(ctx context.Context, ids []string) (map[string]patients.Summary, error)
}

// Encounters dice si hay relación de cuidado.
type Encounters interface {
	HasCare(ctx context.Context, userID, patientID, siteID string) (encounters.Care, error)
}

// Checker dice si alguien tiene un permiso en la sede.
type Checker interface {
	Can(ctx context.Context, userID, siteID string, p access.Permission) (bool, error)
}

type Service struct {
	db         *pgxpool.Pool
	records    Records
	patients   Patients
	encounters Encounters
	access     Checker
	viewer     string
	now        func() time.Time
}

// NewService: viewer es la plantilla del visor DICOMweb con {study}; vacía,
// no se ofrece abrir las imágenes.
func NewService(db *pgxpool.Pool, r Records, p Patients, e Encounters, a Checker, viewer string, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{db: db, records: r, patients: p, encounters: e, access: a, viewer: viewer, now: now}
}

var (
	errNotFound = httpx.Errf(http.StatusNotFound, "No encontrado", "")
	errNoCare   = httpx.Errf(http.StatusForbidden, "Sin relación de cuidado con este paciente",
		"Debes estar en el equipo de una de sus atenciones en esta sede, o abrir un acceso de emergencia justificado")
	uidRe = regexp.MustCompile(`^[0-9]+(\.[0-9]+)*$`)
)

func bad(title, detail string) error { return httpx.Errf(http.StatusBadRequest, title, detail) }

func conflict(title, detail string) error { return httpx.Errf(http.StatusConflict, title, detail) }

func principal(ctx context.Context) httpx.Principal {
	pr, _ := httpx.PrincipalFrom(ctx)
	return pr
}

func record(ctx context.Context, tx pgx.Tx, action, resourceType, resourceID, patientID string) error {
	pr := principal(ctx)
	return audit.Record(ctx, tx, audit.Event{ActorID: pr.UserID, Action: action, ResourceType: resourceType,
		ResourceID: resourceID, PatientID: patientID, SiteID: pr.SiteID, RequestID: httpx.RequestID(ctx)})
}

func textBetween(s string, lo, hi int) bool {
	n := utf8.RuneCountInString(strings.TrimSpace(s))
	return n >= lo && n <= hi
}

func newID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// Kind es un estudio del catálogo.
type Kind struct {
	CUPSCode    string `json:"cups_code"`
	Description string `json:"description"`
	Modality    string `json:"modality"`
	BodyPart    string `json:"body_part"`
	Ionizing    bool   `json:"ionizing"`
}

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

func kinds(ctx context.Context, q querier) (map[string]Kind, []string, error) {
	rows, err := q.Query(ctx, `SELECT s.cups_code, c.description, s.modality, s.body_part, s.ionizing
		FROM reference.imaging_studies s JOIN reference.cups c ON c.code = s.cups_code ORDER BY s.modality, c.description`)
	if err != nil {
		return nil, nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Kind])
	if err != nil {
		return nil, nil, err
	}
	by := map[string]Kind{}
	codes := make([]string, len(list))
	for i, k := range list {
		by[k.CUPSCode], codes[i] = k, k.CUPSCode
	}
	return by, codes, nil
}

// Catalog devuelve los estudios que se pueden ordenar y realizar.
func (s *Service) Catalog(ctx context.Context) ([]Kind, error) {
	by, codes, err := kinds(ctx, s.db)
	if err != nil {
		return nil, err
	}
	out := make([]Kind, len(codes))
	for i, c := range codes {
		out[i] = by[c]
	}
	return out, nil
}

// viewerURL arma el enlace al visor para un estudio.
func (s *Service) viewerURL(uid *string) *string {
	if s.viewer == "" || uid == nil {
		return nil
	}
	v := strings.ReplaceAll(s.viewer, "{study}", url.QueryEscape(*uid))
	return &v
}

// ---------- listas ----------

// StudyRef es el estudio realizado de una orden.
type StudyRef struct {
	ID          string    `json:"id"`
	Accession   string    `json:"accession"`
	PerformedAt time.Time `json:"performed_at"`
	Reported    bool      `json:"reported"`
}

// WorkItem es una orden de imágenes de la sede.
type WorkItem struct {
	OrderID         string `json:"order_id"`
	PatientName     string `json:"patient_name"`
	PatientDocument string `json:"patient_document"`
	Kind
	Priority   string    `json:"priority"`
	OrderedBy  string    `json:"ordered_by"`
	OrderedAt  time.Time `json:"ordered_at"`
	Indication string    `json:"indication"`
	Study      *StudyRef `json:"study"`
}

// list devuelve las órdenes de imágenes de la sede de las últimas dos semanas
// con su estudio, si lo hay.
func (s *Service) list(ctx context.Context, action string) ([]WorkItem, error) {
	pr := principal(ctx)
	by, codes, err := kinds(ctx, s.db)
	if err != nil {
		return nil, err
	}
	orders, err := s.records.SiteOrders(ctx, pr.SiteID, codes, s.now().Add(-listDays*24*time.Hour))
	if err != nil {
		return nil, err
	}
	out := []WorkItem{}
	if len(orders) == 0 {
		return out, nil
	}
	ids, pids := make([]string, len(orders)), make([]string, len(orders))
	for i, o := range orders {
		ids[i], pids[i] = o.ID, o.PatientID
	}
	studies := map[string]*StudyRef{}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT s.order_id, s.id, s.accession, s.performed_at,
				EXISTS (SELECT 1 FROM imaging.reports r WHERE r.study_id = s.id)
			FROM imaging.studies s WHERE s.order_id = ANY($1::uuid[])`, ids)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var order string
			var r StudyRef
			if err := rows.Scan(&order, &r.ID, &r.Accession, &r.PerformedAt, &r.Reported); err != nil {
				return err
			}
			studies[order] = &r
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows.Close()
		return record(ctx, tx, action, "site", pr.SiteID, "")
	})
	if err != nil {
		return nil, err
	}
	people, err := s.patients.Summaries(ctx, pids)
	if err != nil {
		return nil, err
	}
	for _, o := range orders {
		pt := people[o.PatientID]
		out = append(out, WorkItem{OrderID: o.ID, PatientName: pt.FullName, PatientDocument: pt.DocumentType + " " + pt.DocumentNumber,
			Kind: by[o.Procedure.Code], Priority: o.Priority, OrderedBy: o.AuthorName, OrderedAt: o.CreatedAt, Indication: o.Indication,
			Study: studies[o.ID]})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if (out[i].Priority == "urgent") != (out[j].Priority == "urgent") {
			return out[i].Priority == "urgent"
		}
		return out[i].OrderedAt.Before(out[j].OrderedAt)
	})
	return out, nil
}

// Worklist es la lista del tecnólogo: órdenes sin estudio realizado.
func (s *Service) Worklist(ctx context.Context) ([]WorkItem, error) {
	all, err := s.list(ctx, "imaging.worklist")
	out := []WorkItem{}
	for _, w := range all {
		if w.Study == nil {
			out = append(out, w)
		}
	}
	return out, err
}

// ReadingList es la lista del médico que informa: estudios sin informe.
func (s *Service) ReadingList(ctx context.Context) ([]WorkItem, error) {
	all, err := s.list(ctx, "imaging.reading_list")
	out := []WorkItem{}
	for _, w := range all {
		if w.Study != nil && !w.Study.Reported {
			out = append(out, w)
		}
	}
	return out, err
}

// ---------- realización ----------

type PerformInput struct {
	StudyUID  *string  `json:"study_uid"`
	Technique *string  `json:"technique"`
	DoseMGy   *float64 `json:"dose_mgy"`
}

// Perform registra el estudio de una orden de la sede.
func (s *Service) Perform(ctx context.Context, orderID string, in PerformInput) (Study, error) {
	if in.StudyUID != nil {
		v := strings.TrimSpace(*in.StudyUID)
		switch {
		case v == "":
			in.StudyUID = nil
		case len(v) > 64 || !uidRe.MatchString(v):
			return Study{}, bad("StudyInstanceUID inválido", "Dígitos separados por puntos, hasta 64 caracteres")
		default:
			in.StudyUID = &v
		}
	}
	if in.Technique != nil {
		v := strings.TrimSpace(*in.Technique)
		if v == "" {
			in.Technique = nil
		} else if !textBetween(v, 3, 500) {
			return Study{}, bad("Técnica inválida", "De 3 a 500 caracteres")
		} else {
			in.Technique = &v
		}
	}
	if in.DoseMGy != nil && (*in.DoseMGy < 0 || *in.DoseMGy > 100000) {
		return Study{}, bad("Dosis inválida", "")
	}
	if !httpx.ValidUUID(orderID) {
		return Study{}, errNotFound
	}
	pr := principal(ctx)
	o, site, err := s.records.OrderAt(ctx, orderID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && site != pr.SiteID) {
		return Study{}, errNotFound
	}
	if err != nil {
		return Study{}, err
	}
	if o.Cancellation != nil {
		return Study{}, conflict("La orden está anulada", o.Cancellation.Reason)
	}
	by, _, err := kinds(ctx, s.db)
	if err != nil {
		return Study{}, err
	}
	k, ok := by[o.Procedure.Code]
	if !ok {
		return Study{}, bad("No es un estudio de imágenes", o.Procedure.Code)
	}
	if k.Ionizing && in.DoseMGy == nil {
		return Study{}, bad("Registra la dosis", "Los estudios con radiación ionizante llevan la dosis en mGy")
	}
	if !k.Ionizing {
		in.DoseMGy = nil
	}
	now := s.now()
	id := newID()
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		day := now.In(bogota).Format("060102")
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('imaging:accession:' || $1, 0))`, day); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM imaging.studies WHERE accession LIKE 'I' || $1 || '-%'`, day).Scan(&n); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO imaging.studies (id, order_id, patient_id, encounter_id, site_id, cups_code, accession, modality,
				study_uid, technique, dose_mgy, performed_by, performed_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
			id, o.ID, o.PatientID, o.EncounterID, pr.SiteID, k.CUPSCode, fmt.Sprintf("I%s-%04d", day, n+1), k.Modality, in.StudyUID,
			in.Technique, in.DoseMGy, pr.UserID, now)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			if pgErr.ConstraintName == "studies_order_id_key" {
				return conflict("La orden ya tiene su estudio", "")
			}
			return conflict("Ese StudyInstanceUID ya es de otro estudio", "")
		}
		if err != nil {
			return err
		}
		return record(ctx, tx, "imaging.perform", "imaging_study", id, o.PatientID)
	})
	if err != nil {
		return Study{}, err
	}
	return s.study(ctx, id)
}

// ---------- estudio e informe ----------

// Report es una versión del informe.
type Report struct {
	ID         string    `json:"id"`
	Version    int       `json:"version"`
	AuthorName string    `json:"author_name"`
	Findings   string    `json:"findings"`
	Impression string    `json:"impression"`
	Reason     *string   `json:"reason"`
	SignedAt   time.Time `json:"signed_at"`
}

// Study es un estudio con sus informes, del más reciente al más antiguo.
type Study struct {
	ID              string `json:"id"`
	OrderID         string `json:"order_id"`
	EncounterID     string `json:"encounter_id"`
	PatientID       string `json:"patient_id"`
	PatientName     string `json:"patient_name"`
	PatientDocument string `json:"patient_document"`
	Kind
	Accession   string    `json:"accession"`
	StudyUID    *string   `json:"study_uid"`
	Technique   *string   `json:"technique"`
	DoseMGy     *float64  `json:"dose_mgy"`
	PerformedBy string    `json:"performed_by"`
	PerformedAt time.Time `json:"performed_at"`
	Indication  string    `json:"indication"`
	OrderedBy   string    `json:"ordered_by"`
	ViewerURL   *string   `json:"viewer_url"`
	Reports     []Report  `json:"reports"`
	authors     []string
}

func (s *Service) load(ctx context.Context, q querier, where string, args ...any) ([]Study, error) {
	rows, err := q.Query(ctx, `SELECT s.id, s.order_id, s.encounter_id, s.patient_id, s.cups_code, s.accession, s.study_uid, s.technique,
			s.dose_mgy, u.full_name, s.performed_at
		FROM imaging.studies s JOIN identity.users u ON u.id = s.performed_by WHERE `+where+` ORDER BY s.performed_at DESC LIMIT 100`, args...)
	if err != nil {
		return nil, err
	}
	type row struct {
		Study
		code string
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
		var x row
		err := r.Scan(&x.ID, &x.OrderID, &x.EncounterID, &x.PatientID, &x.code, &x.Accession, &x.StudyUID, &x.Technique, &x.DoseMGy,
			&x.PerformedBy, &x.PerformedAt)
		x.Reports = []Report{}
		return x, err
	})
	if err != nil || len(list) == 0 {
		return []Study{}, err
	}
	by, _, err := kinds(ctx, q)
	if err != nil {
		return nil, err
	}
	ids, pids := make([]string, len(list)), make([]string, len(list))
	index := map[string]int{}
	for i, x := range list {
		ids[i], pids[i], index[x.ID] = x.ID, x.PatientID, i
	}
	rows, err = q.Query(ctx, `SELECT r.study_id, r.author_id, r.id, r.version, u.full_name, r.findings, r.impression, r.reason, r.signed_at
		FROM imaging.reports r JOIN identity.users u ON u.id = r.author_id WHERE r.study_id = ANY($1::uuid[]) ORDER BY r.version DESC`, ids)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var sid, author string
		var r Report
		if err := rows.Scan(&sid, &author, &r.ID, &r.Version, &r.AuthorName, &r.Findings, &r.Impression, &r.Reason, &r.SignedAt); err != nil {
			rows.Close()
			return nil, err
		}
		list[index[sid]].Reports = append(list[index[sid]].Reports, r)
		list[index[sid]].authors = append(list[index[sid]].authors, author)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	people, err := s.patients.Summaries(ctx, pids)
	if err != nil {
		return nil, err
	}
	out := make([]Study, len(list))
	for i, x := range list {
		st := x.Study
		st.Kind = by[x.code]
		pt := people[st.PatientID]
		st.PatientName, st.PatientDocument = pt.FullName, pt.DocumentType+" "+pt.DocumentNumber
		if o, _, err := s.records.OrderAt(ctx, st.OrderID); err == nil {
			st.Indication, st.OrderedBy = o.Indication, o.AuthorName
		} else {
			return nil, err
		}
		st.ViewerURL = s.viewerURL(st.StudyUID)
		out[i] = st
	}
	return out, nil
}

func (s *Service) study(ctx context.Context, id string) (Study, error) {
	list, err := s.load(ctx, s.db, `s.id = $1`, id)
	if err != nil {
		return Study{}, err
	}
	if len(list) == 0 {
		return Study{}, errNotFound
	}
	return list[0], nil
}

// canRead: el tecnólogo de la sede ve los estudios que realiza; quien informa
// (clinical.write) ve un estudio sin informe o uno que él informó; los demás
// necesitan relación de cuidado. Deja la lectura en la bitácora.
func (s *Service) canRead(ctx context.Context, patientID, resourceType, resourceID string, st *Study) error {
	pr := principal(ctx)
	tech, err := s.access.Can(ctx, pr.UserID, pr.SiteID, access.ImagingPerform)
	if err != nil {
		return err
	}
	action := ""
	switch {
	case tech:
		action = "imaging.read"
	case st != nil:
		reader, err := s.access.Can(ctx, pr.UserID, pr.SiteID, access.ClinicalWrite)
		if err != nil {
			return err
		}
		if reader && (len(st.Reports) == 0 || st.reportedBy(pr.UserID)) {
			action = "imaging.read_for_report"
		}
	}
	if action == "" {
		care, err := s.encounters.HasCare(ctx, pr.UserID, patientID, pr.SiteID)
		if err != nil {
			return err
		}
		action = map[encounters.Care]string{encounters.CareTeam: "imaging.read", encounters.EmergencyCare: "imaging.read_emergency"}[care]
	}
	denied := action == ""
	if denied {
		action = "imaging.read_denied"
	}
	if err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error { return record(ctx, tx, action, resourceType, resourceID, patientID) }); err != nil {
		return err
	}
	if denied {
		return errNoCare
	}
	return nil
}

func (st *Study) reportedBy(userID string) bool {
	for _, id := range st.authors {
		if id == userID {
			return true
		}
	}
	return false
}

// Get devuelve un estudio de la sede con sus informes.
func (s *Service) Get(ctx context.Context, id string) (Study, error) {
	if !httpx.ValidUUID(id) {
		return Study{}, errNotFound
	}
	list, err := s.load(ctx, s.db, `s.id = $1 AND s.site_id = $2`, id, principal(ctx).SiteID)
	if err != nil {
		return Study{}, err
	}
	if len(list) == 0 {
		return Study{}, errNotFound
	}
	if err := s.canRead(ctx, list[0].PatientID, "imaging_study", id, &list[0]); err != nil {
		return Study{}, err
	}
	return list[0], nil
}

type ReportInput struct {
	Findings   string  `json:"findings"`
	Impression string  `json:"impression"`
	Reason     *string `json:"reason"`
}

// Sign firma el informe de un estudio de la sede. El primero no lleva motivo;
// una ampliación o corrección es una versión nueva que dice por qué.
func (s *Service) Sign(ctx context.Context, id string, in ReportInput) (Study, error) {
	in.Findings, in.Impression = strings.TrimSpace(in.Findings), strings.TrimSpace(in.Impression)
	if !textBetween(in.Findings, 10, 8000) {
		return Study{}, bad("Escribe los hallazgos", "De 10 a 8000 caracteres")
	}
	if !textBetween(in.Impression, 3, 2000) {
		return Study{}, bad("Escribe la impresión diagnóstica", "De 3 a 2000 caracteres")
	}
	if in.Reason != nil {
		v := strings.TrimSpace(*in.Reason)
		if v == "" {
			in.Reason = nil
		} else {
			in.Reason = &v
		}
	}
	if !httpx.ValidUUID(id) {
		return Study{}, errNotFound
	}
	pr := principal(ctx)
	var patientID string
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT patient_id FROM imaging.studies WHERE id = $1 AND site_id = $2 FOR UPDATE`, id, pr.SiteID).
			Scan(&patientID); errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		} else if err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM imaging.reports WHERE study_id = $1`, id).Scan(&n); err != nil {
			return err
		}
		if n > 0 && (in.Reason == nil || !textBetween(*in.Reason, 10, 500)) {
			return bad("Escribe por qué cambia el informe", "Ya hay un informe firmado: la versión nueva explica qué amplía o corrige")
		}
		if n == 0 {
			in.Reason = nil
		}
		if _, err := tx.Exec(ctx, `INSERT INTO imaging.reports (id, study_id, version, author_id, findings, impression, reason, signed_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, newID(), id, n+1, pr.UserID, in.Findings, in.Impression, in.Reason, s.now()); err != nil {
			return err
		}
		return record(ctx, tx, "imaging.report", "imaging_study", id, patientID)
	})
	if err != nil {
		return Study{}, err
	}
	return s.study(ctx, id)
}

// PatientStudies devuelve los estudios del paciente en la sede, con las
// reglas de la historia.
func (s *Service) PatientStudies(ctx context.Context, patientID string) ([]Study, error) {
	if !httpx.ValidUUID(patientID) {
		return nil, errNotFound
	}
	if err := s.canRead(ctx, patientID, "patient", patientID, nil); err != nil {
		return nil, err
	}
	return s.load(ctx, s.db, `s.patient_id = $1 AND s.site_id = $2`, patientID, principal(ctx).SiteID)
}
