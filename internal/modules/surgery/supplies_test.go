package surgery_test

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

func TestSurgicalKitAndExpenseSheet(t *testing.T) {
	w := setup(t)
	buyer := w.Staff("compras@clinica.example", access.Purchasing)
	billing := w.Staff("facturacion@clinica.example", access.Billing)
	mk := func(path string, body any) string {
		code, out := w.req("POST", path, buyer, body)
		require.Equal(t, http.StatusCreated, code, out)
		return out.(map[string]any)["id"].(string)
	}
	or := mk("/v1/warehouses", map[string]string{"code": "CIR", "name": "Bodega de cirugía", "kind": "surgery"})
	central := mk("/v1/warehouses", map[string]string{"code": "CEN", "name": "Central", "kind": "central"})
	gauze := mk("/v1/items", map[string]any{"code": "GASA", "name": "Gasa estéril", "kind": "supply", "unit": "sobre"})
	suture := mk("/v1/items", map[string]any{"code": "SUT-0", "name": "Sutura absorbible 0", "kind": "supply", "unit": "unidad"})
	year := w.Clock.Now().AddDate(1, 0, 0).Format(time.DateOnly)
	mk("/v1/inventory/receipts", map[string]any{"warehouse_id": or, "document": "FAC-9", "lines": []map[string]any{
		{"item_id": gauze, "lot_number": "G1", "expires_on": year, "quantity": 50, "unit_cost": 400},
		{"item_id": suture, "lot_number": "S1", "expires_on": year, "quantity": 10, "unit_cost": 9000},
	}})

	// Plantilla del carro para la apendicectomía (472101): la arma farmacia o compras.
	kit := map[string]any{"name": "Apendicectomía laparoscópica", "items": []map[string]any{
		{"item_id": gauze, "quantity": 10}, {"item_id": suture, "quantity": 2}}}
	code, _ := w.req("PUT", "/v1/surgery-kits/472101", w.surgeon, kit)
	assert.Equal(t, http.StatusForbidden, code, "el cirujano no arma plantillas")
	code, _ = w.req("PUT", "/v1/surgery-kits/999999", buyer, kit)
	assert.Equal(t, http.StatusBadRequest, code)
	code, out := w.req("PUT", "/v1/surgery-kits/472101", buyer, kit)
	require.Equal(t, http.StatusOK, code, out)
	assert.Len(t, out.(map[string]any)["items"], 2)
	code, out = w.req("GET", "/v1/surgery-kits", w.surgeon, nil)
	require.Equal(t, http.StatusOK, code, out)
	require.Len(t, out, 1)

	code, g := w.schedule(t, w.Clock.Now().Add(time.Hour), 90)
	require.Equal(t, http.StatusCreated, code, g)
	id := g["id"].(string)
	use := func(token string, lines ...map[string]any) (int, any) {
		return w.req("POST", "/v1/surgeries/"+id+"/supplies", token, map[string]any{"warehouse_id": or, "lines": lines})
	}
	code, _ = use(w.nurse, map[string]any{"item_id": gauze, "quantity": 1})
	assert.Equal(t, http.StatusConflict, code, "antes de entrar a sala no hay gastos")

	code, _ = w.req("POST", "/v1/surgeries/"+id+"/start", w.surgeon, nil)
	require.Equal(t, http.StatusOK, code)
	code, sheet := w.req("GET", "/v1/surgeries/"+id+"/supplies?warehouse_id="+or, w.nurse, nil)
	require.Equal(t, http.StatusOK, code, sheet)
	planned := sheet.(map[string]any)["kit"].([]any)
	require.Len(t, planned, 2, "el carro sale de la plantilla de sus procedimientos")
	assert.EqualValues(t, 50, planned[0].(map[string]any)["available"])

	code, _ = use(w.other, map[string]any{"item_id": gauze, "quantity": 1})
	assert.Equal(t, http.StatusForbidden, code, "solo el equipo quirúrgico registra gastos")
	code, _ = w.req("POST", "/v1/surgeries/"+id+"/supplies", w.nurse, map[string]any{"warehouse_id": central,
		"lines": []map[string]any{{"item_id": gauze, "quantity": 1}}})
	assert.Equal(t, http.StatusBadRequest, code, "sale de una bodega de cirugía")
	code, _ = use(w.nurse, map[string]any{"item_id": suture, "quantity": 11})
	assert.Equal(t, http.StatusConflict, code)

	code, sheet = use(w.nurse, map[string]any{"item_id": gauze, "quantity": 12}, map[string]any{"item_id": suture, "quantity": 2, "lot_number": "s1"})
	require.Equal(t, http.StatusCreated, code, sheet)
	sh := sheet.(map[string]any)
	assert.Len(t, sh["lines"], 2)
	assert.EqualValues(t, 12*400+2*9000, sh["total"])
	assert.Equal(t, "surgery.supplies", w.LastAction())

	// Volvieron 2 gasas sin abrir: al mismo lote, y el cargo baja.
	var gauzeLine string
	for _, l := range sh["lines"].([]any) {
		if l.(map[string]any)["code"] == "GASA" {
			gauzeLine = l.(map[string]any)["id"].(string)
		}
	}
	back := func(qty int) (int, any) {
		return w.req("POST", "/v1/surgeries/"+id+"/supplies/returns", w.nurse, map[string]any{"reason": "Sobres sin abrir al cierre",
			"lines": []map[string]any{{"supply_id": gauzeLine, "quantity": qty}}})
	}
	code, _ = back(13)
	assert.Equal(t, http.StatusConflict, code)
	code, sheet = back(2)
	require.Equal(t, http.StatusCreated, code, sheet)
	assert.EqualValues(t, 10*400+2*9000, sheet.(map[string]any)["total"])

	var onHand float64
	require.NoError(t, w.Pool.QueryRow(context.Background(), `SELECT quantity FROM inventory.costs WHERE warehouse_id = $1 AND item_id = $2`,
		or, gauze).Scan(&onHand))
	assert.EqualValues(t, 40, onHand, "el kárdex de la bodega refleja el consumo y la devolución")

	// La cuenta del paciente ve el cargo por producto, sin datos clínicos.
	code, _ = w.req("GET", "/v1/encounters/"+w.encounter+"/surgery-charges", w.nurse, nil)
	assert.Equal(t, http.StatusForbidden, code)
	code, out = w.req("GET", "/v1/encounters/"+w.encounter+"/surgery-charges", billing, nil)
	require.Equal(t, http.StatusOK, code, out)
	charges := out.([]any)
	require.Len(t, charges, 2)
	assert.Equal(t, "Gasa estéril", charges[0].(map[string]any)["name"])
	assert.EqualValues(t, 10, charges[0].(map[string]any)["quantity"])
	assert.EqualValues(t, 4000, charges[0].(map[string]any)["total_cost"])

	// Pasadas 24 horas de terminada, la hoja se cierra.
	w.Clock.Advance(40 * time.Minute)
	w.surgeon, w.nurse = w.Login("cirujano@clinica.example"), w.Login("instrumentadora@clinica.example")
	now := w.Clock.Now()
	code, out = w.req("POST", "/v1/surgeries/"+id+"/complete", w.surgeon, map[string]any{"ended_at": now,
		"description": "Apendicectomía por laparoscopia con tres puertos sin incidentes", "findings": "Apéndice inflamado sin perforación",
		"specimens": 0, "post_diagnosis": "K358", "condition": "alive"})
	require.Equal(t, http.StatusOK, code, out)
	code, _ = use(w.nurse, map[string]any{"item_id": gauze, "quantity": 1})
	assert.Equal(t, http.StatusCreated, code, "se puede completar la hoja al terminar")
	w.Clock.Advance(25 * time.Hour)
	w.nurse = w.Login("instrumentadora@clinica.example")
	code, _ = use(w.nurse, map[string]any{"item_id": gauze, "quantity": 1})
	assert.Equal(t, http.StatusConflict, code)

	_, err := w.Pool.Exec(context.Background(), `UPDATE surgery.supplies SET quantity = 1`)
	assert.Error(t, err, "la hoja de gastos es de solo inserción")

	// Otra sede no ve ni cobra estos insumos.
	w.Admin = w.Login("admin@clinica.example")
	code, out = w.req("POST", "/v1/sites", w.Admin, map[string]string{"code": "SEDE-NORTE", "name": "Sede norte", "municipality_code": "05088"})
	require.Equal(t, http.StatusCreated, code, out)
	north := out.(map[string]any)["id"].(string)
	code, _ = w.req("POST", "/v1/users/"+w.UserID("facturacion@clinica.example")+"/roles", w.Admin, map[string]string{"role": "billing", "site_id": north})
	require.Equal(t, http.StatusCreated, code)
	billing = w.Login("facturacion@clinica.example")
	code, _ = w.Do(testkit.Request{Method: "GET", Path: "/v1/encounters/" + w.encounter + "/surgery-charges", Token: billing, Site: north})
	assert.Equal(t, http.StatusNotFound, code)
}
