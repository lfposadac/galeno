package traceability

import (
	"encoding/csv"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/lfposadac/galeno/internal/modules/access"
	"github.com/lfposadac/galeno/internal/platform/httpx"
)

// Guard pide permisos (lo implementa el módulo de acceso).
type Guard interface {
	Require(p access.Permission, next http.HandlerFunc) http.HandlerFunc
}

type Module struct {
	svc   *Service
	guard Guard
	log   *slog.Logger
}

func New(svc *Service, guard Guard, log *slog.Logger) *Module {
	return &Module{svc: svc, guard: guard, log: log}
}

// Routes: el rastreo y el consolidado del SISMED son de quien maneja el
// inventario; la lista de pacientes que recibieron un lote pide además
// dispensar (el químico farmacéutico), porque nombra pacientes.
func (m *Module) Routes() []httpx.Route {
	g := m.guard.Require
	inv := access.InventoryManage
	return []httpx.Route{
		{Method: "GET", Path: "/v1/lot-trace", Handler: g(inv, m.trace)},
		{Method: "POST", Path: "/v1/lot-trace/recipients", Handler: g(inv, g(access.PharmacyDispense, m.recipients))},
		{Method: "GET", Path: "/v1/reports/sismed", Handler: g(inv, m.sismed)},
	}
}

func reply[T any](m *Module, w http.ResponseWriter, r *http.Request, out T, err error) {
	if err != nil {
		httpx.Fail(w, r, m.log, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (m *Module) trace(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	out, err := m.svc.Trace(r.Context(), q.Get("item_id"), q.Get("lot_number"))
	reply(m, w, r, out, err)
}

// RecipientsInput pide el lote y el motivo de la consulta.
type RecipientsInput struct {
	ItemID    string `json:"item_id"`
	LotNumber string `json:"lot_number"`
	Reason    string `json:"reason"`
}

func (m *Module) recipients(w http.ResponseWriter, r *http.Request) {
	var in RecipientsInput
	err := httpx.Decode(r, &in)
	var out []Recipient
	if err == nil {
		out, err = m.svc.Recipients(r.Context(), in.ItemID, in.LotNumber, in.Reason)
	}
	reply(m, w, r, out, err)
}

func (m *Module) sismed(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	out, err := m.svc.Sismed(r.Context(), q.Get("year"), q.Get("quarter"))
	if err != nil || q.Get("format") != "csv" {
		reply(m, w, r, out, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="sismed-%d-T%d.csv"`, out.Year, out.Quarter))
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"mes", "cum", "registro_invima", "codigo", "producto", "unidad", "unidades_compradas", "valor_compras",
		"costo_unitario_minimo", "costo_unitario_maximo", "unidades_entregadas", "valor_entregado_al_costo"})
	num := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	opt := func(v *float64) string {
		if v == nil {
			return ""
		}
		return num(*v)
	}
	// Un texto que empieza por =, +, - o @ se abre como fórmula en una hoja de
	// cálculo: se antepone un apóstrofo.
	cell := func(v string) string {
		if v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
			return "'" + v
		}
		return v
	}
	for _, x := range out.Rows {
		invima := ""
		if x.INVIMA != nil {
			invima = *x.INVIMA
		}
		_ = cw.Write([]string{x.Month, x.CUM, cell(invima), x.Code, cell(x.Name), cell(x.Unit), num(x.PurchasedUnits), num(x.PurchaseValue),
			opt(x.MinUnitCost), opt(x.MaxUnitCost), num(x.DispensedUnits), num(x.DispensedValue)})
	}
	cw.Flush()
}
