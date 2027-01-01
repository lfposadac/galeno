package pharmacy_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lfposadac/galeno/internal/modules/access"
	"github.com/lfposadac/galeno/internal/testkit"
)

type world struct {
	*testkit.Env
	adm, doctor, pharma, regent, buyer string
	patient, encounter, pharmacy       string
	items                              map[string]string
}

func (w *world) req(method, path, token string, body any) (int, any) {
	return w.Do(testkit.Request{Method: method, Path: path, Token: token, Site: w.SiteID, Body: body})
}

func (w *world) ok(t *testing.T, method, path, token string, body any, want int) map[string]any {
	t.Helper()
	code, out := w.req(method, path, token, body)
	require.Equal(t, want, code, out)
	if m, ok := out.(map[string]any); ok {
		return m
	}
	return nil
}

// setup: una farmacia con acetaminofén en dos lotes (el primero vence antes)
// y clonazepam de control especial; una atención con médica con ReTHUS.
func setup(t *testing.T) *world {
	e := testkit.New(t)
	w := &world{Env: e, items: map[string]string{}}
	w.adm = e.Staff("admisiones@clinica.example", access.Admissions)
	w.doctor = e.Staff("medica@clinica.example", access.Doctor)
	w.pharma = e.Staff("auxiliar.farmacia@clinica.example", access.Pharmacist)
	w.buyer = e.Staff("compras@clinica.example", access.Purchasing)
	hr := e.Staff("talento@clinica.example", access.HumanResources)
	w.ok(t, "PUT", "/v1/practitioners/"+e.UserID("medica@clinica.example"), hr,
		map[string]any{"profession": "medicine", "rethus": "RM-12345", "specialty": "Medicina general"}, http.StatusOK)
	w.patient = e.Patient(w.adm, "1000000003")
	w.encounter = w.ok(t, "POST", "/v1/encounters", w.adm, map[string]string{"patient_id": w.patient, "scope": "outpatient",
		"service": "Medicina general", "attending_id": e.UserID("medica@clinica.example")}, http.StatusCreated)["id"].(string)

	w.pharmacy = w.ok(t, "POST", "/v1/warehouses", w.buyer, map[string]string{"code": "FAR", "name": "Farmacia", "kind": "pharmacy"},
		http.StatusCreated)["id"].(string)
	for code, med := range map[string]string{"ACET": "MUESTRA-001", "CLZ": "MUESTRA-007"} {
		w.items[code] = w.ok(t, "POST", "/v1/items", w.buyer, map[string]any{"code": code, "name": code, "kind": "medication",
			"unit": "tableta", "medication_code": med, "controlled": code == "CLZ"}, http.StatusCreated)["id"].(string)
	}
	soon := e.Clock.Now().AddDate(0, 6, 0).Format(time.DateOnly)
	later := e.Clock.Now().AddDate(1, 0, 0).Format(time.DateOnly)
	w.ok(t, "POST", "/v1/inventory/receipts", w.buyer, map[string]any{"warehouse_id": w.pharmacy, "document": "FAC-001", "lines": []map[string]any{
		{"item_id": w.items["ACET"], "lot_number": "B-LATE", "expires_on": later, "quantity": 20, "unit_cost": 100},
		{"item_id": w.items["ACET"], "lot_number": "A-SOON", "expires_on": soon, "quantity": 8, "unit_cost": 100},
		{"item_id": w.items["CLZ"], "lot_number": "C-1", "expires_on": later, "quantity": 30, "unit_cost": 900},
	}}, http.StatusCreated)
	return w
}

func (w *world) prescribe(t *testing.T, med string, units int) string {
	t.Helper()
	return w.ok(t, "POST", "/v1/encounters/"+w.encounter+"/prescriptions", w.doctor, map[string]any{"diagnosis_code": "R51X", "valid_days": 30,
		"items": []map[string]any{{"medication_code": med, "route": "oral", "dose": "1 tableta", "frequency_hours": 8,
			"duration_days": 5, "total_units": units}}}, http.StatusCreated)["id"].(string)
}

func line(state map[string]any) map[string]any { return state["lines"].([]any)[0].(map[string]any) }

func TestDispenseFEFOPartialPendingAndReturn(t *testing.T) {
	w := setup(t)
	rx := w.prescribe(t, "muestra-001", 30)

	code, _ := w.req("GET", "/v1/pharmacy/queue", w.doctor, nil)
	assert.Equal(t, http.StatusForbidden, code, "la médica no dispensa")
	code, out := w.req("GET", "/v1/pharmacy/queue", w.pharma, nil)
	require.Equal(t, http.StatusOK, code, out)
	require.Len(t, out, 1)
	q := out.([]any)[0].(map[string]any)
	assert.Equal(t, rx, q["prescription_id"])
	assert.EqualValues(t, 30, q["pending_units"])
	assert.Equal(t, false, q["started"])

	code, out = w.req("GET", "/v1/pharmacy/warehouses", w.pharma, nil)
	require.Equal(t, http.StatusOK, code, out)
	require.Len(t, out, 1, "solo las farmacias")
	st := w.ok(t, "GET", "/v1/prescriptions/"+rx+"/dispensing?warehouse_id="+w.pharmacy, w.pharma, nil, http.StatusOK)
	assert.EqualValues(t, 28, line(st)["available"])
	assert.Equal(t, "pharmacy.read", w.LastAction(), "la lectura de la fórmula queda en la bitácora")

	body := func(qty int) map[string]any {
		return map[string]any{"warehouse_id": w.pharmacy, "received_by": "La paciente",
			"lines": []map[string]any{{"line": 1, "quantity": qty}}}
	}
	code, _ = w.req("POST", "/v1/prescriptions/"+rx+"/dispensations", w.pharma, body(31))
	assert.Equal(t, http.StatusConflict, code, "no más de lo formulado")
	code, _ = w.req("POST", "/v1/prescriptions/"+rx+"/dispensations", w.pharma, body(29))
	assert.Equal(t, http.StatusConflict, code, "no hay 29 sin vencer")

	// Entrega 10: salen 8 del lote que vence antes y 2 del siguiente.
	claimed := w.Clock.Now()
	st = w.ok(t, "POST", "/v1/prescriptions/"+rx+"/dispensations", w.pharma, body(10), http.StatusCreated)
	assert.Equal(t, "pharmacy.dispense", w.LastAction())
	l := line(st)
	assert.EqualValues(t, 10, l["dispensed"])
	assert.EqualValues(t, 20, l["pending"])
	due, err := time.Parse(time.RFC3339Nano, l["due_at"].(string))
	require.NoError(t, err)
	assert.WithinDuration(t, claimed.Add(48*time.Hour), due, 5*time.Second, "lo pendiente vence a las 48 horas de la reclamación")
	lines := st["dispensations"].([]any)[0].(map[string]any)["lines"].([]any)
	require.Len(t, lines, 2)
	assert.Equal(t, "A-SOON", lines[0].(map[string]any)["lot_number"])
	assert.EqualValues(t, 8, lines[0].(map[string]any)["quantity"])
	assert.EqualValues(t, 100, lines[0].(map[string]any)["unit_cost"], "sale al costo promedio")
	assert.Equal(t, "B-LATE", lines[1].(map[string]any)["lot_number"])

	// La cola lo pone primero cuando el pendiente vence.
	w.Clock.Advance(49 * time.Hour)
	w.pharma = w.Login("auxiliar.farmacia@clinica.example")
	w.doctor = w.Login("medica@clinica.example")
	w.prescribe(t, "muestra-001", 5)
	_, out = w.req("GET", "/v1/pharmacy/queue", w.pharma, nil)
	require.Len(t, out, 2)
	first := out.([]any)[0].(map[string]any)
	assert.Equal(t, rx, first["prescription_id"])
	assert.Equal(t, true, first["overdue"])

	// Lo devuelto vuelve al mismo lote y no reabre el pendiente.
	disp := st["dispensations"].([]any)[0].(map[string]any)
	late := lines[1].(map[string]any)["id"].(string)
	code, _ = w.req("POST", "/v1/dispensations/"+disp["id"].(string)+"/returns", w.pharma,
		map[string]any{"reason": "corto", "lines": []map[string]any{{"line_id": late, "quantity": 1}}})
	assert.Equal(t, http.StatusBadRequest, code)
	code, _ = w.req("POST", "/v1/dispensations/"+disp["id"].(string)+"/returns", w.pharma,
		map[string]any{"reason": "Cambio de tratamiento en el control", "lines": []map[string]any{{"line_id": late, "quantity": 3}}})
	assert.Equal(t, http.StatusConflict, code, "no se devuelve más de lo que salió del lote")
	st = w.ok(t, "POST", "/v1/dispensations/"+disp["id"].(string)+"/returns", w.pharma,
		map[string]any{"reason": "Cambio de tratamiento en el control", "lines": []map[string]any{{"line_id": late, "quantity": 2}}},
		http.StatusCreated)
	assert.EqualValues(t, 2, line(st)["returned"])
	assert.EqualValues(t, 20, line(st)["pending"])
	st = w.ok(t, "GET", "/v1/prescriptions/"+rx+"/dispensing?warehouse_id="+w.pharmacy, w.pharma, nil, http.StatusOK)
	assert.EqualValues(t, 20, line(st)["available"])

	// Con un lote escogido, sale de ese lote; lo entrega completa.
	code, _ = w.req("POST", "/v1/prescriptions/"+rx+"/dispensations", w.pharma, map[string]any{"warehouse_id": w.pharmacy,
		"received_by": "Su hijo", "lines": []map[string]any{{"line": 1, "quantity": 20, "lot_number": "C-1"}}})
	assert.Equal(t, http.StatusConflict, code, "un lote de otro medicamento no sirve")
	st = w.ok(t, "POST", "/v1/prescriptions/"+rx+"/dispensations", w.pharma, map[string]any{"warehouse_id": w.pharmacy,
		"received_by": "Su hijo", "lines": []map[string]any{{"line": 1, "quantity": 20, "lot_number": "b-late"}}}, http.StatusCreated)
	assert.Equal(t, true, st["complete"])
	assert.Nil(t, line(st)["due_at"])
	code, _ = w.req("POST", "/v1/prescriptions/"+rx+"/dispensations", w.pharma, body(1))
	assert.Equal(t, http.StatusConflict, code, "una línea completa no se vuelve a entregar")

	_, err = w.Pool.Exec(context.Background(), `UPDATE pharmacy.dispensation_lines SET quantity = 1`)
	assert.Error(t, err, "la dispensación es de solo inserción")
}

func TestClaimWithoutStockStartsThePendingClock(t *testing.T) {
	w := setup(t)
	rx := w.prescribe(t, "muestra-002", 10) // no hay ibuprofeno
	st := w.ok(t, "POST", "/v1/prescriptions/"+rx+"/dispensations", w.pharma, map[string]any{"warehouse_id": w.pharmacy,
		"received_by": "La paciente", "lines": []map[string]any{{"line": 1, "quantity": 0}}}, http.StatusCreated)
	l := line(st)
	assert.EqualValues(t, 10, l["pending"])
	assert.NotNil(t, l["due_at"], "reclamó y no había: desde ahí corren las 48 horas")
}

func TestControlledDrugsNeedPermissionDocumentAndFifteenDays(t *testing.T) {
	w := setup(t)
	rx := w.prescribe(t, "muestra-007", 10)
	body := map[string]any{"warehouse_id": w.pharmacy, "received_by": "La paciente", "lines": []map[string]any{{"line": 1, "quantity": 10}}}

	// La auxiliar de farmacia no dispensa control especial.
	aux := w.Staff("auxiliar2@clinica.example", access.PharmacyTech)
	body["control_document"] = "RO-1"
	code, out := w.req("POST", "/v1/prescriptions/"+rx+"/dispensations", aux, body)
	assert.Equal(t, http.StatusForbidden, code, out)
	delete(body, "control_document")
	st := w.ok(t, "GET", "/v1/prescriptions/"+rx+"/dispensing?warehouse_id="+w.pharmacy, w.pharma, nil, http.StatusOK)
	assert.Equal(t, true, line(st)["controlled"])

	code, out = w.req("POST", "/v1/prescriptions/"+rx+"/dispensations", w.pharma, body)
	assert.Equal(t, http.StatusBadRequest, code, out)
	body["control_document"] = "ro-0012345"
	w.Clock.Advance(16 * 24 * time.Hour)
	w.pharma = w.Login("auxiliar.farmacia@clinica.example")
	code, out = w.req("POST", "/v1/prescriptions/"+rx+"/dispensations", w.pharma, body)
	assert.Equal(t, http.StatusConflict, code, "después de 15 días no se dispensa: %v", out)

	w.doctor = w.Login("medica@clinica.example")
	w.buyer = w.Login("compras@clinica.example")
	rx = w.prescribe(t, "muestra-007", 10)
	st = w.ok(t, "POST", "/v1/prescriptions/"+rx+"/dispensations", w.pharma, body, http.StatusCreated)
	d := st["dispensations"].([]any)[0].(map[string]any)
	assert.Equal(t, "RO-0012345", d["control_document"])

	// El libro de control muestra la entrada y la salida con su saldo.
	today := w.Clock.Now().Format(time.DateOnly)
	from := w.Clock.Now().AddDate(0, 0, -30).Format(time.DateOnly)
	code, out = w.req("GET", "/v1/warehouses/"+w.pharmacy+"/controlled?from="+from+"&to="+today, w.buyer, nil)
	assert.Equal(t, http.StatusForbidden, code, "compras no ve el libro de control")
	code, out = w.req("GET", "/v1/warehouses/"+w.pharmacy+"/controlled?from="+from+"&to="+today, w.pharma, nil)
	require.Equal(t, http.StatusOK, code, out)
	book := out.([]any)
	require.Len(t, book, 2)
	assert.Equal(t, "receipt", book[0].(map[string]any)["kind"])
	last := book[1].(map[string]any)
	assert.Equal(t, "issue", last["kind"])
	assert.EqualValues(t, 20, last["balance_after"])
}

func TestPharmacySeesOnlyItsSitePrescriptions(t *testing.T) {
	w := setup(t)
	rx := w.prescribe(t, "muestra-001", 5)
	code, out := w.req("POST", "/v1/sites", w.Admin, map[string]string{"code": "SEDE-NORTE", "name": "Sede norte", "municipality_code": "05088"})
	require.Equal(t, http.StatusCreated, code, out)
	north := out.(map[string]any)["id"].(string)
	code, _ = w.req("POST", "/v1/users/"+w.UserID("auxiliar.farmacia@clinica.example")+"/roles", w.Admin,
		map[string]string{"role": "pharmacist", "site_id": north})
	require.Equal(t, http.StatusCreated, code)
	northWh := func() string {
		code, out := w.Do(testkit.Request{Method: "POST", Path: "/v1/warehouses", Token: w.pharma, Site: north,
			Body: map[string]string{"code": "FAR-N", "name": "Farmacia norte", "kind": "pharmacy"}})
		require.Equal(t, http.StatusCreated, code, out)
		return out.(map[string]any)["id"].(string)
	}()

	for _, path := range []string{"/v1/prescriptions/" + rx + "/dispensing"} {
		code, _ := w.Do(testkit.Request{Method: "GET", Path: path, Token: w.pharma, Site: north})
		assert.Equal(t, http.StatusNotFound, code, "desde otra sede la fórmula no existe")
	}
	code, _ = w.Do(testkit.Request{Method: "POST", Path: "/v1/prescriptions/" + rx + "/dispensations", Token: w.pharma, Site: north,
		Body: map[string]any{"warehouse_id": northWh, "received_by": "La paciente", "lines": []map[string]any{{"line": 1, "quantity": 1}}}})
	assert.Equal(t, http.StatusNotFound, code)
	code, out = w.Do(testkit.Request{Method: "GET", Path: "/v1/pharmacy/queue", Token: w.pharma, Site: north})
	require.Equal(t, http.StatusOK, code)
	assert.Empty(t, out)

	// En su sede, una bodega de otra sede o que no es farmacia no sirve.
	code, _ = w.req("POST", "/v1/prescriptions/"+rx+"/dispensations", w.pharma,
		map[string]any{"warehouse_id": northWh, "received_by": "La paciente", "lines": []map[string]any{{"line": 1, "quantity": 1}}})
	assert.Equal(t, http.StatusBadRequest, code)
	code, out = w.req("GET", "/v1/pharmacy/warehouses", w.pharma, nil)
	require.Len(t, out, 1)
	central := w.ok(t, "POST", "/v1/warehouses", w.buyer, map[string]string{"code": "CEN", "name": "Central", "kind": "central"},
		http.StatusCreated)["id"].(string)
	code, _ = w.req("POST", "/v1/prescriptions/"+rx+"/dispensations", w.pharma,
		map[string]any{"warehouse_id": central, "received_by": "La paciente", "lines": []map[string]any{{"line": 1, "quantity": 1}}})
	assert.Equal(t, http.StatusBadRequest, code, "se dispensa desde una farmacia")
}
