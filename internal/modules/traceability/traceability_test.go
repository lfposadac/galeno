package traceability_test

import (
	"net/http"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lfposadac/galeno/internal/modules/access"
	"github.com/lfposadac/galeno/internal/modules/traceability"
	"github.com/lfposadac/galeno/internal/testkit"
)

type world struct {
	*testkit.Env
	adm, doctor, pharma, tech, buyer string
	patient, encounter, pharmacy     string
	item                             string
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

// setup: acetaminofén con CUM en dos lotes; al paciente se le dispensan 10
// tabletas del lote L-1 y devuelve 2.
func setup(t *testing.T) *world {
	e := testkit.New(t)
	w := &world{Env: e}
	w.adm = e.Staff("admisiones@clinica.example", access.Admissions)
	w.doctor = e.Staff("medica@clinica.example", access.Doctor)
	w.pharma = e.Staff("quimica@clinica.example", access.Pharmacist)
	w.tech = e.Staff("regente@clinica.example", access.PharmacyTech)
	w.buyer = e.Staff("compras@clinica.example", access.Purchasing)
	hr := e.Staff("talento@clinica.example", access.HumanResources)
	w.ok(t, "PUT", "/v1/practitioners/"+e.UserID("medica@clinica.example"), hr,
		map[string]any{"profession": "medicine", "rethus": "RM-12345", "specialty": "Medicina general"}, http.StatusOK)
	w.patient = e.Patient(w.adm, "1000000003")
	w.encounter = w.ok(t, "POST", "/v1/encounters", w.adm, map[string]string{"patient_id": w.patient, "scope": "outpatient",
		"service": "Medicina general", "attending_id": e.UserID("medica@clinica.example")}, http.StatusCreated)["id"].(string)
	w.pharmacy = w.ok(t, "POST", "/v1/warehouses", w.buyer, map[string]string{"code": "FAR", "name": "Farmacia", "kind": "pharmacy"},
		http.StatusCreated)["id"].(string)
	w.item = w.ok(t, "POST", "/v1/items", w.buyer, map[string]any{"code": "ACET", "name": "Acetaminofén 500 mg", "kind": "medication",
		"unit": "tableta", "medication_code": "MUESTRA-001", "cum": "19900001-1", "invima": "INVIMA 2020M-0000001"}, http.StatusCreated)["id"].(string)
	soon := e.Clock.Now().AddDate(0, 6, 0).Format(time.DateOnly)
	later := e.Clock.Now().AddDate(1, 0, 0).Format(time.DateOnly)
	w.ok(t, "POST", "/v1/inventory/receipts", w.buyer, map[string]any{"warehouse_id": w.pharmacy, "document": "FAC-001", "lines": []map[string]any{
		{"item_id": w.item, "lot_number": "L-1", "expires_on": soon, "quantity": 20, "unit_cost": 100},
		{"item_id": w.item, "lot_number": "L-2", "expires_on": later, "quantity": 20, "unit_cost": 120},
	}}, http.StatusCreated)
	rx := w.ok(t, "POST", "/v1/encounters/"+w.encounter+"/prescriptions", w.doctor, map[string]any{"diagnosis_code": "R51X", "valid_days": 30,
		"items": []map[string]any{{"medication_code": "muestra-001", "route": "oral", "dose": "1 tableta", "frequency_hours": 8,
			"duration_days": 4, "total_units": 10}}}, http.StatusCreated)["id"].(string)
	st := w.ok(t, "POST", "/v1/prescriptions/"+rx+"/dispensations", w.pharma, map[string]any{"warehouse_id": w.pharmacy,
		"received_by": "La paciente", "lines": []map[string]any{{"line": 1, "quantity": 10}}}, http.StatusCreated)
	disp := st["dispensations"].([]any)[0].(map[string]any)
	line := disp["lines"].([]any)[0].(map[string]any)
	require.Equal(t, "L-1", line["lot_number"])
	w.ok(t, "POST", "/v1/dispensations/"+disp["id"].(string)+"/returns", w.pharma,
		map[string]any{"reason": "La paciente devolvió dos tabletas sin abrir", "lines": []map[string]any{{"line_id": line["id"], "quantity": 2}}}, http.StatusCreated)
	return w
}

func TestTraceAndRecall(t *testing.T) {
	w := setup(t)
	path := "/v1/lot-trace?item_id=" + w.item + "&lot_number=l-1"

	code, _ := w.req("GET", path, w.doctor, nil)
	assert.Equal(t, http.StatusForbidden, code, "la médica no rastrea lotes")
	tr := w.ok(t, "GET", path, w.buyer, nil, http.StatusOK)
	lot := tr["lot"].(map[string]any)
	assert.Equal(t, "19900001-1", lot["cum"])
	assert.Equal(t, "INVIMA 2020M-0000001", lot["invima"])
	assert.EqualValues(t, 12, lot["on_hand"], "20 recibidas, 10 dispensadas, 2 devueltas")
	assert.EqualValues(t, 1, tr["patients"])
	assert.EqualValues(t, 8, tr["dispensed"])
	assert.Len(t, tr["movements"], 3)
	_, hasNames := tr["recipients"]
	assert.False(t, hasNames, "el rastreo no nombra pacientes")

	code, _ = w.req("GET", "/v1/lot-trace?item_id="+w.item+"&lot_number=NO-EXISTE", w.buyer, nil)
	assert.Equal(t, http.StatusNotFound, code)
	code, _ = w.req("GET", "/v1/lot-trace?item_id=x&lot_number=L-1", w.buyer, nil)
	assert.Equal(t, http.StatusBadRequest, code)

	body := map[string]string{"item_id": w.item, "lot_number": "L-1", "reason": "Alerta sanitaria del INVIMA por el lote L-1"}
	code, _ = w.req("POST", "/v1/lot-trace/recipients", w.buyer, body)
	assert.Equal(t, http.StatusForbidden, code, "compras no ve pacientes")
	code, _ = w.req("POST", "/v1/lot-trace/recipients", w.tech, body)
	assert.Equal(t, http.StatusForbidden, code, "el regente no maneja inventario")
	code, _ = w.req("POST", "/v1/lot-trace/recipients", w.pharma, map[string]string{"item_id": w.item, "lot_number": "L-1", "reason": "corto"})
	assert.Equal(t, http.StatusBadRequest, code, "el motivo es obligatorio")

	code, out := w.req("POST", "/v1/lot-trace/recipients", w.pharma, body)
	require.Equal(t, http.StatusOK, code, out)
	list := out.([]any)
	require.Len(t, list, 1)
	r := list[0].(map[string]any)
	assert.Equal(t, w.patient, r["patient"].(map[string]any)["id"])
	assert.Equal(t, "1000000003", r["patient"].(map[string]any)["document_number"])
	assert.Equal(t, "dispensation", r["source"])
	assert.EqualValues(t, 8, r["quantity"])
	assert.Equal(t, "traceability.recipients", w.LastAction(), "cada paciente de la lista queda en la bitácora")

	code, out = w.req("POST", "/v1/lot-trace/recipients", w.pharma, map[string]string{"item_id": w.item, "lot_number": "L-2", "reason": body["reason"]})
	require.Equal(t, http.StatusOK, code, out)
	assert.Empty(t, out, "del otro lote no se dispensó nada")
}

func TestTraceSiteIsolation(t *testing.T) {
	w := setup(t)
	code, out := w.req("POST", "/v1/sites", w.Admin, map[string]string{"code": "SEDE-NORTE", "name": "Sede norte", "municipality_code": "05088"})
	require.Equal(t, http.StatusCreated, code, out)
	north := out.(map[string]any)["id"].(string)
	code, _ = w.req("POST", "/v1/users/"+w.UserID("quimica@clinica.example")+"/roles", w.Admin, map[string]string{"role": "pharmacist", "site_id": north})
	require.Equal(t, http.StatusCreated, code)

	code, out = w.Do(testkit.Request{Method: "GET", Path: "/v1/lot-trace?item_id=" + w.item + "&lot_number=L-1", Token: w.pharma, Site: north})
	require.Equal(t, http.StatusOK, code, out)
	tr := out.(map[string]any)
	assert.EqualValues(t, 0, tr["patients"], "desde otra sede no se ven los pacientes de esta")
	assert.Empty(t, tr["movements"])
	assert.EqualValues(t, 0, tr["lot"].(map[string]any)["on_hand"])
	code, out = w.Do(testkit.Request{Method: "POST", Path: "/v1/lot-trace/recipients", Token: w.pharma, Site: north,
		Body: map[string]string{"item_id": w.item, "lot_number": "L-1", "reason": "Alerta sanitaria del INVIMA por el lote L-1"}})
	require.Equal(t, http.StatusOK, code, out)
	assert.Empty(t, out)
	now := w.Clock.Now().In(time.FixedZone("COT", -5*3600))
	q := (int(now.Month())-1)/3 + 1
	code, out = w.Do(testkit.Request{Method: "GET", Path: "/v1/reports/sismed?year=" + strconv.Itoa(now.Year()) + "&quarter=" + strconv.Itoa(q), Token: w.pharma, Site: north})
	require.Equal(t, http.StatusOK, code, out)
	assert.Empty(t, out.(map[string]any)["rows"])
}

func TestSismedQuarter(t *testing.T) {
	w := setup(t)
	now := w.Clock.Now().In(time.FixedZone("COT", -5*3600))
	q := (int(now.Month())-1)/3 + 1
	v := url.Values{"year": {strconv.Itoa(now.Year())}, "quarter": {strconv.Itoa(q)}}
	code, _ := w.req("GET", "/v1/reports/sismed?"+v.Encode(), w.doctor, nil)
	assert.Equal(t, http.StatusForbidden, code)
	rep := w.ok(t, "GET", "/v1/reports/sismed?"+v.Encode(), w.buyer, nil, http.StatusOK)
	rows := rep["rows"].([]any)
	require.Len(t, rows, 1)
	r := rows[0].(map[string]any)
	assert.Equal(t, now.Format("2006-01"), r["month"])
	assert.Equal(t, "19900001-1", r["cum"])
	assert.EqualValues(t, 40, r["purchased_units"])
	assert.EqualValues(t, 4400, r["purchase_value"])
	assert.EqualValues(t, 100, r["min_unit_cost"])
	assert.EqualValues(t, 120, r["max_unit_cost"])
	assert.EqualValues(t, 8, r["dispensed_units"], "lo dispensado menos lo devuelto")
	assert.EqualValues(t, 880, r["dispensed_value"], "al costo promedio (110)")

	code, _ = w.req("GET", "/v1/reports/sismed?year="+strconv.Itoa(now.Year()+1)+"&quarter=1", w.buyer, nil)
	assert.Equal(t, http.StatusBadRequest, code, "un trimestre futuro")
	code, _ = w.req("GET", "/v1/reports/sismed?year=2026&quarter=5", w.buyer, nil)
	assert.Equal(t, http.StatusBadRequest, code)

	resp := w.Raw(testkit.Request{Method: "GET", Path: "/v1/reports/sismed?format=csv&" + v.Encode(), Token: w.buyer, Site: w.SiteID})
	assert.Equal(t, http.StatusOK, resp.Code)
	assert.Contains(t, resp.Header().Get("Content-Type"), "text/csv")
	assert.Contains(t, resp.Body.String(), "19900001-1,INVIMA 2020M-0000001,ACET,Acetaminofén 500 mg,tableta,40,4400,100,120,8,880")
}

func TestQuarterDueDates(t *testing.T) {
	cases := []struct {
		q         int
		from, due string
	}{{1, "2027-01-01", "2027-04-30"}, {2, "2027-04-01", "2027-07-31"}, {3, "2027-07-01", "2027-10-31"}, {4, "2027-10-01", "2028-02-15"}}
	for _, c := range cases {
		from, to, due, err := traceability.Quarter(2027, c.q)
		require.NoError(t, err)
		assert.Equal(t, c.from, from.Format(time.DateOnly))
		assert.Equal(t, from.AddDate(0, 3, 0), to)
		assert.Equal(t, c.due, due)
	}
	_, _, _, err := traceability.Quarter(2027, 0)
	assert.Error(t, err)
}
