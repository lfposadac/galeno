// Package accidents guarda los datos de los accidentes de tránsito y los
// eventos catastróficos que pide el Formulario Único de Reclamación (FUR) de
// la ADRES (Circular ADRES 3 de 2026): el evento, el vehículo y su seguro, el
// propietario, el conductor, la atención, la remisión y el transporte. Con
// ellos decide a quién se reclama (aseguradora SOAT o ADRES) y dice qué falta
// para radicar. La factura y el detalle de servicios (FUR SERVICIOS) llegan
// con el módulo de facturación.
package accidents

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lfposadac/galeno/internal/modules/encounters"
	"github.com/lfposadac/galeno/internal/modules/patients"
	"github.com/lfposadac/galeno/internal/platform/audit"
	"github.com/lfposadac/galeno/internal/platform/httpx"
)

// CodeVersion es la versión de las listas de códigos que usa cada registro.
const CodeVersion = "circular-adres-3-2026"

// SIRASFrom es la fecha desde la que el radicado SIRAS es obligatorio.
var SIRASFrom = time.Date(2023, 6, 1, 0, 0, 0, 0, time.UTC)

// Encounters es lo que el módulo necesita de las atenciones.
type Encounters interface {
	Get(ctx context.Context, id string) (encounters.Encounter, error)
}

// Patients da los datos de la víctima que pide el formulario.
type Patients interface {
	Get(ctx context.Context, actor, id string) (patients.Patient, error)
}

type Service struct {
	db         *pgxpool.Pool
	encounters Encounters
	patients   Patients
	now        func() time.Time
}

func NewService(db *pgxpool.Pool, e Encounters, p Patients, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{db: db, encounters: e, patients: p, now: now}
}

var (
	errNotFound = httpx.Errf(http.StatusNotFound, "No encontrado", "")
	plateRe     = regexp.MustCompile(`^[A-Z0-9]{3,10}$`)
	codeRe      = regexp.MustCompile(`^[A-Z0-9-]{1,20}$`)
	insurerRe   = regexp.MustCompile(`^[A-Z0-9]{1,6}$`)
	divipolaRe  = regexp.MustCompile(`^[0-9]{5}$`)
	phoneRe     = regexp.MustCompile(`^(3[0-9]{9}|60[0-9]{8})$`)
	habRe       = regexp.MustCompile(`^[0-9]{10,12}$`)
	docRe       = regexp.MustCompile(`^[A-Z0-9-]{3,20}$`)
	ownerDocs   = map[string]bool{"CC": true, "CE": true, "CD": true, "PA": true, "PE": true, "DE": true, "PT": true, "NI": true}
	driverDocs  = map[string]bool{"TI": true, "CC": true, "CE": true, "CD": true, "PA": true, "PE": true, "DE": true, "PT": true, "SC": true, "AS": true, "MS": true}
	staffDocs   = map[string]bool{"CC": true, "CE": true, "CD": true, "PA": true, "PE": true, "DE": true, "PT": true}
)

func bad(title, detail string) error { return httpx.Errf(http.StatusBadRequest, title, detail) }

// Person es el propietario o el conductor del vehículo.
type Person struct {
	DocumentType     string  `json:"document_type"`
	DocumentNumber   string  `json:"document_number"`
	FirstName        string  `json:"first_name"`
	MiddleName       *string `json:"middle_name"`
	FirstSurname     *string `json:"first_surname"`
	SecondSurname    *string `json:"second_surname"`
	Address          *string `json:"address"`
	Phone            *string `json:"phone"`
	MunicipalityCode *string `json:"municipality_code"`
}

// Remission es el traslado secundario a otro prestador.
type Remission struct {
	AmbulancePlate             string    `json:"ambulance_plate"`
	ServiceType                string    `json:"service_type"`
	ReferringProvider          string    `json:"referring_provider"`
	ReceivingProvider          string    `json:"receiving_provider"`
	ReceivingProfessionalDocTy string    `json:"receiving_professional_document_type"`
	ReceivingProfessionalDoc   string    `json:"receiving_professional_document_number"`
	AcceptedAt                 time.Time `json:"accepted_at"`
}

// Transport es el transporte primario desde el sitio del evento.
type Transport struct {
	ServiceType        string `json:"service_type"`
	AmbulancePlate     string `json:"ambulance_plate"`
	ReceivingProvider  string `json:"receiving_provider"`
	PickupAddress      string `json:"pickup_address"`
	DestinationAddress string `json:"destination_address"`
}

// Input son los datos que registra admisiones.
type Input struct {
	Nature           string     `json:"nature"`
	OtherDescription *string    `json:"other_description"`
	VictimCondition  *string    `json:"victim_condition"`
	OccurredOn       string     `json:"occurred_on"`
	Zone             string     `json:"zone"`
	MunicipalityCode string     `json:"municipality_code"`
	Address          string     `json:"address"`
	Description      string     `json:"description"`
	Insured          bool       `json:"insured"`
	InsuranceStatus  *string    `json:"insurance_status"`
	Plate            *string    `json:"plate"`
	VehicleType      *string    `json:"vehicle_type"`
	InsurerCode      *string    `json:"insurer_code"`
	PolicyNumber     *string    `json:"policy_number"`
	PolicyFrom       *string    `json:"policy_from"`
	PolicyTo         *string    `json:"policy_to"`
	SirasNumber      *string    `json:"siras_number"`
	TopeExhausted    *bool      `json:"tope_exhausted"`
	Owner            *Person    `json:"owner"`
	Driver           *Person    `json:"driver"`
	Osteosynthesis   bool       `json:"osteosynthesis"`
	CareType         string     `json:"care_type"`
	Remission        *Remission `json:"remission"`
	Transport        *Transport `json:"transport"`
}

// Event es lo registrado, con a quién se reclama y qué falta para radicar.
type Event struct {
	Input
	EncounterID string    `json:"encounter_id"`
	PatientID   string    `json:"patient_id"`
	CodeVersion string    `json:"code_version"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	UpdatedBy   string    `json:"updated_by"`
	// Payer: soat (la aseguradora del vehículo) o adres.
	Payer   string   `json:"payer"`
	Missing []string `json:"missing"`
}

func trim(p **string, upper bool) {
	if *p == nil {
		return
	}
	v := strings.TrimSpace(**p)
	if upper {
		v = strings.ToUpper(v)
	}
	if v == "" {
		*p = nil
		return
	}
	*p = &v
}

func (p *Person) normalize() {
	p.DocumentType = strings.ToUpper(strings.TrimSpace(p.DocumentType))
	p.DocumentNumber = strings.ToUpper(strings.TrimSpace(p.DocumentNumber))
	p.FirstName = strings.TrimSpace(p.FirstName)
	trim(&p.MiddleName, false)
	trim(&p.FirstSurname, false)
	trim(&p.SecondSurname, false)
	trim(&p.Address, false)
	trim(&p.Phone, false)
	trim(&p.MunicipalityCode, false)
}

func textMax(s string, n int) bool { return utf8.RuneCountInString(s) <= n }

func (p *Person) validate(who string, docs map[string]bool) error {
	p.normalize()
	switch {
	case !docs[p.DocumentType]:
		return bad("Tipo de documento inválido: "+who, "")
	case !docRe.MatchString(p.DocumentNumber):
		return bad("Número de documento inválido: "+who, "Letras, números y guiones, hasta 20")
	case p.FirstName == "" || !textMax(p.FirstName, 30):
		return bad("Escribe el primer nombre o la razón social: "+who, "Hasta 30 caracteres")
	case p.DocumentType != "NI" && p.FirstSurname == nil:
		return bad("Escribe el primer apellido: "+who, "")
	}
	for _, v := range []*string{p.MiddleName, p.FirstSurname, p.SecondSurname} {
		if v != nil && !textMax(*v, 30) {
			return bad("Nombres y apellidos hasta 30 caracteres: "+who, "")
		}
	}
	if p.Address != nil && !textMax(*p.Address, 100) {
		return bad("Dirección hasta 100 caracteres: "+who, "")
	}
	if p.Phone != nil && !phoneRe.MatchString(*p.Phone) {
		return bad("Teléfono inválido: "+who, "10 dígitos: celular que empieza por 3 o fijo 60 + indicativo + número")
	}
	if p.MunicipalityCode != nil && !divipolaRe.MatchString(*p.MunicipalityCode) {
		return bad("Municipio inválido: "+who, "Código DIVIPOLA de 5 dígitos")
	}
	return nil
}

func date(s *string, label string) (*time.Time, error) {
	if s == nil {
		return nil, nil
	}
	t, err := time.Parse(time.DateOnly, *s)
	if err != nil {
		return nil, bad("Fecha inválida: "+label, "AAAA-MM-DD")
	}
	return &t, nil
}

// validate revisa formatos, listas y combinaciones imposibles. Lo que solo
// falta para radicar no es error: queda en Missing.
func (in *Input) validate(codes map[string]map[string]bool, today time.Time) error {
	in.Nature, in.Zone, in.CareType = strings.TrimSpace(in.Nature), strings.TrimSpace(in.Zone), strings.TrimSpace(in.CareType)
	in.MunicipalityCode, in.Address, in.Description = strings.TrimSpace(in.MunicipalityCode), strings.TrimSpace(in.Address), strings.TrimSpace(in.Description)
	trim(&in.OtherDescription, false)
	trim(&in.VictimCondition, false)
	trim(&in.InsuranceStatus, false)
	trim(&in.Plate, true)
	if in.Plate != nil {
		v := strings.ReplaceAll(strings.ReplaceAll(*in.Plate, "-", ""), " ", "")
		in.Plate = &v
	}
	trim(&in.VehicleType, false)
	trim(&in.InsurerCode, true)
	trim(&in.PolicyNumber, true)
	trim(&in.PolicyFrom, false)
	trim(&in.PolicyTo, false)
	trim(&in.SirasNumber, true)
	accident := in.Nature == "01"
	if !codes["event_nature"][in.Nature] {
		return bad("Naturaleza del evento inválida", "Códigos de la Circular ADRES 3 de 2026")
	}
	if (in.Nature == "17") != (in.OtherDescription != nil) {
		return bad("Describe el otro evento solo si la naturaleza es «Otro»", "Con el número del acto administrativo que lo declaró")
	}
	if in.OtherDescription != nil && (utf8.RuneCountInString(*in.OtherDescription) < 3 || !textMax(*in.OtherDescription, 40)) {
		return bad("Descripción del otro evento inválida", "Entre 3 y 40 caracteres")
	}
	on, err := time.Parse(time.DateOnly, in.OccurredOn)
	if err != nil {
		return bad("Fecha del evento inválida", "AAAA-MM-DD")
	}
	if on.After(today) {
		return bad("La fecha del evento no puede ser futura", "")
	}
	if in.Zone != "01" && in.Zone != "02" {
		return bad("Zona inválida", "01 rural o 02 urbana")
	}
	if !divipolaRe.MatchString(in.MunicipalityCode) {
		return bad("Municipio del evento inválido", "Código DIVIPOLA de 5 dígitos")
	}
	if utf8.RuneCountInString(in.Address) < 3 || !textMax(in.Address, 100) {
		return bad("Dirección del evento inválida", "Entre 3 y 100 caracteres")
	}
	if n := utf8.RuneCountInString(in.Description); n < 100 || n > 1000 || strings.Contains(in.Description, ",") {
		return bad("Descripción del evento inválida", "Entre 100 y 1000 caracteres, sin comas")
	}
	if !accident && (in.VictimCondition != nil || in.InsuranceStatus != nil || in.Insured || in.Plate != nil || in.VehicleType != nil ||
		in.InsurerCode != nil || in.PolicyNumber != nil || in.Owner != nil || in.Driver != nil || in.TopeExhausted != nil || in.SirasNumber != nil) {
		return bad("Los datos del vehículo, el propietario y el conductor son solo de accidentes de tránsito", "")
	}
	if accident {
		if in.VictimCondition == nil || !codes["victim_condition"][*in.VictimCondition] {
			return bad("Condición de la víctima inválida", "01 conductor, 02 peatón, 03 ocupante o 04 ciclista")
		}
		if in.Insured == (in.InsuranceStatus != nil) {
			return bad("Indica si el vehículo tiene SOAT vigente o, si no, su estado de aseguramiento", "insured o insurance_status, uno solo")
		}
		if in.InsuranceStatus != nil && !codes["insurance_status"][*in.InsuranceStatus] {
			return bad("Estado de aseguramiento inválido", "2, 3, 4, 6, 7 u 8")
		}
		if in.Plate != nil && !plateRe.MatchString(*in.Plate) {
			return bad("Placa inválida", "Letras y números, hasta 10, sin guiones")
		}
		if in.VehicleType != nil && !codes["vehicle_type"][*in.VehicleType] {
			return bad("Tipo de vehículo inválido", "")
		}
		if in.InsurerCode != nil && !insurerRe.MatchString(*in.InsurerCode) {
			return bad("Código de aseguradora inválido", "Hasta 6 letras o números")
		}
		for _, v := range []*string{in.PolicyNumber, in.SirasNumber} {
			if v != nil && !codeRe.MatchString(*v) {
				return bad("Número de póliza o de radicado SIRAS inválido", "Letras, números y guiones, hasta 20")
			}
		}
		from, err := date(in.PolicyFrom, "inicio de la vigencia")
		if err != nil {
			return err
		}
		to, err := date(in.PolicyTo, "fin de la vigencia")
		if err != nil {
			return err
		}
		if from != nil && to != nil && from.After(*to) {
			return bad("La vigencia de la póliza termina antes de empezar", "")
		}
		if in.Owner != nil {
			if err := in.Owner.validate("propietario", ownerDocs); err != nil {
				return err
			}
		}
		if in.Driver != nil {
			if err := in.Driver.validate("conductor", driverDocs); err != nil {
				return err
			}
		}
	}
	if !codes["care_type"][in.CareType] {
		return bad("Tipo de atención inválido", "1 a 8")
	}
	needsRemission := in.CareType == "3" || in.CareType == "7" || in.CareType == "8"
	needsTransport := in.CareType == "2" || in.CareType == "6" || in.CareType == "8"
	if (in.Remission != nil) != needsRemission {
		return bad("La remisión va solo con transporte secundario", "Tipos de atención 3, 7 y 8")
	}
	if (in.Transport != nil) != needsTransport {
		return bad("El transporte va solo con transporte primario", "Tipos de atención 2, 6 y 8")
	}
	if r := in.Remission; r != nil {
		r.AmbulancePlate = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(r.AmbulancePlate), "-", ""))
		r.ReceivingProfessionalDocTy = strings.ToUpper(strings.TrimSpace(r.ReceivingProfessionalDocTy))
		r.ReceivingProfessionalDoc = strings.ToUpper(strings.TrimSpace(r.ReceivingProfessionalDoc))
		switch {
		case !plateRe.MatchString(r.AmbulancePlate):
			return bad("Placa de la ambulancia inválida", "")
		case !codes["ambulance_service"][r.ServiceType]:
			return bad("Tipo de servicio de la ambulancia inválido", "1 básico o 2 medicalizado")
		case !habRe.MatchString(r.ReferringProvider) || !habRe.MatchString(r.ReceivingProvider):
			return bad("Código de habilitación inválido", "Código del REPS con la sede, solo dígitos")
		case !staffDocs[r.ReceivingProfessionalDocTy] || !docRe.MatchString(r.ReceivingProfessionalDoc):
			return bad("Documento del profesional que recibe inválido", "")
		case r.AcceptedAt.IsZero():
			return bad("Falta la fecha y hora de aceptación de la remisión", "")
		}
	}
	if t := in.Transport; t != nil {
		t.AmbulancePlate = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(t.AmbulancePlate), "-", ""))
		t.PickupAddress, t.DestinationAddress = strings.TrimSpace(t.PickupAddress), strings.TrimSpace(t.DestinationAddress)
		switch {
		case !codes["ambulance_service"][t.ServiceType]:
			return bad("Tipo de servicio de la ambulancia inválido", "1 básico o 2 medicalizado")
		case !plateRe.MatchString(t.AmbulancePlate):
			return bad("Placa de la ambulancia inválida", "")
		case !habRe.MatchString(t.ReceivingProvider):
			return bad("Código de habilitación inválido", "Código del REPS con la sede, solo dígitos")
		case t.PickupAddress == "" || !textMax(t.PickupAddress, 100) || t.DestinationAddress == "" || !textMax(t.DestinationAddress, 100):
			return bad("Escribe las direcciones de recogida y de destino", "Hasta 100 caracteres")
		}
	}
	return nil
}

// payer: con SOAT vigente se reclama a la aseguradora; en lo demás, a la ADRES.
func (in *Input) payer() string {
	if in.Nature == "01" && in.Insured {
		return "soat"
	}
	return "adres"
}

// missing dice qué pide el instructivo para radicar y aún no está.
func (in *Input) missing(victim patients.Patient) []string {
	out := []string{}
	add := func(cond bool, what string) {
		if cond {
			out = append(out, what)
		}
	}
	add(victim.Address == nil, "la dirección de residencia de la víctima")
	add(victim.MunicipalityCode == nil, "el municipio de residencia de la víctima")
	add(victim.Phone == nil || !phoneRe.MatchString(strings.ReplaceAll(*victim.Phone, " ", "")),
		"el teléfono de la víctima con 10 dígitos")
	if in.Nature == "01" {
		status := ""
		if in.InsuranceStatus != nil {
			status = *in.InsuranceStatus
		}
		in4 := func(list ...string) bool {
			for _, v := range list {
				if v == status {
					return true
				}
			}
			return false
		}
		add((in.Insured || in4("2", "4", "6", "7")) && in.Plate == nil, "la placa del vehículo")
		add(status != "3" && in.VehicleType == nil, "el tipo de vehículo")
		policy := in.Insured || in4("4", "6")
		add(policy && in.InsurerCode == nil, "el código de la aseguradora")
		add(policy && in.PolicyNumber == nil, "el número de la póliza SOAT")
		add(policy && (in.PolicyFrom == nil || in.PolicyTo == nil), "la vigencia de la póliza")
		on, _ := time.Parse(time.DateOnly, in.OccurredOn)
		add(!on.Before(SIRASFrom) && in.SirasNumber == nil, "el número de radicado SIRAS")
		add(status == "6" && in.TopeExhausted == nil, "si se cobra por agotamiento del tope de la aseguradora")
		add(in4("2", "4", "6", "8") && in.Owner == nil, "los datos del propietario")
		if o := in.Owner; o != nil && o.DocumentType != "NI" && in4("2", "4", "6", "8") {
			add(o.Address == nil || o.Phone == nil || o.MunicipalityCode == nil, "la dirección, el teléfono y el municipio del propietario")
		}
		add(in4("2", "4", "6", "7", "8") && in.Driver == nil, "los datos del conductor")
		if d := in.Driver; d != nil && in4("2", "4", "6", "7", "8") {
			add(d.Address == nil || d.Phone == nil || d.MunicipalityCode == nil, "la dirección, el teléfono y el municipio del conductor")
		}
	}
	add(true, "el número de la factura, que llega con el módulo de facturación")
	return out
}

func (s *Service) codes(ctx context.Context) (map[string]map[string]bool, error) {
	rows, err := s.db.Query(ctx, `SELECT list, code FROM reference.fur_codes WHERE version = $1`, CodeVersion)
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]bool{}
	defer rows.Close()
	for rows.Next() {
		var l, c string
		if err := rows.Scan(&l, &c); err != nil {
			return nil, err
		}
		if out[l] == nil {
			out[l] = map[string]bool{}
		}
		out[l][c] = true
	}
	return out, rows.Err()
}

// Code es un código de las listas del formulario.
type Code struct {
	List    string `json:"list"`
	Code    string `json:"code"`
	Name    string `json:"name"`
	Version string `json:"version"`
}

// Codes devuelve las listas vigentes para los formularios.
func (s *Service) Codes(ctx context.Context) ([]Code, error) {
	rows, err := s.db.Query(ctx, `SELECT list, code, name, version FROM reference.fur_codes WHERE version = $1 ORDER BY list, code`, CodeVersion)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Code])
}

func (s *Service) encounter(ctx context.Context, id string) (encounters.Encounter, error) {
	if !httpx.ValidUUID(id) {
		return encounters.Encounter{}, errNotFound
	}
	pr, _ := httpx.PrincipalFrom(ctx)
	e, err := s.encounters.Get(ctx, id)
	if err != nil {
		return e, err
	}
	if e.SiteID != pr.SiteID {
		return e, errNotFound
	}
	return e, nil
}

func record(ctx context.Context, tx pgx.Tx, action, encounterID, patientID string) error {
	pr, _ := httpx.PrincipalFrom(ctx)
	return audit.Record(ctx, tx, audit.Event{ActorID: pr.UserID, Action: action, ResourceType: "accident_event",
		ResourceID: encounterID, PatientID: patientID, SiteID: pr.SiteID, RequestID: httpx.RequestID(ctx)})
}

// Save registra o reemplaza los datos del evento de una atención de la sede.
func (s *Service) Save(ctx context.Context, encounterID string, in Input) (Event, error) {
	e, err := s.encounter(ctx, encounterID)
	if err != nil {
		return Event{}, err
	}
	codes, err := s.codes(ctx)
	if err != nil {
		return Event{}, err
	}
	now := s.now()
	today, _ := time.Parse(time.DateOnly, now.In(time.FixedZone("COT", -5*3600)).Format(time.DateOnly))
	if err := in.validate(codes, today); err != nil {
		return Event{}, err
	}
	pr, _ := httpx.PrincipalFrom(ctx)
	j := func(v any) any {
		if v == nil {
			return nil
		}
		b, _ := json.Marshal(v)
		if string(b) == "null" {
			return nil
		}
		return b
	}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var previous []byte
		err := tx.QueryRow(ctx, `SELECT to_jsonb(ev) FROM accidents.events ev WHERE encounter_id = $1 FOR UPDATE`, encounterID).Scan(&previous)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if previous != nil {
			if _, err := tx.Exec(ctx, `INSERT INTO accidents.event_history (encounter_id, previous, changed_by, changed_at) VALUES ($1, $2, $3, $4)`,
				encounterID, previous, pr.UserID, now); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `INSERT INTO accidents.events (encounter_id, patient_id, code_version, nature, other_description, victim_condition,
				occurred_on, zone, municipality_code, address, description, insured, insurance_status, plate, vehicle_type, insurer_code,
				policy_number, policy_from, policy_to, siras_number, tope_exhausted, owner, driver, osteosynthesis, care_type, remission, transport,
				created_at, updated_at, updated_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23, $24, $25, $26, $27, $28, $28, $29)
			ON CONFLICT (encounter_id) DO UPDATE SET code_version = EXCLUDED.code_version, nature = EXCLUDED.nature,
				other_description = EXCLUDED.other_description, victim_condition = EXCLUDED.victim_condition, occurred_on = EXCLUDED.occurred_on,
				zone = EXCLUDED.zone, municipality_code = EXCLUDED.municipality_code, address = EXCLUDED.address, description = EXCLUDED.description,
				insured = EXCLUDED.insured, insurance_status = EXCLUDED.insurance_status, plate = EXCLUDED.plate, vehicle_type = EXCLUDED.vehicle_type,
				insurer_code = EXCLUDED.insurer_code, policy_number = EXCLUDED.policy_number, policy_from = EXCLUDED.policy_from,
				policy_to = EXCLUDED.policy_to, siras_number = EXCLUDED.siras_number, tope_exhausted = EXCLUDED.tope_exhausted,
				owner = EXCLUDED.owner, driver = EXCLUDED.driver, osteosynthesis = EXCLUDED.osteosynthesis, care_type = EXCLUDED.care_type,
				remission = EXCLUDED.remission, transport = EXCLUDED.transport, updated_at = EXCLUDED.updated_at, updated_by = EXCLUDED.updated_by`,
			encounterID, e.PatientID, CodeVersion, in.Nature, in.OtherDescription, in.VictimCondition, in.OccurredOn, in.Zone, in.MunicipalityCode,
			in.Address, in.Description, in.Insured, in.InsuranceStatus, in.Plate, in.VehicleType, in.InsurerCode, in.PolicyNumber, in.PolicyFrom,
			in.PolicyTo, in.SirasNumber, in.TopeExhausted, j(in.Owner), j(in.Driver), in.Osteosynthesis, in.CareType, j(in.Remission), j(in.Transport),
			now, pr.UserID)
		if err != nil {
			return err
		}
		action := "accidents.create"
		if previous != nil {
			action = "accidents.update"
		}
		return record(ctx, tx, action, encounterID, e.PatientID)
	})
	if err != nil {
		return Event{}, err
	}
	return s.load(ctx, e)
}

const cols = `nature, other_description, victim_condition, occurred_on::text, zone, municipality_code, address, description, insured,
	insurance_status, plate, vehicle_type, insurer_code, policy_number, policy_from::text, policy_to::text, siras_number, tope_exhausted,
	owner, driver, osteosynthesis, care_type, remission, transport, encounter_id, patient_id, code_version, created_at, updated_at, updated_by`

func scanEvent(row pgx.Row) (Event, error) {
	var ev Event
	var owner, driver, remission, transport []byte
	err := row.Scan(&ev.Nature, &ev.OtherDescription, &ev.VictimCondition, &ev.OccurredOn, &ev.Zone, &ev.MunicipalityCode, &ev.Address,
		&ev.Description, &ev.Insured, &ev.InsuranceStatus, &ev.Plate, &ev.VehicleType, &ev.InsurerCode, &ev.PolicyNumber, &ev.PolicyFrom,
		&ev.PolicyTo, &ev.SirasNumber, &ev.TopeExhausted, &owner, &driver, &ev.Osteosynthesis, &ev.CareType, &remission, &transport,
		&ev.EncounterID, &ev.PatientID, &ev.CodeVersion, &ev.CreatedAt, &ev.UpdatedAt, &ev.UpdatedBy)
	if err != nil {
		return ev, err
	}
	for _, p := range []struct {
		raw []byte
		dst any
	}{{owner, &ev.Owner}, {driver, &ev.Driver}, {remission, &ev.Remission}, {transport, &ev.Transport}} {
		if p.raw != nil {
			if err := json.Unmarshal(p.raw, p.dst); err != nil {
				return ev, err
			}
		}
	}
	return ev, nil
}

func (s *Service) load(ctx context.Context, e encounters.Encounter) (Event, error) {
	ev, err := scanEvent(s.db.QueryRow(ctx, `SELECT `+cols+` FROM accidents.events WHERE encounter_id = $1`, e.ID))
	if errors.Is(err, pgx.ErrNoRows) {
		return ev, httpx.Errf(http.StatusNotFound, "Esta atención no tiene accidente ni evento registrado", "")
	}
	if err != nil {
		return ev, err
	}
	pr, _ := httpx.PrincipalFrom(ctx)
	victim, err := s.patients.Get(ctx, pr.UserID, e.PatientID)
	if err != nil {
		return ev, err
	}
	ev.Payer, ev.Missing = ev.payer(), ev.missing(victim)
	return ev, nil
}

// Get devuelve el evento de la atención y registra la lectura.
func (s *Service) Get(ctx context.Context, encounterID string) (Event, error) {
	e, err := s.encounter(ctx, encounterID)
	if err != nil {
		return Event{}, err
	}
	ev, err := s.load(ctx, e)
	if err != nil {
		return ev, err
	}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error { return record(ctx, tx, "accidents.read", encounterID, e.PatientID) })
	return ev, err
}

// Row es una fila de la bandeja de reclamaciones de la sede.
type Row struct {
	EncounterID     string    `json:"encounter_id"`
	AdmissionNumber string    `json:"admission_number"`
	PatientName     string    `json:"patient_name"`
	Nature          string    `json:"nature"`
	OccurredOn      string    `json:"occurred_on"`
	Payer           string    `json:"payer"`
	Missing         int       `json:"missing"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// List es la bandeja: los eventos de la sede, del más reciente al más antiguo.
func (s *Service) List(ctx context.Context) ([]Row, error) {
	pr, _ := httpx.PrincipalFrom(ctx)
	rows, err := s.db.Query(ctx, `SELECT `+cols+` FROM accidents.events ev
		WHERE EXISTS (SELECT 1 FROM encounters.encounters e WHERE e.id = ev.encounter_id AND e.site_id = $1)
		ORDER BY occurred_on DESC, updated_at DESC LIMIT 500`, pr.SiteID)
	if err != nil {
		return nil, err
	}
	events, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Event, error) { return scanEvent(r) })
	if err != nil {
		return nil, err
	}
	out := make([]Row, 0, len(events))
	for _, ev := range events {
		e, err := s.encounters.Get(ctx, ev.EncounterID)
		if err != nil {
			return nil, err
		}
		victim, err := s.patients.Get(ctx, pr.UserID, ev.PatientID)
		if err != nil {
			return nil, err
		}
		out = append(out, Row{EncounterID: ev.EncounterID, AdmissionNumber: e.AdmissionNumber, PatientName: e.Patient.FullName,
			Nature: ev.Nature, OccurredOn: ev.OccurredOn, Payer: ev.payer(), Missing: len(ev.missing(victim)), UpdatedAt: ev.UpdatedAt})
	}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		return audit.Record(ctx, tx, audit.Event{ActorID: pr.UserID, Action: "accidents.list", ResourceType: "accident_event",
			SiteID: pr.SiteID, RequestID: httpx.RequestID(ctx)})
	})
	return out, err
}
