package records

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"
	_ "time/tzdata" // la hora de Colombia, aunque el sistema no tenga la base de zonas
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/lfposadac/galeno/internal/modules/coverage"
	"github.com/lfposadac/galeno/internal/platform/httpx"
)

// bogota es la zona de las fechas de la fórmula (vigencia).
var bogota = func() *time.Location {
	l, err := time.LoadLocation("America/Bogota")
	if err != nil {
		panic(err)
	}
	return l
}()

// Coverage dice qué afiliación tenía el paciente en una fecha (la usa la
// fórmula para el tipo de usuario). La implementa el módulo de aseguramiento.
type Coverage interface {
	On(ctx context.Context, patientID string, day time.Time) (coverage.Affiliation, bool, error)
}

// UseCoverage conecta el aseguramiento. Sin él, la fórmula sale sin tipo de usuario.
func (s *Service) UseCoverage(c Coverage) { s.coverage = c }

// Code es una entrada de un catálogo (CUPS o medicamentos) con su versión.
type Code struct {
	Code        string `json:"code"`
	Description string `json:"description"`
	Version     string `json:"version"`
}

// Medication es un medicamento del listado, por su nombre genérico.
type Medication struct {
	Code          string `json:"code"`
	DCI           string `json:"dci"`
	Concentration string `json:"concentration"`
	Form          string `json:"form"`
	Version       string `json:"version"`
	// UPCFunded: falso para las tecnologías que se prescriben en MIPRES.
	UPCFunded bool `json:"upc_funded"`
}

// Cancellation es la anulación de una orden o una fórmula.
type Cancellation struct {
	Reason      string    `json:"reason"`
	CancelledBy string    `json:"cancelled_by"`
	CancelledAt time.Time `json:"cancelled_at"`
}

// Order es una orden de procedimiento (CUPS), firmada al crearla.
type Order struct {
	ID            string        `json:"id"`
	EncounterID   string        `json:"encounter_id"`
	PatientID     string        `json:"patient_id"`
	AuthorID      string        `json:"author_id"`
	AuthorName    string        `json:"author_name"`
	Procedure     Code          `json:"procedure"`
	Quantity      int           `json:"quantity"`
	Priority      string        `json:"priority"`
	DiagnosisCode string        `json:"diagnosis_code"`
	Indication    string        `json:"indication"`
	CreatedAt     time.Time     `json:"created_at"`
	Cancellation  *Cancellation `json:"cancellation"`
}

// OrderInput es lo que se ordena.
type OrderInput struct {
	CUPSCode      string `json:"cups_code"`
	Quantity      int    `json:"quantity"`
	Priority      string `json:"priority"`
	DiagnosisCode string `json:"diagnosis_code"`
	Indication    string `json:"indication"`
}

// Item es un medicamento de la fórmula con todo lo que la norma pide.
type Item struct {
	Line              int     `json:"line"`
	MedicationCode    string  `json:"medication_code"`
	MedicationVersion string  `json:"medication_version"`
	DCI               string  `json:"dci"`
	Concentration     string  `json:"concentration"`
	Form              string  `json:"form"`
	Route             string  `json:"route"`
	Dose              string  `json:"dose"`
	FrequencyHours    int     `json:"frequency_hours"`
	DurationDays      int     `json:"duration_days"`
	TotalUnits        int     `json:"total_units"`
	TotalUnitsWords   string  `json:"total_units_words"`
	Indications       *string `json:"indications"`
	// Número de prescripción MIPRES y justificación, si no se financia con la UPC.
	MIPRESNumber        *string `json:"mipres_number"`
	MIPRESJustification *string `json:"mipres_justification"`
}

// Prescription es una fórmula médica (Decreto 780 de 2016, arts. 2.5.3.10.15 y 16).
type Prescription struct {
	ID               string        `json:"id"`
	EncounterID      string        `json:"encounter_id"`
	PatientID        string        `json:"patient_id"`
	PatientName      string        `json:"patient_name"`
	PatientDocument  string        `json:"patient_document"`
	SiteName         string        `json:"site_name"`
	AuthorID         string        `json:"author_id"`
	PrescriberName   string        `json:"prescriber_name"`
	PrescriberRethus string        `json:"prescriber_rethus"`
	UserType         *string       `json:"user_type"`
	DiagnosisCode    string        `json:"diagnosis_code"`
	ValidUntil       string        `json:"valid_until"`
	Notes            *string       `json:"notes"`
	CreatedAt        time.Time     `json:"created_at"`
	Items            []Item        `json:"items"`
	Cancellation     *Cancellation `json:"cancellation"`
}

// ItemInput es un medicamento que se formula.
type ItemInput struct {
	MedicationCode string  `json:"medication_code"`
	Route          string  `json:"route"`
	Dose           string  `json:"dose"`
	FrequencyHours int     `json:"frequency_hours"`
	DurationDays   int     `json:"duration_days"`
	TotalUnits     int     `json:"total_units"`
	Indications    *string `json:"indications"`
	// Para tecnologías no financiadas con la UPC: número MIPRES y justificación.
	MIPRESNumber        *string `json:"mipres_number"`
	MIPRESJustification *string `json:"mipres_justification"`
}

// PrescriptionInput es la fórmula que se firma.
type PrescriptionInput struct {
	DiagnosisCode string      `json:"diagnosis_code"`
	ValidDays     int         `json:"valid_days"`
	Notes         *string     `json:"notes"`
	Items         []ItemInput `json:"items"`
}

var mipresRe = regexp.MustCompile(`^[0-9]{20}$`)

var routes = map[string]bool{"oral": true, "sublingual": true, "topical": true, "inhaled": true, "intravenous": true,
	"intramuscular": true, "subcutaneous": true, "rectal": true, "vaginal": true, "ophthalmic": true, "otic": true, "nasal": true}

func textBetween(s string, lo, hi int) bool {
	n := utf8.RuneCountInString(strings.TrimSpace(s))
	return n >= lo && n <= hi
}

func optional(p *string) *string {
	if p == nil || strings.TrimSpace(*p) == "" {
		return nil
	}
	v := strings.TrimSpace(*p)
	return &v
}

func (in *OrderInput) validate() error {
	in.CUPSCode, in.DiagnosisCode = strings.ToUpper(strings.TrimSpace(in.CUPSCode)), strings.ToUpper(strings.TrimSpace(in.DiagnosisCode))
	in.Indication = strings.TrimSpace(in.Indication)
	switch {
	case in.CUPSCode == "":
		return bad("Elige el procedimiento", "Código CUPS")
	case in.Quantity < 1 || in.Quantity > 99:
		return bad("Cantidad inválida", "Entre 1 y 99")
	case in.Priority != "routine" && in.Priority != "urgent":
		return bad("Prioridad inválida", "routine o urgent")
	case in.DiagnosisCode == "":
		return bad("Falta el diagnóstico", "La orden se relaciona con un diagnóstico CIE-10")
	case !textBetween(in.Indication, 3, 1000):
		return bad("Escribe la indicación clínica", "Entre 3 y 1 000 caracteres")
	}
	return nil
}

func (in *PrescriptionInput) validate() error {
	in.DiagnosisCode = strings.ToUpper(strings.TrimSpace(in.DiagnosisCode))
	in.Notes = optional(in.Notes)
	switch {
	case in.DiagnosisCode == "":
		return bad("Falta el diagnóstico", "Cada fórmula se relaciona con un diagnóstico CIE-10")
	case in.ValidDays < 1 || in.ValidDays > 90:
		return bad("Vigencia inválida", "Entre 1 y 90 días")
	case len(in.Items) == 0 || len(in.Items) > 20:
		return bad("La fórmula lleva entre 1 y 20 medicamentos", "")
	case in.Notes != nil && !textBetween(*in.Notes, 1, 1000):
		return bad("Indicaciones generales muy largas", "Máximo 1 000 caracteres")
	}
	for i := range in.Items {
		it := &in.Items[i]
		it.MedicationCode, it.Route, it.Dose = strings.ToUpper(strings.TrimSpace(it.MedicationCode)), strings.TrimSpace(it.Route), strings.TrimSpace(it.Dose)
		it.Indications = optional(it.Indications)
		it.MIPRESNumber, it.MIPRESJustification = optional(it.MIPRESNumber), optional(it.MIPRESJustification)
		switch {
		case it.MedicationCode == "":
			return bad("Elige el medicamento", "")
		case !routes[it.Route]:
			return bad("Vía de administración inválida", "")
		case !textBetween(it.Dose, 1, 60):
			return bad("Escribe la dosis", "Por ejemplo: 1 tableta")
		case it.FrequencyHours < 1 || it.FrequencyHours > 168:
			return bad("Frecuencia inválida", "Cada 1 a 168 horas")
		case it.DurationDays < 1 || it.DurationDays > 365:
			return bad("Duración inválida", "Entre 1 y 365 días")
		case it.TotalUnits < 1 || it.TotalUnits > 9999:
			return bad("Total de unidades inválido", "Entre 1 y 9 999")
		case it.Indications != nil && !textBetween(*it.Indications, 1, 500):
			return bad("Indicaciones muy largas", "Máximo 500 caracteres")
		case it.MIPRESNumber != nil && !mipresRe.MatchString(*it.MIPRESNumber):
			return bad("Número MIPRES inválido", "Son 20 dígitos")
		case it.MIPRESJustification != nil && !textBetween(*it.MIPRESJustification, 10, 1000):
			return bad("Justificación MIPRES inválida", "Entre 10 y 1 000 caracteres")
		case (it.MIPRESNumber == nil) != (it.MIPRESJustification == nil):
			return bad("MIPRES incompleto", "Lleva el número de prescripción y la justificación")
		}
	}
	return nil
}

// foreignKey traduce un código que no existe en el catálogo a un error claro.
func foreignKey(err error) error {
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Code != "23503" {
		return err
	}
	switch {
	case strings.Contains(pg.ConstraintName, "cups"):
		return bad("Procedimiento no encontrado", "Usa un código de la CUPS vigente")
	case strings.Contains(pg.ConstraintName, "diagnosis"):
		return bad("Diagnóstico no encontrado", "Usa un código CIE-10")
	}
	return err
}

func audited(ctx context.Context, tx pgx.Tx, action, resource, id, patientID string) error {
	return recordAs(ctx, tx, action, resource, id, patientID)
}

// CreateOrder firma una orden de procedimiento en una atención abierta.
func (s *Service) CreateOrder(ctx context.Context, encounterID string, in OrderInput) (Order, error) {
	if err := in.validate(); err != nil {
		return Order{}, err
	}
	pr, _ := httpx.PrincipalFrom(ctx)
	var id string
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		patientID, err := s.canWrite(ctx, tx, encounterID, "order")
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `INSERT INTO records.orders (encounter_id, patient_id, author_id, cups_code, cups_version,
				quantity, priority, diagnosis_code, indication, created_at, site_id)
			SELECT $1, $2, $3, c.code, c.version, $5, $6, $7, $8, $9, $10 FROM reference.cups c WHERE c.code = $4
			RETURNING id`, encounterID, patientID, pr.UserID, in.CUPSCode, in.Quantity, in.Priority, in.DiagnosisCode,
			in.Indication, s.now(), pr.SiteID).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return bad("Procedimiento no encontrado", "Usa un código de la CUPS vigente")
		}
		if err != nil {
			return foreignKey(err)
		}
		return audited(ctx, tx, "records.order", "order", id, patientID)
	})
	if err != nil {
		return Order{}, err
	}
	out, err := s.orders(ctx, `o.id = $1`, id)
	if err != nil || len(out) == 0 {
		return Order{}, err
	}
	return out[0], nil
}

// CreatePrescription firma una fórmula médica en una atención abierta. Exige
// el registro profesional (ReTHUS) del que formula.
func (s *Service) CreatePrescription(ctx context.Context, encounterID string, in PrescriptionInput) (Prescription, error) {
	if err := in.validate(); err != nil {
		return Prescription{}, err
	}
	pr, _ := httpx.PrincipalFrom(ctx)
	now := s.now()
	var id string
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		patientID, err := s.canWrite(ctx, tx, encounterID, "prescription")
		if err != nil {
			return err
		}
		var name string
		var rethus *string
		if err := tx.QueryRow(ctx, `SELECT u.full_name, p.rethus FROM identity.users u
			LEFT JOIN encounters.practitioners p ON p.user_id = u.id WHERE u.id = $1`, pr.UserID).Scan(&name, &rethus); err != nil {
			return err
		}
		if rethus == nil {
			return httpx.Errf(http.StatusConflict, "Falta tu registro profesional (ReTHUS)",
				"La fórmula lleva el número de registro de quien la firma; talento humano lo registra")
		}
		var userType *string
		if s.coverage != nil {
			a, ok, err := s.coverage.On(ctx, patientID, now)
			if err != nil {
				return err
			}
			if ok {
				userType = &a.UserType
			}
		}
		validUntil := now.In(bogota).AddDate(0, 0, in.ValidDays).Format(time.DateOnly)
		err = tx.QueryRow(ctx, `INSERT INTO records.prescriptions (encounter_id, patient_id, site_id, author_id, prescriber_name,
				prescriber_rethus, user_type, diagnosis_code, valid_until, notes, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11) RETURNING id`,
			encounterID, patientID, pr.SiteID, pr.UserID, name, *rethus, userType, in.DiagnosisCode, validUntil, in.Notes, now).Scan(&id)
		if err != nil {
			return foreignKey(err)
		}
		for i, it := range in.Items {
			var funded bool
			err := tx.QueryRow(ctx, `SELECT upc_funded FROM reference.medications WHERE code = $1`, it.MedicationCode).Scan(&funded)
			if errors.Is(err, pgx.ErrNoRows) {
				return bad("Medicamento no encontrado", "Usa un medicamento del listado vigente")
			}
			if err != nil {
				return err
			}
			switch {
			case !funded && it.MIPRESNumber == nil:
				return bad("Este medicamento se prescribe en MIPRES",
					"No se financia con la UPC: escribe el número de prescripción MIPRES y la justificación")
			case funded && it.MIPRESNumber != nil:
				return bad("Este medicamento no va por MIPRES", "Se financia con la UPC")
			}
			if _, err := tx.Exec(ctx, `INSERT INTO records.prescription_items (prescription_id, line, medication_code, medication_version,
					dci, concentration, form, route, dose, frequency_hours, duration_days, total_units, total_units_words, indications,
					mipres_number, mipres_justification)
				SELECT $1, $2, m.code, m.version, m.dci, m.concentration, m.form, $4, $5, $6, $7, $8, $9, $10, $11, $12
				FROM reference.medications m WHERE m.code = $3`,
				id, i+1, it.MedicationCode, it.Route, it.Dose, it.FrequencyHours, it.DurationDays, it.TotalUnits,
				unitsInWords(it.TotalUnits), it.Indications, it.MIPRESNumber, it.MIPRESJustification); err != nil {
				return err
			}
		}
		return audited(ctx, tx, "records.prescription", "prescription", id, patientID)
	})
	if err != nil {
		return Prescription{}, err
	}
	out, err := s.prescriptions(ctx, `p.id = $1`, id)
	if err != nil || len(out) == 0 {
		return Prescription{}, err
	}
	return out[0], nil
}

// Cancel anula una orden o una fórmula propia, con el motivo. No borra nada.
func (s *Service) Cancel(ctx context.Context, kind, id, reason string) error {
	reason = strings.TrimSpace(reason)
	if !textBetween(reason, 10, 500) {
		return bad("Escribe el motivo de la anulación", "Entre 10 y 500 caracteres")
	}
	table := map[string]string{"order": "records.orders", "prescription": "records.prescriptions"}[kind]
	pr, _ := httpx.PrincipalFrom(ctx)
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var author, patientID string
		err := tx.QueryRow(ctx, `SELECT t.author_id, t.patient_id FROM `+table+` t
			JOIN encounters.encounters e ON e.id = t.encounter_id WHERE t.id = $1 AND e.site_id = $2`, id, pr.SiteID).Scan(&author, &patientID)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		if author != pr.UserID {
			return httpx.Errf(http.StatusForbidden, "Solo quien la firmó la anula", "")
		}
		tag, err := tx.Exec(ctx, `INSERT INTO records.cancellations (target_type, target_id, reason, cancelled_by, cancelled_at)
			VALUES ($1, $2, $3, $4, $5) ON CONFLICT DO NOTHING`, kind, id, reason, pr.UserID, s.now())
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpx.Errf(http.StatusConflict, "Ya estaba anulada", "")
		}
		return audited(ctx, tx, "records."+kind+"_cancel", kind, id, patientID)
	})
}

// PatientOrders devuelve las órdenes del paciente, con las mismas reglas de
// lectura que la historia (relación de cuidado o acceso de emergencia).
func (s *Service) PatientOrders(ctx context.Context, patientID string) ([]Order, error) {
	if err := s.inTx(ctx, func(tx pgx.Tx) error { return s.readable(ctx, tx, patientID, "") }); err != nil {
		return nil, err
	}
	return s.orders(ctx, `o.patient_id = $1`, patientID)
}

// PatientPrescriptions devuelve las fórmulas del paciente, con las mismas reglas.
func (s *Service) PatientPrescriptions(ctx context.Context, patientID string) ([]Prescription, error) {
	if err := s.inTx(ctx, func(tx pgx.Tx) error { return s.readable(ctx, tx, patientID, "") }); err != nil {
		return nil, err
	}
	return s.prescriptions(ctx, `p.patient_id = $1`, patientID)
}

func (s *Service) orders(ctx context.Context, where string, args ...any) ([]Order, error) {
	rows, err := s.db.Query(ctx, `SELECT o.id, o.encounter_id, o.patient_id, o.author_id, u.full_name, c.code, c.description,
			o.cups_version, o.quantity, o.priority, o.diagnosis_code, o.indication, o.created_at, x.reason, x.cancelled_by, x.cancelled_at
		FROM records.orders o JOIN identity.users u ON u.id = o.author_id JOIN reference.cups c ON c.code = o.cups_code
		LEFT JOIN records.cancellations x ON x.target_type = 'order' AND x.target_id = o.id
		WHERE `+where+` ORDER BY o.created_at DESC LIMIT 200`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Order, error) {
		var o Order
		var reason, by *string
		var at *time.Time
		err := r.Scan(&o.ID, &o.EncounterID, &o.PatientID, &o.AuthorID, &o.AuthorName, &o.Procedure.Code, &o.Procedure.Description,
			&o.Procedure.Version, &o.Quantity, &o.Priority, &o.DiagnosisCode, &o.Indication, &o.CreatedAt, &reason, &by, &at)
		if reason != nil {
			o.Cancellation = &Cancellation{Reason: *reason, CancelledBy: *by, CancelledAt: *at}
		}
		return o, err
	})
}

func (s *Service) prescriptions(ctx context.Context, where string, args ...any) ([]Prescription, error) {
	rows, err := s.db.Query(ctx, `SELECT p.id, p.encounter_id, p.patient_id, st.name, p.author_id, p.prescriber_name, p.prescriber_rethus,
			p.user_type, p.diagnosis_code, to_char(p.valid_until, 'YYYY-MM-DD'), p.notes, p.created_at, x.reason, x.cancelled_by, x.cancelled_at
		FROM records.prescriptions p JOIN platform.sites st ON st.id = p.site_id
		LEFT JOIN records.cancellations x ON x.target_type = 'prescription' AND x.target_id = p.id
		WHERE `+where+` ORDER BY p.created_at DESC LIMIT 200`, args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Prescription, error) {
		var p Prescription
		var reason, by *string
		var at *time.Time
		err := r.Scan(&p.ID, &p.EncounterID, &p.PatientID, &p.SiteName, &p.AuthorID, &p.PrescriberName, &p.PrescriberRethus,
			&p.UserType, &p.DiagnosisCode, &p.ValidUntil, &p.Notes, &p.CreatedAt, &reason, &by, &at)
		if reason != nil {
			p.Cancellation = &Cancellation{Reason: *reason, CancelledBy: *by, CancelledAt: *at}
		}
		p.Items = []Item{}
		return p, err
	})
	if err != nil || len(list) == 0 {
		return list, err
	}
	ids := make([]string, 0, len(list))
	byID := map[string]*Prescription{}
	for i := range list {
		ids = append(ids, list[i].ID)
		byID[list[i].ID] = &list[i]
	}
	pids := make([]string, 0, len(list))
	for i := range list {
		pids = append(pids, list[i].PatientID)
	}
	people, err := s.patients.Summaries(ctx, pids)
	if err != nil {
		return nil, err
	}
	for i := range list {
		if pt, ok := people[list[i].PatientID]; ok {
			list[i].PatientName, list[i].PatientDocument = pt.FullName, pt.DocumentType+" "+pt.DocumentNumber
		}
	}
	items, err := s.db.Query(ctx, `SELECT prescription_id, line, medication_code, medication_version, dci, concentration, form, route,
			dose, frequency_hours, duration_days, total_units, total_units_words, indications, mipres_number, mipres_justification
		FROM records.prescription_items WHERE prescription_id = ANY($1::uuid[]) ORDER BY prescription_id, line`, ids)
	if err != nil {
		return nil, err
	}
	defer items.Close()
	for items.Next() {
		var pid string
		var it Item
		if err := items.Scan(&pid, &it.Line, &it.MedicationCode, &it.MedicationVersion, &it.DCI, &it.Concentration, &it.Form,
			&it.Route, &it.Dose, &it.FrequencyHours, &it.DurationDays, &it.TotalUnits, &it.TotalUnitsWords, &it.Indications,
			&it.MIPRESNumber, &it.MIPRESJustification); err != nil {
			return nil, err
		}
		byID[pid].Items = append(byID[pid].Items, it)
	}
	return list, items.Err()
}

// SearchCUPS busca procedimientos por código o descripción (máximo 20).
func (s *Service) SearchCUPS(ctx context.Context, q string) ([]Code, error) {
	q = strings.TrimSpace(q)
	if utf8.RuneCountInString(q) < 2 {
		return []Code{}, nil
	}
	rows, err := s.db.Query(ctx, `SELECT code, description, version FROM reference.cups
		WHERE code LIKE upper($1) || '%' OR public.unaccent('public.unaccent', lower(description)) LIKE '%' || public.unaccent('public.unaccent', lower($1)) || '%'
		ORDER BY code LIMIT 20`, likeEscape(q))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Code])
}

// SearchMedications busca en el listado por nombre genérico (máximo 20).
func (s *Service) SearchMedications(ctx context.Context, q string) ([]Medication, error) {
	q = strings.TrimSpace(q)
	if utf8.RuneCountInString(q) == 1 {
		return []Medication{}, nil
	}
	// Sin texto: el listado completo (hasta 200), para los catálogos de inventario.
	limit := 20
	if q == "" {
		limit = 200
	}
	rows, err := s.db.Query(ctx, `SELECT code, dci, concentration, form, version, upc_funded FROM reference.medications
		WHERE public.unaccent('public.unaccent', lower(dci)) LIKE public.unaccent('public.unaccent', lower($1)) || '%'
		ORDER BY dci, concentration LIMIT $2`, likeEscape(q), limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Medication])
}

func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}
