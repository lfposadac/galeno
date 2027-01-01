package billing_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lfposadac/galeno/internal/modules/access"
	"github.com/lfposadac/galeno/internal/modules/billing"
	"github.com/lfposadac/galeno/internal/testkit"
)

type world struct {
	*testkit.Env
	adm, billing, doctor, eps string
}

func (w *world) req(method, path, token string, body any) (int, any) {
	return w.Do(testkit.Request{Method: method, Path: path, Token: token, Site: w.SiteID, Body: body})
}

func (w *world) ok(t *testing.T, method, path, token string, body any, want int) map[string]any {
	t.Helper()
	code, out := w.req(method, path, token, body)
	require.Equal(t, want, code, out)
	m, _ := out.(map[string]any)
	return m
}

func (w *world) day(d int) string {
	return w.Clock.Now().In(time.FixedZone("COT", -5*3600)).AddDate(0, 0, d).Format(time.DateOnly)
}

func setup(t *testing.T) *world {
	e := testkit.New(t)
	w := &world{Env: e}
	w.adm = e.Staff("admisiones@clinica.example", access.Admissions)
	w.billing = e.Staff("facturacion@clinica.example", access.Billing)
	w.doctor = e.Staff("medica@clinica.example", access.Doctor)
	w.eps = w.ok(t, "POST", "/v1/payers", w.billing, map[string]any{"code": "EPS-F01", "name": "EPS Ficticia", "kind": "eps"}, http.StatusCreated)["id"].(string)
	return w
}

// patient abre una atención para un paciente afiliado con ese tipo de usuario
// (vacío: particular) y devuelve el número de ingreso.
func (w *world) patient(t *testing.T, doc, userType string) string {
	t.Helper()
	p := w.Patient(w.adm, doc)
	if userType != "" {
		w.ok(t, "POST", "/v1/patients/"+p+"/affiliations", w.adm, map[string]any{"payer_id": w.eps, "user_type": userType, "valid_from": w.day(-100)}, http.StatusCreated)
	}
	e := w.ok(t, "POST", "/v1/encounters", w.adm, map[string]string{"patient_id": p, "scope": "outpatient", "service": "Medicina general",
		"attending_id": w.UserID("medica@clinica.example")}, http.StatusCreated)
	return e["admission_number"].(string)
}

func TestAccountWithContractAndCopay(t *testing.T) {
	w := setup(t)
	adm := w.patient(t, "1000000003", "01")
	code, _ := w.req("POST", "/v1/accounts", w.billing, map[string]any{"admission_number": adm, "income_band": 2})
	assert.Equal(t, http.StatusConflict, code, "sin contrato vigente no hay cuenta")
	c := w.ok(t, "POST", "/v1/contracts", w.billing, map[string]any{"payer_id": w.eps, "number": "EV-1", "modality": "event", "manual": "SOAT-MUESTRA",
		"adjustment_pct": 0, "valid_from": w.day(-30), "valid_to": w.day(300)}, http.StatusCreated)
	w.ok(t, "PUT", "/v1/contracts/"+c["id"].(string)+"/services", w.billing, map[string]any{"services": []map[string]any{
		{"cups_code": "890201", "price": 45000}, {"cups_code": "879111", "price": 9000000}, {"cups_code": "902210"}}}, http.StatusOK)

	code, _ = w.req("POST", "/v1/accounts", w.doctor, map[string]any{"admission_number": adm, "income_band": 2})
	assert.Equal(t, http.StatusForbidden, code)
	code, _ = w.req("POST", "/v1/accounts", w.billing, map[string]any{"admission_number": adm})
	assert.Equal(t, http.StatusBadRequest, code, "contributivo: banda de ingreso")
	a := w.ok(t, "POST", "/v1/accounts", w.billing, map[string]any{"admission_number": adm, "income_band": 2}, http.StatusCreated)
	id := a["id"].(string)
	assert.Equal(t, "contributory", a["regime"])
	assert.Equal(t, "EV-1", a["contract_number"])
	code, _ = w.req("POST", "/v1/accounts", w.billing, map[string]any{"admission_number": adm, "income_band": 2})
	assert.Equal(t, http.StatusConflict, code, "una cuenta por atención")

	code, _ = w.req("POST", "/v1/accounts/"+id+"/charges", w.billing, map[string]any{"cups_code": "906249", "quantity": 1})
	assert.Equal(t, http.StatusConflict, code, "no incluido en el contrato")
	code, _ = w.req("POST", "/v1/accounts/"+id+"/charges", w.billing, map[string]any{"cups_code": "890201", "quantity": 0.5})
	assert.Equal(t, http.StatusBadRequest, code)
	a = w.ok(t, "POST", "/v1/accounts/"+id+"/charges", w.billing, map[string]any{"cups_code": "890201", "quantity": 1}, http.StatusCreated)
	a = w.ok(t, "POST", "/v1/accounts/"+id+"/charges", w.billing, map[string]any{"cups_code": "902210", "quantity": 2}, http.StatusCreated)
	ch := a["charges"].([]any)
	require.Len(t, ch, 2)
	assert.EqualValues(t, 45000, ch[0].(map[string]any)["unit_price"])
	assert.Equal(t, "own", ch[0].(map[string]any)["price_source"])
	assert.EqualValues(t, 42000, ch[1].(map[string]any)["total"], "2 × 21.000 del manual")
	assert.EqualValues(t, 87000, a["pending"])

	code, _ = w.req("POST", "/v1/charges/"+ch[1].(map[string]any)["id"].(string)+"/void", w.billing, map[string]string{"reason": "corto"})
	assert.Equal(t, http.StatusBadRequest, code)
	a = w.ok(t, "POST", "/v1/charges/"+ch[1].(map[string]any)["id"].(string)+"/void", w.billing, map[string]string{"reason": "Se cargó dos veces el hemograma"}, http.StatusOK)
	assert.EqualValues(t, 45000, a["pending"])

	code, _ = w.req("POST", "/v1/accounts/"+id+"/invoices", w.billing, map[string]any{"kind": "partial", "cost_sharing": "none"})
	assert.Equal(t, http.StatusBadRequest, code, "sin cobro exige la exención")
	a = w.ok(t, "POST", "/v1/accounts/"+id+"/invoices", w.billing, map[string]any{"kind": "partial", "cost_sharing": "moderating_fee"}, http.StatusCreated)
	inv := a["invoices"].([]any)[0].(map[string]any)
	assert.Regexp(t, `^PF-\d{4}-00001$`, inv["number"])
	assert.EqualValues(t, 20100, inv["patient_share"], "cuota moderadora banda 2 de 2026")
	assert.EqualValues(t, 24900, inv["payer_total"])
	code, _ = w.req("POST", "/v1/charges/"+ch[0].(map[string]any)["id"].(string)+"/void", w.billing, map[string]string{"reason": "Ya estaba facturado el cargo"})
	assert.Equal(t, http.StatusConflict, code, "lo facturado no se anula")

	// Copago con tope por evento: 17,3 % de 9.000.000 = 1.557.000 > 1.497.644.
	w.ok(t, "POST", "/v1/accounts/"+id+"/charges", w.billing, map[string]any{"cups_code": "879111", "quantity": 1}, http.StatusCreated)
	a = w.ok(t, "POST", "/v1/accounts/"+id+"/invoices", w.billing, map[string]any{"kind": "final", "cost_sharing": "copay"}, http.StatusCreated)
	inv = a["invoices"].([]any)[1].(map[string]any)
	assert.EqualValues(t, 1497644, inv["patient_share"])
	assert.Equal(t, "closed", a["status"])
	code, _ = w.req("POST", "/v1/accounts/"+id+"/charges", w.billing, map[string]any{"cups_code": "890201", "quantity": 1})
	assert.Equal(t, http.StatusConflict, code, "cuenta cerrada")
	assert.Equal(t, "billing.read", w.LastAction())
}

func TestPrivateAndSubsidized(t *testing.T) {
	w := setup(t)
	a := w.ok(t, "POST", "/v1/accounts", w.billing, map[string]any{"admission_number": w.patient(t, "1000000004", "")}, http.StatusCreated)
	assert.Nil(t, a["payer_id"])
	id := a["id"].(string)
	w.ok(t, "POST", "/v1/accounts/"+id+"/charges", w.billing, map[string]any{"cups_code": "890201", "quantity": 1}, http.StatusCreated)
	a = w.ok(t, "POST", "/v1/accounts/"+id+"/invoices", w.billing, map[string]any{"kind": "final"}, http.StatusCreated)
	inv := a["invoices"].([]any)[0].(map[string]any)
	assert.Equal(t, "private", inv["cost_sharing"])
	assert.EqualValues(t, 48000, inv["patient_share"], "el particular paga el manual pleno")

	w.ok(t, "POST", "/v1/contracts", w.billing, map[string]any{"payer_id": w.eps, "number": "EV-1", "modality": "event", "manual": "SOAT-MUESTRA",
		"valid_from": w.day(-30), "valid_to": w.day(300)}, http.StatusCreated)
	s := w.ok(t, "POST", "/v1/accounts", w.billing, map[string]any{"admission_number": w.patient(t, "1000000005", "04"), "income_band": 3}, http.StatusCreated)
	assert.Equal(t, "subsidized", s["regime"])
	assert.Nil(t, s["income_band"], "el subsidiado no tiene banda")
	sid := s["id"].(string)
	w.ok(t, "POST", "/v1/accounts/"+sid+"/charges", w.billing, map[string]any{"cups_code": "890201", "quantity": 1}, http.StatusCreated)
	code, _ := w.req("POST", "/v1/accounts/"+sid+"/invoices", w.billing, map[string]any{"kind": "partial", "cost_sharing": "moderating_fee"})
	assert.Equal(t, http.StatusBadRequest, code, "sin cuota moderadora en el subsidiado")
	s = w.ok(t, "POST", "/v1/accounts/"+sid+"/invoices", w.billing, map[string]any{"kind": "partial", "cost_sharing": "copay"}, http.StatusCreated)
	assert.EqualValues(t, 4800, s["invoices"].([]any)[0].(map[string]any)["patient_share"], "10 % de 48.000")

	// Otra sede no ve la cuenta.
	code, out := w.req("POST", "/v1/sites", w.Admin, map[string]string{"code": "SEDE-NORTE", "name": "Sede norte", "municipality_code": "05088"})
	require.Equal(t, http.StatusCreated, code, out)
	north := out.(map[string]any)["id"].(string)
	code, _ = w.req("POST", "/v1/users/"+w.UserID("facturacion@clinica.example")+"/roles", w.Admin, map[string]string{"role": "billing", "site_id": north})
	require.Equal(t, http.StatusCreated, code)
	for _, r := range []testkit.Request{{Method: "GET", Path: "/v1/accounts/" + sid}, {Method: "POST", Path: "/v1/accounts/" + sid + "/charges",
		Body: map[string]any{"cups_code": "890201", "quantity": 1}}} {
		r.Token, r.Site = w.billing, north
		code, _ := w.Do(r)
		assert.Equal(t, http.StatusNotFound, code, r.Path)
	}
}

func TestShare(t *testing.T) {
	assert.EqualValues(t, 20100, billing.Share("moderating_fee", 45000, 20100, 17.3, 1497644, 2995409))
	assert.EqualValues(t, 3000, billing.Share("moderating_fee", 3000, 20100, 0, 0, 0), "nunca más que el subtotal")
	assert.EqualValues(t, 17300, billing.Share("copay", 100000, 0, 17.3, 1497644, 2995409))
	assert.EqualValues(t, 1000, billing.Share("copay", 100000, 0, 17.3, 1497644, 1000), "lo que queda del tope del año")
	assert.EqualValues(t, 0, billing.Share("copay", 100000, 0, 17.3, 1497644, -5))
	assert.EqualValues(t, 0, billing.Share("none", 100000, 0, 0, 0, 0))
	assert.Equal(t, "contributory", billing.Regime("02"))
	assert.Equal(t, "subsidized", billing.Regime("04"))
	assert.Equal(t, "", billing.Regime("10"))
}
