package interop_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lfposadac/galeno/internal/modules/access"
	"github.com/lfposadac/galeno/internal/modules/encounters"
	"github.com/lfposadac/galeno/internal/modules/interop"
	"github.com/lfposadac/galeno/internal/modules/patients"
	"github.com/lfposadac/galeno/internal/modules/records"
)

func sequence() interop.IDs {
	n := 0
	return func() string { n++; return fmt.Sprintf("00000000-0000-4000-8000-%012d", n) }
}

func ptr[T any](v T) *T { return &v }

func source() interop.Source {
	opened := time.Date(2026, 12, 24, 8, 0, 0, 0, time.UTC)
	signed := opened.Add(30 * time.Minute)
	closed := opened.Add(time.Hour)
	return interop.Source{
		Encounter: encounters.Encounter{ID: "e", PatientID: "p", SiteID: "s", Scope: "outpatient", Service: "Medicina general",
			Status: "closed", OpenedAt: opened, ClosedAt: &closed},
		Patient: patients.Patient{DocumentType: "CC", DocumentNumber: "1000000003", FirstName: "Ana", MiddleName: ptr("María"),
			FirstSurname: "Ficticia", SecondSurname: ptr("Prueba"), BirthDate: "1990-05-01", Sex: "F"},
		Organization: access.Organization{Name: "Clínica de Prueba", NIT: "900123456", NITDV: 8, SiteName: "Sede principal"},
		Notes: []records.Note{
			{AuthorID: "u1", AuthorName: "Médica Ficticia", Kind: "consultation", SignedAt: &signed,
				Content: map[string]string{"reason": "Cefalea <script>alert(1)</script>", "plan": "Control"},
				Diagnoses: []records.Diagnosis{{Code: "R51X", Description: "Cefalea", Role: "principal", Type: "confirmed_new"},
					{Code: "I10X", Description: "Hipertensión esencial (primaria)", Role: "related", Type: "presumptive"}}},
			{AuthorID: "u1", AuthorName: "Médica Ficticia", Kind: "evolution", SignedAt: &signed,
				Content:   map[string]string{"plan": "Igual"},
				Diagnoses: []records.Diagnosis{{Code: "R51X", Description: "Cefalea", Role: "principal", Type: "confirmed_repeat"}}},
		},
		Practitioners: map[string]*encounters.Practitioner{"u1": {UserID: "u1", Profession: "medicine", ReTHUS: ptr("RM-12345")}},
	}
}

func resources(t *testing.T, b interop.Resource) (map[string]interop.Resource, []string) {
	t.Helper()
	// Ida y vuelta por JSON: así se prueba lo que de verdad sale.
	raw, err := json.Marshal(b)
	require.NoError(t, err)
	var bundle map[string]any
	require.NoError(t, json.Unmarshal(raw, &bundle))
	byURL := map[string]interop.Resource{}
	var order []string
	for _, e := range bundle["entry"].([]any) {
		entry := e.(map[string]any)
		r := entry["resource"].(map[string]any)
		assert.Equal(t, "urn:uuid:"+r["id"].(string), entry["fullUrl"])
		byURL[entry["fullUrl"].(string)] = r
		order = append(order, r["resourceType"].(string))
	}
	return byURL, order
}

// references recorre el documento y devuelve todas las referencias.
func references(v any, out *[]string) {
	switch x := v.(type) {
	case map[string]any:
		for k, val := range x {
			if k == "reference" {
				*out = append(*out, val.(string))
			}
			references(val, out)
		}
	case []any:
		for _, val := range x {
			references(val, out)
		}
	}
}

func TestRDAIsAFHIRDocumentBundle(t *testing.T) {
	now := time.Date(2026, 12, 24, 9, 5, 0, 0, time.UTC)
	b := interop.Assemble(source(), now, sequence())
	assert.Equal(t, "Bundle", b["resourceType"])
	assert.Equal(t, "document", b["type"])
	assert.Equal(t, "2026-12-24T09:05:00Z", b["timestamp"])
	assert.NotEmpty(t, b["identifier"], "un documento FHIR lleva identificador")

	byURL, order := resources(t, b)
	assert.Equal(t, "Composition", order[0], "la primera entrada de un documento es la Composition")
	assert.ElementsMatch(t, []string{"Composition", "Patient", "Organization", "Encounter", "Practitioner", "Condition", "Condition"}, order)

	raw, _ := json.Marshal(b)
	var generic map[string]any
	require.NoError(t, json.Unmarshal(raw, &generic))
	var refs []string
	references(generic, &refs)
	require.NotEmpty(t, refs)
	for _, r := range refs {
		assert.Contains(t, byURL, r, "toda referencia se resuelve dentro del documento")
	}
}

func TestRDAContent(t *testing.T) {
	b := interop.Assemble(source(), time.Now(), sequence())
	byURL, _ := resources(t, b)
	var comp, patient, enc map[string]any
	var conditions []map[string]any
	for _, r := range byURL {
		switch r["resourceType"] {
		case "Composition":
			comp = r
		case "Patient":
			patient = r
		case "Encounter":
			enc = r
		case "Condition":
			conditions = append(conditions, r)
		case "Practitioner":
			assert.Equal(t, "RM-12345", r["identifier"].([]any)[0].(map[string]any)["value"])
		}
	}
	assert.Equal(t, "final", comp["status"])
	assert.Equal(t, "2026-12-24T09:00:00Z", comp["date"], "la fecha del documento es el cierre de la atención")
	assert.Equal(t, "female", patient["gender"])
	name := patient["name"].([]any)[0].(map[string]any)
	assert.Equal(t, "Ficticia Prueba", name["family"])
	assert.Equal(t, []any{"Ana", "María"}, name["given"])
	assert.Equal(t, "AMB", enc["class"].(map[string]any)["code"])
	assert.Equal(t, "finished", enc["status"])

	require.Len(t, conditions, 2, "un diagnóstico repetido en varias notas aparece una vez")
	status := map[string]string{}
	for _, c := range conditions {
		code := c["code"].(map[string]any)["coding"].([]any)[0].(map[string]any)["code"].(string)
		status[code] = c["verificationStatus"].(map[string]any)["coding"].([]any)[0].(map[string]any)["code"].(string)
	}
	assert.Equal(t, map[string]string{"R51X": "confirmed", "I10X": "provisional"}, status)

	div := comp["section"].([]any)[0].(map[string]any)["text"].(map[string]any)["div"].(string)
	assert.True(t, strings.HasPrefix(div, `<div xmlns="http://www.w3.org/1999/xhtml">`), "la narrativa FHIR es XHTML")
	assert.NotContains(t, div, "<script>", "el texto clínico se escapa en la narrativa")
	assert.Contains(t, div, "&lt;script&gt;")
}

func TestRDAWithoutNotesStillNamesAnAuthor(t *testing.T) {
	src := source()
	src.Notes = nil
	b := interop.Assemble(src, time.Now(), sequence())
	byURL, order := resources(t, b)
	assert.NotContains(t, order, "Condition")
	for _, r := range byURL {
		if r["resourceType"] == "Composition" {
			assert.Len(t, r["author"], 1, "Composition.author es obligatorio: se usa la institución")
		}
	}
}
