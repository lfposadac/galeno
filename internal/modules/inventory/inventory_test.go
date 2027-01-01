package inventory_test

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
	pharma, buyer, doctor string
}

func (w *world) req(method, path, token string, body any) (int, any) {
	return w.Do(testkit.Request{Method: method, Path: path, Token: token, Site: w.SiteID, Body: body})
}

func (w *world) create(t *testing.T, path string, body any) string {
	t.Helper()
	code, out := w.req("POST", path, w.buyer, body)
	require.Equal(t, http.StatusCreated, code, out)
	return out.(map[string]any)["id"].(string)
}

func stockOf(t *testing.T, w *world, warehouse string) map[string]map[string]any {
	t.Helper()
	code, out := w.req("GET", "/v1/warehouses/"+warehouse+"/stock", w.pharma, nil)
	require.Equal(t, http.StatusOK, code, out)
	rows := map[string]map[string]any{}
	for _, r := range out.([]any) {
		m := r.(map[string]any)
		rows[m["item"].(map[string]any)["code"].(string)] = m
	}
	return rows
}

func TestInventoryReceiptsTransfersAndAverageCost(t *testing.T) {
	e := testkit.New(t)
	w := &world{Env: e}
	w.pharma = e.Staff("farmacia@clinica.example", access.Pharmacist)
	w.buyer = e.Staff("compras@clinica.example", access.Purchasing)
	w.doctor = e.Staff("medica@clinica.example", access.Doctor)

	code, _ := w.req("POST", "/v1/warehouses", w.doctor, map[string]string{"code": "FAR", "name": "Farmacia", "kind": "pharmacy"})
	assert.Equal(t, http.StatusForbidden, code, "el inventario es de farmacia y compras")
	central := w.create(t, "/v1/warehouses", map[string]string{"code": "CEN", "name": "Bodega central", "kind": "central"})
	pharmacy := w.create(t, "/v1/warehouses", map[string]string{"code": "FAR", "name": "Farmacia", "kind": "pharmacy"})
	item := w.create(t, "/v1/items", map[string]any{"code": "ACET-500", "name": "Acetaminofén 500 mg tableta", "kind": "medication",
		"unit": "tableta", "medication_code": "MUESTRA-001", "cum": "19951234-01", "invima": "INVIMA 2019M-0012345"})
	for _, bad := range []map[string]any{
		{"code": "X", "name": "Gasa", "kind": "supply", "unit": "unidad"},
		{"code": "GASA-1", "name": "Gasa", "kind": "supply", "unit": "unidad", "medication_code": "MUESTRA-001"},
		{"code": "ACET-2", "name": "Acetaminofén", "kind": "medication", "unit": "tableta"},
		{"code": "ACET-3", "name": "Acetaminofén", "kind": "medication", "unit": "tableta", "medication_code": "MUESTRA-001", "cum": "abc"},
	} {
		code, _ := w.req("POST", "/v1/items", w.buyer, bad)
		assert.Equal(t, http.StatusBadRequest, code, bad)
	}

	next := w.Clock.Now().AddDate(1, 0, 0).Format(time.DateOnly)
	later := w.Clock.Now().AddDate(2, 0, 0).Format(time.DateOnly)
	// Dos entradas a distinto costo: el promedio ponderado es (100×200 + 300×100) / 400 = 125.
	code, out := w.req("POST", "/v1/inventory/receipts", w.buyer, map[string]any{"warehouse_id": central, "document": "FAC-001",
		"lines": []map[string]any{{"item_id": item, "lot_number": "l-100", "expires_on": next, "quantity": 100, "unit_cost": 200}}})
	require.Equal(t, http.StatusCreated, code, out)
	assert.EqualValues(t, 20000, out.(map[string]any)["total"])
	code, out = w.req("POST", "/v1/inventory/receipts", w.buyer, map[string]any{"warehouse_id": central, "document": "FAC-002",
		"lines": []map[string]any{{"item_id": item, "lot_number": "L-200", "expires_on": later, "quantity": 300, "unit_cost": 100}}})
	require.Equal(t, http.StatusCreated, code, out)
	s := stockOf(t, w, central)["ACET-500"]
	assert.EqualValues(t, 400, s["quantity"])
	assert.EqualValues(t, 125, s["average_cost"])
	assert.EqualValues(t, 50000, s["value"])
	lots := s["lots"].([]any)
	require.Len(t, lots, 2)
	assert.Equal(t, "L-100", lots[0].(map[string]any)["lot_number"], "primero el que vence antes")

	// Un lote vencido no entra, ni el mismo lote con otro vencimiento.
	for _, line := range []map[string]any{
		{"item_id": item, "lot_number": "L-300", "expires_on": w.Clock.Now().AddDate(0, 0, -1).Format(time.DateOnly), "quantity": 1, "unit_cost": 1},
		{"item_id": item, "lot_number": "L-100", "expires_on": later, "quantity": 1, "unit_cost": 1},
	} {
		code, _ := w.req("POST", "/v1/inventory/receipts", w.buyer, map[string]any{"warehouse_id": central, "document": "FAC-003", "lines": []any{line}})
		assert.Contains(t, []int{http.StatusBadRequest, http.StatusConflict}, code, line)
	}

	// Traslado a farmacia al costo promedio de origen; no se saca más de lo que hay.
	lot100 := lots[0].(map[string]any)["lot_id"].(string)
	code, out = w.req("POST", "/v1/inventory/transfers", w.pharma, map[string]any{"from_warehouse_id": central, "to_warehouse_id": pharmacy,
		"lines": []map[string]any{{"lot_id": lot100, "quantity": 40}}})
	require.Equal(t, http.StatusCreated, code, out)
	code, _ = w.req("POST", "/v1/inventory/transfers", w.pharma, map[string]any{"from_warehouse_id": central, "to_warehouse_id": pharmacy,
		"lines": []map[string]any{{"lot_id": lot100, "quantity": 61}}})
	assert.Equal(t, http.StatusConflict, code, "quedan 60 en ese lote")
	f := stockOf(t, w, pharmacy)["ACET-500"]
	assert.EqualValues(t, 40, f["quantity"])
	assert.EqualValues(t, 125, f["average_cost"])
	assert.EqualValues(t, 360, stockOf(t, w, central)["ACET-500"]["quantity"])

	// Ajuste con motivo; el kárdex lo registra y no se modifica.
	code, _ = w.req("POST", "/v1/inventory/adjustments", w.pharma, map[string]any{"warehouse_id": pharmacy, "lot_id": lot100, "quantity": -2, "reason": "corto"})
	assert.Equal(t, http.StatusBadRequest, code)
	code, _ = w.req("POST", "/v1/inventory/adjustments", w.pharma, map[string]any{"warehouse_id": pharmacy, "lot_id": lot100, "quantity": -2,
		"reason": "Dos tabletas en blíster roto en el conteo"})
	require.Equal(t, http.StatusNoContent, code)
	code, out = w.req("GET", "/v1/warehouses/"+pharmacy+"/items/"+item+"/kardex", w.pharma, nil)
	require.Equal(t, http.StatusOK, code, out)
	k := out.([]any)
	require.Len(t, k, 2)
	assert.Equal(t, "adjustment_out", k[0].(map[string]any)["kind"])
	assert.EqualValues(t, 38, k[0].(map[string]any)["balance_after"])
	assert.EqualValues(t, -250, k[0].(map[string]any)["total_cost"])
	_, err := w.Pool.Exec(context.Background(), `UPDATE inventory.movements SET quantity = 1`)
	assert.ErrorContains(t, err, "solo inserción")
	_, err = w.Pool.Exec(context.Background(), `UPDATE inventory.balances SET quantity = -1`)
	assert.Error(t, err, "una existencia no es negativa")

	// Mínimos: por debajo se señala.
	code, _ = w.req("PUT", "/v1/warehouses/"+pharmacy+"/levels", w.pharma, map[string]any{"item_id": item, "min_qty": 50, "max_qty": 200})
	require.Equal(t, http.StatusNoContent, code)
	assert.Equal(t, true, stockOf(t, w, pharmacy)["ACET-500"]["below_min"])
}
