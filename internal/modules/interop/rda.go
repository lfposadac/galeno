// Package interop arma y envía el Resumen Digital de Atención (RDA) en HL7
// FHIR R4 (Res. 1888 de 2025): un Bundle de tipo documento cuya primera
// entrada es la Composition. El modelo interno es relacional; FHIR es solo el
// formato de intercambio (docs/adr/0003-fhir-hacia-afuera.md).
//
// Pendiente antes de conectar con la IHCE: validar el documento contra los
// perfiles colombianos con el validador oficial y reemplazar los sistemas de
// identificación y codificación locales (urn:galeno:…) por los de la guía.
package interop

import (
	"crypto/rand"
	"fmt"
	"html"
	"slices"
	"strings"
	"time"

	"github.com/lfposadac/galeno/internal/modules/access"
	"github.com/lfposadac/galeno/internal/modules/encounters"
	"github.com/lfposadac/galeno/internal/modules/patients"
	"github.com/lfposadac/galeno/internal/modules/records"
)

// Sistemas locales, a reemplazar por los de la guía de la IHCE (ver arriba).
const (
	SystemDocumentType = "urn:galeno:tipo-documento"
	SystemICD10        = "urn:galeno:cie10-sispro"
	SystemReTHUS       = "urn:galeno:rethus"
	SystemNIT          = "urn:galeno:nit"
	systemActCode      = "http://terminology.hl7.org/CodeSystem/v3-ActCode"
	systemLOINC        = "http://loinc.org"
	systemVerification = "http://terminology.hl7.org/CodeSystem/condition-ver-status"
	systemCategory     = "http://terminology.hl7.org/CodeSystem/condition-category"
)

// Resource es un recurso FHIR como mapa: solo se arma y se serializa.
type Resource = map[string]any

// Source reúne lo que el RDA necesita de cada módulo.
type Source struct {
	Encounter     encounters.Encounter
	Patient       patients.Patient
	Organization  access.Organization
	Notes         []records.Note
	Practitioners map[string]*encounters.Practitioner // por usuario; nil si no tiene datos profesionales
}

// IDs genera los identificadores del documento; las pruebas lo fijan.
type IDs func() string

func NewUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func ref(id string) Resource { return Resource{"reference": "urn:uuid:" + id} }

var encounterClass = map[string][2]string{
	"outpatient": {"AMB", "ambulatory"},
	"emergency":  {"EMER", "emergency"},
	"inpatient":  {"IMP", "inpatient encounter"},
}

var gender = map[string]string{"M": "male", "F": "female", "I": "other"}

var kindTitle = map[string]string{"consultation": "Consulta", "evolution": "Evolución", "nursing": "Nota de enfermería"}

func rfc3339(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// Assemble arma el Bundle. Es una función pura: no lee la base ni el reloj.
func Assemble(src Source, now time.Time, newID IDs) Resource {
	e := src.Encounter
	ids := struct{ patient, encounter, org, composition string }{newID(), newID(), newID(), newID()}

	p := src.Patient
	given := []string{p.FirstName}
	if p.MiddleName != nil {
		given = append(given, *p.MiddleName)
	}
	family := p.FirstSurname
	if p.SecondSurname != nil {
		family += " " + *p.SecondSurname
	}
	patient := Resource{
		"resourceType": "Patient", "id": ids.patient,
		"identifier": []Resource{{
			"type":  Resource{"coding": []Resource{{"system": SystemDocumentType, "code": p.DocumentType}}},
			"value": p.DocumentNumber,
		}},
		"name":      []Resource{{"family": family, "given": given}},
		"gender":    gender[p.Sex],
		"birthDate": p.BirthDate,
	}
	o := src.Organization
	org := Resource{
		"resourceType": "Organization", "id": ids.org,
		"identifier": []Resource{{"system": SystemNIT, "value": fmt.Sprintf("%s-%d", o.NIT, o.NITDV)}},
		"name":       o.Name + " · " + o.SiteName,
	}
	class := encounterClass[e.Scope]
	period := Resource{"start": rfc3339(e.OpenedAt)}
	if e.ClosedAt != nil {
		period["end"] = rfc3339(*e.ClosedAt)
	}
	encounter := Resource{
		"resourceType": "Encounter", "id": ids.encounter, "status": "finished",
		"class":           Resource{"system": systemActCode, "code": class[0], "display": class[1]},
		"serviceType":     Resource{"text": e.Service},
		"subject":         ref(ids.patient),
		"period":          period,
		"serviceProvider": ref(ids.org),
	}

	var extra, authors, conditions []Resource
	practitionerID := map[string]string{}
	seenCode := map[string]bool{}
	var narrative strings.Builder
	for _, n := range src.Notes {
		if _, ok := practitionerID[n.AuthorID]; !ok {
			pid := newID()
			practitionerID[n.AuthorID] = pid
			pr := Resource{"resourceType": "Practitioner", "id": pid, "name": []Resource{{"text": n.AuthorName}}}
			if info := src.Practitioners[n.AuthorID]; info != nil && info.ReTHUS != nil {
				pr["identifier"] = []Resource{{"system": SystemReTHUS, "value": *info.ReTHUS}}
			}
			extra = append(extra, pr)
			authors = append(authors, ref(pid))
		}
		signed := ""
		if n.SignedAt != nil {
			signed = rfc3339(*n.SignedAt)
		}
		fmt.Fprintf(&narrative, "<h3>%s · %s · %s</h3>", html.EscapeString(kindTitle[n.Kind]), html.EscapeString(n.AuthorName), signed)
		keys := make([]string, 0, len(n.Content))
		for k := range n.Content {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			fmt.Fprintf(&narrative, "<p><b>%s</b>: %s</p>", html.EscapeString(k), html.EscapeString(n.Content[k]))
		}
		for _, d := range n.Diagnoses {
			if seenCode[d.Code] {
				continue
			}
			seenCode[d.Code] = true
			verification := "confirmed"
			if d.Type == "presumptive" {
				verification = "provisional"
			}
			cid := newID()
			extra = append(extra, Resource{
				"resourceType":       "Condition",
				"id":                 cid,
				"verificationStatus": Resource{"coding": []Resource{{"system": systemVerification, "code": verification}}},
				"category":           []Resource{{"coding": []Resource{{"system": systemCategory, "code": "encounter-diagnosis"}}}},
				"code":               Resource{"coding": []Resource{{"system": SystemICD10, "code": d.Code, "display": d.Description}}, "text": d.Description},
				"subject":            ref(ids.patient),
				"encounter":          ref(ids.encounter),
				"note":               []Resource{{"text": "rol: " + d.Role}},
			})
			conditions = append(conditions, ref(cid))
		}
	}
	if narrative.Len() == 0 {
		narrative.WriteString("<p>Sin notas firmadas.</p>")
	}
	sections := []Resource{{
		"title": "Notas clínicas",
		"text":  Resource{"status": "generated", "div": `<div xmlns="http://www.w3.org/1999/xhtml">` + narrative.String() + `</div>`},
	}}
	if len(conditions) > 0 {
		sections = append(sections, Resource{"title": "Diagnósticos", "entry": conditions})
	}
	if len(authors) == 0 {
		authors = []Resource{ref(ids.org)}
	}
	date := rfc3339(now)
	if e.ClosedAt != nil {
		date = rfc3339(*e.ClosedAt)
	}
	composition := Resource{
		"resourceType": "Composition", "id": ids.composition, "status": "final",
		"type":      Resource{"coding": []Resource{{"system": systemLOINC, "code": "34133-9", "display": "Summary of episode note"}}},
		"subject":   ref(ids.patient),
		"encounter": ref(ids.encounter),
		"date":      date,
		"author":    authors,
		"title":     "Resumen Digital de Atención",
		"custodian": ref(ids.org),
		"section":   sections,
	}

	all := append([]Resource{composition, patient, org, encounter}, extra...)
	entries := make([]Resource, 0, len(all))
	for _, r := range all {
		entries = append(entries, Resource{"fullUrl": "urn:uuid:" + r["id"].(string), "resource": r})
	}
	return Resource{
		"resourceType": "Bundle", "id": newID(),
		"identifier": Resource{"system": "urn:ietf:rfc:3986", "value": "urn:uuid:" + newID()},
		"type":       "document",
		"timestamp":  rfc3339(now),
		"entry":      entries,
	}
}
