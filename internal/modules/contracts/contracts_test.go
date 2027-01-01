package contracts_test

import (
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
	billing, doctor, eps string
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

func setup(t *testing.T) *world {
	e := testkit.New(t)
	w := &world{Env: e}
	w.billing = e.Staff("facturacion@clinica.example", access.Billing)
	w.doctor = e.Staff("medica@clinica.example", access.Doctor)
	w.eps = w.ok(t, "POST", "/v1/payers", w.billing, map[string]any{"code": "EPS-F01", "name": "EPS Ficticia", "kind": "eps"}, http.StatusCreated)["id"].(string)
	return w
}

func (w *world) day(d int) string {
	return w.Clock.Now().In(time.FixedZone("COT", -5*3600)).AddDate(0, 0, d).Format(time.DateOnly)
}

func TestEventContractPrices(t *testing.T) {
	w := setup(t)
	code, _ := w.req("GET", "/v1/contracts", w.doctor, nil)
	assert.Equal(t, http.StatusForbidden, code)
	_, manuals := w.req("GET", "/v1/tariff-manuals", w.billing, nil)
	require.Len(t, manuals, 2)

	base := map[string]any{"payer_id": w.eps, "number": "ctr-2026/01", "modality": "event", "manual": "SOAT-MUESTRA", "adjustment_pct": -10,
		"valid_from": w.day(-30), "valid_to": w.day(20), "cap_amount": 50000000}
	bad := func(field string, v any) {
		t.Helper()
		b := map[string]any{}
		for k, x := range base {
			b[k] = x
		}
		b[field] = v
		code, out := w.req("POST", "/v1/contracts", w.billing, b)
		assert.Equal(t, http.StatusBadRequest, code, "%s=%v: %v", field, v, out)
	}
	bad("modality", "otro")
	bad("valid_to", w.day(-31))
	bad("adjustment_pct", 500)
	bad("manual", "NO-EXISTE")
	bad("payer_id", "00000000-0000-4000-8000-000000000000")

	c := w.ok(t, "POST", "/v1/contracts", w.billing, base, http.StatusCreated)
	id := c["id"].(string)
	assert.Equal(t, "CTR-2026/01", c["number"])
	assert.Equal(t, true, c["current"])
	assert.Equal(t, true, c["expiring"], "vence en 20 días")
	assert.Equal(t, "contracts.create", w.LastAction())
	code, _ = w.req("POST", "/v1/contracts", w.billing, base)
	assert.Equal(t, http.StatusConflict, code, "número repetido para el pagador")

	// Sin servicios listados, todo CUPS del manual tiene precio: SOAT de muestra 21.000 menos 10 %.
	q := w.ok(t, "GET", "/v1/contracts/"+id+"/price?cups=902210", w.billing, nil, http.StatusOK)
	assert.Equal(t, "manual", q["source"])
	assert.EqualValues(t, 21000, q["manual_value"])
	assert.EqualValues(t, 18900, q["price"])

	d := w.ok(t, "PUT", "/v1/contracts/"+id+"/services", w.billing, map[string]any{"services": []map[string]any{
		{"cups_code": "902210", "price": 17500}, {"cups_code": "903841"}}}, http.StatusOK)
	assert.Len(t, d["services"], 2)
	q = w.ok(t, "GET", "/v1/contracts/"+id+"/price?cups=902210", w.billing, nil, http.StatusOK)
	assert.Equal(t, "own", q["source"])
	assert.EqualValues(t, 17500, q["price"])
	code, _ = w.req("GET", "/v1/contracts/"+id+"/price?cups=906249", w.billing, nil)
	assert.Equal(t, http.StatusConflict, code, "no incluido en el contrato")
	code, _ = w.req("GET", "/v1/contracts/"+id+"/price?cups=902210&on="+w.day(40), w.billing, nil)
	assert.Equal(t, http.StatusConflict, code, "fuera de la vigencia")
	code, _ = w.req("PUT", "/v1/contracts/"+id+"/services", w.billing, map[string]any{"services": []map[string]any{{"cups_code": "999999"}}})
	assert.Equal(t, http.StatusBadRequest, code)

	code, _ = w.req("POST", "/v1/contracts/"+id+"/terminate", w.billing, map[string]string{"reason": "corto"})
	assert.Equal(t, http.StatusBadRequest, code)
	d = w.ok(t, "POST", "/v1/contracts/"+id+"/terminate", w.billing, map[string]string{"reason": "Terminado de común acuerdo con la EPS"}, http.StatusOK)
	assert.Equal(t, "terminated", d["status"])
	assert.Equal(t, false, d["current"])
	code, _ = w.req("GET", "/v1/contracts/"+id+"/price?cups=902210", w.billing, nil)
	assert.Equal(t, http.StatusConflict, code, "terminado")
	code, _ = w.req("PUT", "/v1/contracts/"+id+"/services", w.billing, map[string]any{"services": []map[string]any{}})
	assert.Equal(t, http.StatusConflict, code)
}

func TestProspectiveContracts(t *testing.T) {
	w := setup(t)
	code, _ := w.req("POST", "/v1/contracts", w.billing, map[string]any{"payer_id": w.eps, "number": "CAP-1", "modality": "capitation",
		"valid_from": w.day(0), "valid_to": w.day(364)})
	assert.Equal(t, http.StatusBadRequest, code, "la capitación lleva población y valor")
	c := w.ok(t, "POST", "/v1/contracts", w.billing, map[string]any{"payer_id": w.eps, "number": "CAP-1", "modality": "capitation",
		"valid_from": w.day(0), "valid_to": w.day(364), "members": 12000, "monthly_rate": 18500}, http.StatusCreated)
	assert.Equal(t, false, c["expiring"])
	id := c["id"].(string)
	code, _ = w.req("PUT", "/v1/contracts/"+id+"/services", w.billing, map[string]any{"services": []map[string]any{{"cups_code": "890201", "price": 1000}}})
	assert.Equal(t, http.StatusBadRequest, code, "en capitación no hay precio por servicio")
	w.ok(t, "PUT", "/v1/contracts/"+id+"/services", w.billing, map[string]any{"services": []map[string]any{{"cups_code": "890201"}}}, http.StatusOK)
	q := w.ok(t, "GET", "/v1/contracts/"+id+"/price?cups=890201", w.billing, nil, http.StatusOK)
	assert.Equal(t, "included", q["source"])
	assert.Nil(t, q["price"])

	code, _ = w.req("POST", "/v1/contracts", w.billing, map[string]any{"payer_id": w.eps, "number": "PGP-1", "modality": "global_prospective",
		"valid_from": w.day(0), "valid_to": w.day(364)})
	assert.Equal(t, http.StatusBadRequest, code)
	code, _ = w.req("POST", "/v1/contracts", w.billing, map[string]any{"payer_id": w.eps, "number": "EV-2", "modality": "event", "adjustment_pct": 5,
		"valid_from": w.day(0), "valid_to": w.day(364)})
	assert.Equal(t, http.StatusBadRequest, code, "ajuste sin manual")
	_, list := w.req("GET", "/v1/contracts?payer_id="+w.eps, w.billing, nil)
	assert.Len(t, list, 1)
}
