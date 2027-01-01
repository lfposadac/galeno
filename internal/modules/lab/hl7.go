package lab

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/lfposadac/galeno/internal/platform/hl7"
	"github.com/lfposadac/galeno/internal/platform/httpx"
)

// Interfaz con el LIS en HL7 v2.5.1: la orden sale como ORM^O01 y el
// resultado entra como ORU^R01 (solo exámenes con parámetros; cultivos y
// patología se reportan en la consola). El resultado entra preliminar: lo
// valida bacteriología como cualquier otro.

const hl7Version = "2.5.1"

func controlID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return strings.ToUpper(hex.EncodeToString(b[:]))
}

func hl7Time(t time.Time) string { return t.In(bogota).Format("20060102150405-0700") }

// OrderMessage devuelve la orden de una muestra como ORM^O01 para el LIS.
func (s *Service) OrderMessage(ctx context.Context, id string) (string, error) {
	smp, err := s.Sample(ctx, id)
	if err != nil {
		return "", err
	}
	if smp.Status == "rejected" {
		return "", conflict("La muestra fue rechazada", "")
	}
	pr := principal(ctx)
	people, err := s.patients.Summaries(ctx, []string{smp.PatientID})
	if err != nil {
		return "", err
	}
	pt := people[smp.PatientID]
	birth := strings.ReplaceAll(pt.BirthDate, "-", "")
	priority := map[string]string{"urgent": "S", "routine": "R"}[smp.Priority]
	var b hl7.Builder
	b.Add("MSH", "GALENO", pr.SiteID, "LIS", "LAB", hl7Time(s.now()), "", []string{"ORM", "O01", "ORM_O01"}, controlID(), "P", hl7Version)
	b.Add("PID", "1", "", []string{pt.DocumentNumber, "", "", "", pt.DocumentType}, "", []string{pt.FullName}, "", birth, pt.Sex)
	b.Add("ORC", "NW", smp.OrderID, smp.Accession)
	b.Add("OBR", "1", smp.OrderID, smp.Accession, []string{smp.Test.CUPSCode, smp.Test.Description, "CUPS"}, priority, "", hl7Time(smp.CollectedAt))
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		return record(ctx, tx, "lab.send_order", "lab_sample", id, smp.PatientID)
	})
	return b.String(), err
}

// HL7Input trae un ORU^R01 del LIS.
type HL7Input struct {
	Message string `json:"message"`
}

// HL7Result es la muestra con el resultado recibido y el ACK para el LIS.
type HL7Result struct {
	Ack    string `json:"ack"`
	Sample Sample `json:"sample"`
}

func ack(code, control, text string) string {
	var b hl7.Builder
	b.Add("MSH", "GALENO", "", "LIS", "", hl7Time(time.Now()), "", []string{"ACK", "R01", "ACK"}, controlID(), "P", hl7Version)
	b.Add("MSA", code, control, text)
	return b.String()
}

// ReceiveResult registra un ORU^R01: la muestra se busca por la accesión
// (OBR-3) en la sede y cada OBX-3 es un parámetro del examen. Si ya hay un
// resultado, solo se acepta como corrección (OBX-11 = C).
func (s *Service) ReceiveResult(ctx context.Context, in HL7Input) (HL7Result, error) {
	m, err := hl7.Parse(in.Message)
	if err != nil {
		return HL7Result{}, bad("Mensaje HL7 inválido", err.Error())
	}
	if m.Type() != "ORU^R01" {
		return HL7Result{}, bad("Se espera un ORU^R01", m.Type())
	}
	obr := m.All("OBR")
	if len(obr) != 1 {
		return HL7Result{}, bad("El mensaje debe traer un solo OBR", "")
	}
	accession := obr[0].Component(3, 1)
	var id, status string
	err = s.db.QueryRow(ctx, `SELECT id, status FROM lab.samples WHERE accession = $1 AND site_id = $2`, accession, principal(ctx).SiteID).Scan(&id, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return HL7Result{}, httpx.Errf(http.StatusNotFound, "No hay una muestra con esa accesión en la sede", accession)
	}
	if err != nil {
		return HL7Result{}, err
	}
	smp, err := s.Sample(ctx, id)
	if err != nil {
		return HL7Result{}, err
	}
	if smp.Test.ReportKind != "values" {
		return HL7Result{}, bad("Este examen se reporta en la consola", "Cultivos y patología no entran por HL7")
	}
	if code := obr[0].Component(4, 1); code != "" && code != smp.Test.CUPSCode {
		return HL7Result{}, conflict("El examen del mensaje no es el de la muestra", code)
	}
	var values []ValueInput
	correction := false
	for _, obx := range m.All("OBX") {
		switch obx.Component(11, 1) {
		case "F", "":
		case "C":
			correction = true
		default:
			return HL7Result{}, bad("Solo se reciben resultados finales (F) o corregidos (C)", obx.Component(11, 1))
		}
		values = append(values, ValueInput{Parameter: obx.Component(3, 1), Value: obx.Component(5, 1)})
	}
	if len(values) == 0 {
		return HL7Result{}, bad("El mensaje no trae OBX", "")
	}
	in2 := ResultInput{Values: values}
	if len(smp.Results) > 0 {
		if !correction {
			return HL7Result{}, conflict("La muestra ya tiene resultado", "El LIS debe enviar la corrección con OBX-11 = C")
		}
		reason := "Corrección enviada por el LIS (mensaje " + m.ControlID() + ")"
		in2.CorrectionReason = &reason
	}
	if nte := m.All("NTE"); len(nte) > 0 {
		c := strings.TrimSpace(nte[0].Component(3, 1))
		if c != "" {
			in2.Comment = &c
		}
	}
	out, err := s.Enter(ctx, id, in2)
	if err != nil {
		return HL7Result{}, err
	}
	return HL7Result{Ack: ack("AA", m.ControlID(), ""), Sample: out}, nil
}
