package billing_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lfposadac/galeno/internal/modules/access"
	"github.com/lfposadac/galeno/internal/modules/billing"
)

func TestReceivablesFilingCollectionsAndAging(t *testing.T) {
	w := setup(t)
	cartera := w.Staff("cartera@clinica.example", access.Receivables)
	w.ok(t, "POST", "/v1/contracts", w.billing, map[string]any{"payer_id": w.eps, "number": "EV-1", "modality": "event", "manual": "SOAT-MUESTRA",
		"valid_from": w.day(-30), "valid_to": w.day(300)}, http.StatusCreated)
	a := w.ok(t, "POST", "/v1/accounts", w.billing, map[string]any{"admission_number": w.patient(t, "1000000003", "01"), "income_band": 1}, http.StatusCreated)
	id := a["id"].(string)
	w.ok(t, "POST", "/v1/accounts/"+id+"/charges", w.billing, map[string]any{"cups_code": "890201", "quantity": 2}, http.StatusCreated)
	a = w.ok(t, "POST", "/v1/accounts/"+id+"/invoices", w.billing, map[string]any{"kind": "final", "cost_sharing": "moderating_fee"}, http.StatusCreated)
	inv := a["invoices"].([]any)[0].(map[string]any)["id"].(string)

	code, _ := w.req("GET", "/v1/receivables", w.billing, nil)
	assert.Equal(t, http.StatusForbidden, code, "facturación no maneja cartera")
	_, list := w.req("GET", "/v1/receivables", cartera, nil)
	require.Len(t, list, 1)
	r := list.([]any)[0].(map[string]any)
	assert.EqualValues(t, 91000, r["balance"], "96.000 menos la cuota moderadora de 5.000")
	assert.Nil(t, r["filed_on"])

	code, _ = w.req("POST", "/v1/receivables/"+inv+"/collections", cartera, map[string]any{"amount": 1000, "paid_on": w.day(0), "reference": "TRF-1"})
	assert.Equal(t, http.StatusConflict, code, "sin radicar no hay pagos")
	code, _ = w.req("POST", "/v1/receivables/"+inv+"/filing", cartera, map[string]any{"filing_number": "RAD-778", "filed_on": w.day(1)})
	assert.Equal(t, http.StatusBadRequest, code, "fecha futura")
	r = w.ok(t, "POST", "/v1/receivables/"+inv+"/filing", cartera, map[string]any{"filing_number": "RAD-778", "filed_on": w.day(0)}, http.StatusCreated)
	assert.EqualValues(t, 0, r["age_days"])
	assert.Equal(t, "receivables.file", w.LastAction())
	code, _ = w.req("POST", "/v1/receivables/"+inv+"/filing", cartera, map[string]any{"filing_number": "RAD-779", "filed_on": w.day(0)})
	assert.Equal(t, http.StatusConflict, code, "se radica una vez")

	code, _ = w.req("POST", "/v1/receivables/"+inv+"/collections", cartera, map[string]any{"amount": 91001, "paid_on": w.day(0), "reference": "TRF-1"})
	assert.Equal(t, http.StatusConflict, code, "no más que el saldo")
	r = w.ok(t, "POST", "/v1/receivables/"+inv+"/collections", cartera, map[string]any{"amount": 50000, "paid_on": w.day(0), "reference": "TRF-1"}, http.StatusCreated)
	assert.EqualValues(t, 41000, r["balance"])

	_, aging := w.req("GET", "/v1/receivables/aging", cartera, nil)
	require.Len(t, aging, 1)
	ag := aging.([]any)[0].(map[string]any)
	assert.Equal(t, "EPS Ficticia", ag["payer_name"])
	assert.EqualValues(t, 41000, ag["days_0_30"])
	assert.EqualValues(t, 41000, ag["total"])

	w.ok(t, "POST", "/v1/receivables/"+inv+"/collections", cartera, map[string]any{"amount": 41000, "paid_on": w.day(0), "reference": "TRF-2"}, http.StatusCreated)
	_, list = w.req("GET", "/v1/receivables", cartera, nil)
	assert.Empty(t, list, "pagada no aparece")
	_, list = w.req("GET", "/v1/receivables?all=true", cartera, nil)
	assert.Len(t, list, 1)
}

func TestAgingBuckets(t *testing.T) {
	var a billing.Aging
	for _, d := range []int{0, 30, 31, 90, 91, 181, 361} {
		d := d
		a.Bucket(10, &d)
	}
	a.Bucket(5, nil)
	assert.EqualValues(t, 20, a.Days0_30)
	assert.EqualValues(t, 10, a.Days31_60)
	assert.EqualValues(t, 10, a.Days61_90)
	assert.EqualValues(t, 10, a.Days91_180)
	assert.EqualValues(t, 10, a.Days181_360)
	assert.EqualValues(t, 10, a.Over360)
	assert.EqualValues(t, 5, a.Unfiled)
	assert.EqualValues(t, 75, a.Total)
}
