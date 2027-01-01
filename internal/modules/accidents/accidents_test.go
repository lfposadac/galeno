package accidents_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lfposadac/galeno/internal/modules/access"
	"github.com/lfposadac/galeno/internal/testkit"
)

type world struct {
	*testkit.Env
	adm, doctor, nurse, encounter, patient string
}

func setup(t *testing.T) *world {
	e := testkit.New(t)
	w := &world{Env: e}
	w.adm = e.Staff("admisiones@clinica.example", access.Admissions)
	w.doctor = e.Staff("medica@clinica.example", access.Doctor)
	w.nurse = e.Staff("enfermera@clinica.example", access.Nurse)
	w.patient = e.Patient(w.adm, "1000000007")
	code, out := e.Do(testkit.Request{Method: "POST", Path: "/v1/encounters", Token: w.adm, Site: e.SiteID, Body: map[string]string{
		"patient_id": w.patient, "scope": "emergency", "service": "Urgencias", "attending_id": e.UserID("medica@clinica.example")}})
	require.Equal(t, http.StatusCreated, code, out)
	w.encounter = out.(map[string]any)["id"].(string)
	return w
}

func (w *world) put(token string, body any) (int, any) {
	return w.Do(testkit.Request{Method: "PUT", Path: "/v1/encounters/" + w.encounter + "/accident", Token: token, Site: w.SiteID, Body: body})
}

// today es la fecha civil de Colombia: el servidor rechaza eventos futuros en esa zona.
func today() string { return time.Now().In(time.FixedZone("COT", -5*3600)).Format(time.DateOnly) }

var story = strings.Repeat("Motociclista colisiona contra vehículo particular en la intersección y cae sobre la vía ", 2)

func accident() map[string]any {
	return map[string]any{
		"nature": "01", "victim_condition": "01", "occurred_on": today(), "zone": "02",
		"municipality_code": "05001", "address": "CL 10 # 43-20", "description": story,
		"insurance_status": "2", "plate": "abc-12d", "vehicle_type": "10", "siras_number": "SIR-2026-0001",
		"owner": map[string]any{"document_type": "CC", "document_number": "1000000901", "first_name": "Propietario", "first_surname": "Ficticio",
			"address": "CR 45 # 10-11", "phone": "3001234567", "municipality_code": "05001"},
		"driver": map[string]any{"document_type": "CC", "document_number": "1000000902", "first_name": "Conductor", "first_surname": "Ficticio",
			"address": "CR 45 # 10-12", "phone": "3007654321", "municipality_code": "05001"},
		"osteosynthesis": false, "care_type": "6",
		"transport": map[string]any{"service_type": "1", "ambulance_plate": "OBC123", "receiving_provider": "050010000101",
			"pickup_address": "CL 10 # 43-20", "destination_address": "CL 50 # 40-10"},
	}
}

func TestAccidentClaimData(t *testing.T) {
	w := setup(t)

	// Solo admisiones registra y lee: son datos personales de terceros.
	code, _ := w.put(w.doctor, accident())
	assert.Equal(t, http.StatusForbidden, code)

	code, out := w.put(w.adm, accident())
	require.Equal(t, http.StatusOK, code, out)
	ev := out.(map[string]any)
	assert.Equal(t, "adres", ev["payer"], "sin SOAT se reclama a la ADRES")
	assert.Equal(t, "ABC12D", ev["plate"], "la placa va sin guiones")
	assert.Equal(t, "circular-adres-3-2026", ev["code_version"])
	missing := ev["missing"].([]any)
	assert.Contains(t, missing, "el teléfono de la víctima con 10 dígitos")
	assert.Contains(t, missing, "el número de la factura, que llega con el módulo de facturación")
	assert.Contains(t, w.Actions(), "accidents.create")

	// Con SOAT vigente se reclama a la aseguradora y se piden la póliza y su vigencia.
	insured := accident()
	delete(insured, "insurance_status")
	insured["insured"] = true
	code, out = w.put(w.adm, insured)
	require.Equal(t, http.StatusOK, code, out)
	assert.Equal(t, "soat", out.(map[string]any)["payer"])
	assert.Contains(t, out.(map[string]any)["missing"], "el número de la póliza SOAT")
	assert.Contains(t, w.Actions(), "accidents.update")
	var history int
	require.NoError(t, w.Pool.QueryRow(context.Background(), `SELECT count(*) FROM accidents.event_history WHERE encounter_id = $1`, w.encounter).Scan(&history))
	assert.Equal(t, 1, history, "el cambio deja lo anterior en la historia")

	// Reglas del instructivo que no se pueden guardar.
	for name, change := range map[string]func(m map[string]any){
		"naturaleza desconocida":              func(m map[string]any) { m["nature"] = "99" },
		"descripción corta":                   func(m map[string]any) { m["description"] = "Choque" },
		"descripción con comas":               func(m map[string]any) { m["description"] = story + ", y más" },
		"fecha futura":                        func(m map[string]any) { m["occurred_on"] = time.Now().AddDate(0, 0, 3).Format(time.DateOnly) },
		"asegurado y con estado":              func(m map[string]any) { m["insured"] = true },
		"estado inexistente":                  func(m map[string]any) { m["insurance_status"] = "1" },
		"condición de víctima en otro evento": func(m map[string]any) { m["nature"] = "02" },
		"otro evento sin descripción":         func(m map[string]any) { m["nature"] = "17"; m["victim_condition"] = nil },
		"transporte sin tipo de atención":     func(m map[string]any) { m["care_type"] = "1" },
		"remisión faltante":                   func(m map[string]any) { m["care_type"] = "8" },
		"teléfono del propietario inválido":   func(m map[string]any) { m["owner"].(map[string]any)["phone"] = "4441234" },
		"habilitación inválida":               func(m map[string]any) { m["transport"].(map[string]any)["receiving_provider"] = "ABC" },
	} {
		body := accident()
		change(body)
		code, _ := w.put(w.adm, body)
		assert.Equal(t, http.StatusBadRequest, code, name)
	}

	// Un evento catastrófico no lleva vehículo y se reclama a la ADRES.
	quake := map[string]any{"nature": "02", "occurred_on": today(), "zone": "01", "municipality_code": "05001",
		"address": "Vereda El Carmen", "description": story, "care_type": "1", "osteosynthesis": true}
	code, out = w.put(w.adm, quake)
	require.Equal(t, http.StatusOK, code, out)
	assert.Equal(t, "adres", out.(map[string]any)["payer"])
	assert.Nil(t, out.(map[string]any)["owner"])

	// Bandeja de la sede y lectura.
	code, out = w.Do(testkit.Request{Method: "GET", Path: "/v1/accidents", Token: w.adm, Site: w.SiteID})
	require.Equal(t, http.StatusOK, code, out)
	assert.Len(t, out.([]any), 1)
	code, _ = w.Do(testkit.Request{Method: "GET", Path: "/v1/accidents", Token: w.nurse, Site: w.SiteID})
	assert.Equal(t, http.StatusForbidden, code)
	code, _ = w.Do(testkit.Request{Method: "GET", Path: "/v1/encounters/" + w.encounter + "/accident", Token: w.adm, Site: w.SiteID})
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, "accidents.read", w.LastAction())

	// Los códigos vienen de una tabla versionada.
	code, out = w.Do(testkit.Request{Method: "GET", Path: "/v1/reference/fur-codes", Token: w.nurse, Site: w.SiteID})
	require.Equal(t, http.StatusOK, code)
	assert.Greater(t, len(out.([]any)), 50)
}
