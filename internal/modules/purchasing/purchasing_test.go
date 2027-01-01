package purchasing_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lfposadac/galeno/internal/modules/access"
	"github.com/lfposadac/galeno/internal/modules/purchasing"
	"github.com/lfposadac/galeno/internal/testkit"
)

func TestVerificationDigit(t *testing.T) {
	assert.Equal(t, 4, purchasing.VerificationDigit("800197268"), "NIT de la DIAN")
	assert.Equal(t, 8, purchasing.VerificationDigit("900123456"))
}

type world struct {
	*testkit.Env
	buyer, approver, pharma string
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

func TestPurchaseOrderToPayment(t *testing.T) {
	e := testkit.New(t)
	w := &world{Env: e}
	w.buyer = e.Staff("compras@clinica.example", access.Purchasing)
	w.approver = e.Staff("jefe.compras@clinica.example", access.Purchasing)
	w.pharma = e.Staff("farmacia@clinica.example", access.Pharmacist)

	code, _ := w.req("POST", "/v1/suppliers", w.pharma, map[string]any{"nit": "900123456", "dv": 8, "name": "Droguería Mayorista"})
	assert.Equal(t, http.StatusForbidden, code, "los proveedores son de compras")
	code, _ = w.req("POST", "/v1/suppliers", w.buyer, map[string]any{"nit": "900123456", "dv": 3, "name": "Droguería Mayorista"})
	assert.Equal(t, http.StatusBadRequest, code, "el dígito de verificación no corresponde")
	sup := w.ok(t, "POST", "/v1/suppliers", w.buyer, map[string]any{"nit": "900.123.456", "dv": 8, "name": "Droguería Mayorista S.A.S.",
		"terms_days": 30}, http.StatusCreated)["id"].(string)
	code, _ = w.req("POST", "/v1/suppliers", w.buyer, map[string]any{"nit": "900123456", "dv": 8, "name": "Otra"})
	assert.Equal(t, http.StatusConflict, code)

	wh := w.ok(t, "POST", "/v1/warehouses", w.buyer, map[string]string{"code": "CEN", "name": "Central", "kind": "central"}, http.StatusCreated)["id"].(string)
	gauze := w.ok(t, "POST", "/v1/items", w.buyer, map[string]any{"code": "GASA", "name": "Gasa", "kind": "supply", "unit": "sobre"}, http.StatusCreated)["id"].(string)
	acet := w.ok(t, "POST", "/v1/items", w.buyer, map[string]any{"code": "ACET", "name": "Acetaminofén", "kind": "medication", "unit": "tableta",
		"medication_code": "MUESTRA-001"}, http.StatusCreated)["id"].(string)

	o := w.ok(t, "POST", "/v1/purchase-orders", w.buyer, map[string]any{"supplier_id": sup, "lines": []map[string]any{
		{"item_id": gauze, "quantity": 100, "unit_price": 400, "tax_rate": 19},
		{"item_id": acet, "quantity": 1000, "unit_price": 50, "tax_rate": 0},
	}}, http.StatusCreated)
	id := o["id"].(string)
	assert.Regexp(t, `^OC-\d{4}-00001$`, o["number"])
	assert.Equal(t, "draft", o["status"])
	assert.EqualValues(t, 40000+50000, o["subtotal"])
	assert.EqualValues(t, 7600, o["tax"], "la base calcula el IVA")

	receive := func(lines ...map[string]any) (int, any) {
		return w.req("POST", "/v1/purchase-orders/"+id+"/receipts", w.buyer, map[string]any{"warehouse_id": wh, "document": "REM-77", "lines": lines})
	}
	year := w.Clock.Now().AddDate(1, 0, 0).Format(time.DateOnly)
	code, _ = receive(map[string]any{"line": 1, "quantity": 10, "lot_number": "G1", "expires_on": year})
	assert.Equal(t, http.StatusConflict, code, "sin aprobar no se recibe")
	code, _ = w.req("POST", "/v1/purchase-orders/"+id+"/approve", w.buyer, nil)
	assert.Equal(t, http.StatusForbidden, code, "quien la elabora no la aprueba")
	o = w.ok(t, "POST", "/v1/purchase-orders/"+id+"/approve", w.approver, nil, http.StatusOK)
	assert.Equal(t, "approved", o["status"])

	code, _ = receive(map[string]any{"line": 1, "quantity": 101, "lot_number": "G1", "expires_on": year})
	assert.Equal(t, http.StatusConflict, code, "no más de lo pedido")
	o = w.ok(t, "POST", "/v1/purchase-orders/"+id+"/receipts", w.buyer, map[string]any{"warehouse_id": wh, "document": "REM-77",
		"lines": []map[string]any{{"line": 1, "quantity": 100, "lot_number": "g1", "expires_on": year}, {"line": 2, "quantity": 400, "lot_number": "A1", "expires_on": year}}},
		http.StatusCreated)
	assert.Equal(t, "partial", o["status"])
	first := o["receipts"].([]any)[0].(map[string]any)["id"].(string)

	var cost float64
	require.NoError(t, w.Pool.QueryRow(context.Background(), `SELECT average_cost FROM inventory.costs WHERE warehouse_id = $1 AND item_id = $2`,
		wh, gauze).Scan(&cost))
	assert.EqualValues(t, 476, cost, "entra al costo con IVA: la IPS no lo descuenta")

	w.Clock.Advance(time.Minute) // las recepciones se listan en orden de llegada
	w.buyer = w.Login("compras@clinica.example")
	o = w.ok(t, "POST", "/v1/purchase-orders/"+id+"/receipts", w.buyer, map[string]any{"warehouse_id": wh, "document": "REM-78",
		"lines": []map[string]any{{"line": 2, "quantity": 600, "lot_number": "A2", "expires_on": year}}}, http.StatusCreated)
	assert.Equal(t, "received", o["status"])
	second := o["receipts"].([]any)[1].(map[string]any)["id"].(string)
	code, _ = w.req("POST", "/v1/purchase-orders/"+id+"/cancel", w.buyer, map[string]any{"reason": "Ya no se necesita el pedido"})
	assert.Equal(t, http.StatusConflict, code, "una orden recibida no se anula")

	// Legalización: la factura tiene que cuadrar con lo recibido.
	today := w.Clock.Now().In(time.FixedZone("COT", -5*3600)).Format(time.DateOnly)
	inv := map[string]any{"supplier_id": sup, "receipt_ids": []string{first}, "number": "fe-1001", "issued_on": today, "total": 50000}
	code, out := w.req("POST", "/v1/supplier-invoices", w.buyer, inv)
	assert.Equal(t, http.StatusConflict, code, "lo recibido suma 47.600 + 20.000: %v", out)
	inv["total"] = 67600
	x := w.ok(t, "POST", "/v1/supplier-invoices", w.buyer, inv, http.StatusCreated)
	invoice := x["id"].(string)
	assert.EqualValues(t, 67600, x["balance"])
	code, _ = w.req("POST", "/v1/supplier-invoices", w.buyer, map[string]any{"supplier_id": sup, "receipt_ids": []string{first}, "number": "FE-1002",
		"issued_on": today, "total": 67600})
	assert.Equal(t, http.StatusConflict, code, "una recepción se legaliza una vez")
	w.ok(t, "POST", "/v1/supplier-invoices", w.buyer, map[string]any{"supplier_id": sup, "receipt_ids": []string{second}, "number": "FE-1002",
		"issued_on": today, "total": 30000}, http.StatusCreated)

	code, _ = w.req("POST", "/v1/supplier-invoices/"+invoice+"/payments", w.buyer, map[string]any{"amount": 70000, "paid_on": today, "reference": "TRF-1"})
	assert.Equal(t, http.StatusConflict, code, "no más que el saldo")
	x = w.ok(t, "POST", "/v1/supplier-invoices/"+invoice+"/payments", w.buyer, map[string]any{"amount": 60000, "paid_on": today, "reference": "TRF-1"},
		http.StatusCreated)
	assert.EqualValues(t, 7600, x["balance"])

	// Pasados 45 días, lo que queda está vencido por edades.
	w.Clock.Advance(45 * 24 * time.Hour)
	w.buyer = w.Login("compras@clinica.example")
	code, out = w.req("GET", "/v1/payables", w.buyer, nil)
	require.Equal(t, http.StatusOK, code, out)
	require.Len(t, out, 1)
	a := out.([]any)[0].(map[string]any)
	assert.EqualValues(t, 37600, a["total"])
	assert.EqualValues(t, 37600, a["days_1_30"])

	_, err := w.Pool.Exec(context.Background(), `UPDATE purchasing.payments SET amount = 1`)
	assert.Error(t, err, "los pagos no se editan")
}
