package surgery

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/lfposadac/galeno/internal/modules/access"
	"github.com/lfposadac/galeno/internal/modules/inventory"
	"github.com/lfposadac/galeno/internal/platform/httpx"
)

// ---------- carro quirúrgico: plantillas por procedimiento ----------

// KitItem es un insumo de una plantilla.
type KitItem struct {
	ItemID   string  `json:"item_id"`
	Code     string  `json:"code"`
	Name     string  `json:"name"`
	Unit     string  `json:"unit"`
	Quantity float64 `json:"quantity"`
}

// Kit es la plantilla de insumos de un procedimiento en la sede.
type Kit struct {
	ID          string    `json:"id"`
	CUPSCode    string    `json:"cups_code"`
	Description string    `json:"description"`
	Name        string    `json:"name"`
	UpdatedBy   string    `json:"updated_by"`
	UpdatedAt   time.Time `json:"updated_at"`
	Items       []KitItem `json:"items"`
}

type KitItemInput struct {
	ItemID   string  `json:"item_id"`
	Quantity float64 `json:"quantity"`
}

type KitInput struct {
	Name  string         `json:"name"`
	Items []KitItemInput `json:"items"`
}

func validQty(v float64) bool {
	return v > 0 && v <= 100000 && v*1000 == float64(int64(v*1000))
}

func newID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// Kits devuelve las plantillas de la sede.
func (s *Service) Kits(ctx context.Context) ([]Kit, error) {
	return s.kits(ctx, s.db, `k.site_id = $1`, principal(ctx).SiteID)
}

func (s *Service) kits(ctx context.Context, q inventory.Querier, where string, args ...any) ([]Kit, error) {
	rows, err := q.Query(ctx, `SELECT k.id, k.cups_code, c.description, k.name, u.full_name, k.updated_at
		FROM surgery.kits k JOIN reference.cups c ON c.code = k.cups_code JOIN identity.users u ON u.id = k.updated_by
		WHERE `+where+` ORDER BY k.cups_code`, args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Kit, error) {
		var k Kit
		err := r.Scan(&k.ID, &k.CUPSCode, &k.Description, &k.Name, &k.UpdatedBy, &k.UpdatedAt)
		k.Items = []KitItem{}
		return k, err
	})
	if err != nil || len(list) == 0 {
		return list, err
	}
	ids := make([]string, len(list))
	byID := map[string]*Kit{}
	for i := range list {
		ids[i] = list[i].ID
		byID[list[i].ID] = &list[i]
	}
	rows, err = q.Query(ctx, `SELECT kit_id, item_id, quantity FROM surgery.kit_items WHERE kit_id = ANY($1::uuid[])`, ids)
	if err != nil {
		return nil, err
	}
	type row struct {
		kit string
		KitItem
	}
	items, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
		var x row
		err := r.Scan(&x.kit, &x.ItemID, &x.Quantity)
		return x, err
	})
	if err != nil {
		return nil, err
	}
	itemIDs := make([]string, len(items))
	for i, x := range items {
		itemIDs[i] = x.ItemID
	}
	labels, err := inventory.ItemLabels(ctx, q, itemIDs)
	if err != nil {
		return nil, err
	}
	for _, x := range items {
		l := labels[x.ItemID]
		x.Code, x.Name, x.Unit = l.Code, l.Name, l.Unit
		byID[x.kit].Items = append(byID[x.kit].Items, x.KitItem)
	}
	for i := range list {
		sort.Slice(list[i].Items, func(a, b int) bool { return list[i].Items[a].Name < list[i].Items[b].Name })
	}
	return list, nil
}

// SaveKit crea o reemplaza la plantilla de un procedimiento en la sede.
func (s *Service) SaveKit(ctx context.Context, cups string, in KitInput) (Kit, error) {
	cups = strings.ToUpper(strings.TrimSpace(cups))
	in.Name = strings.Join(strings.Fields(in.Name), " ")
	if !textBetween(in.Name, 3, 120) {
		return Kit{}, bad("Escribe el nombre del carro", "De 3 a 120 caracteres")
	}
	if len(in.Items) == 0 || len(in.Items) > 60 {
		return Kit{}, bad("El carro lleva de 1 a 60 insumos", "")
	}
	seen := map[string]bool{}
	ids := []string{}
	for _, it := range in.Items {
		if !httpx.ValidUUID(it.ItemID) || seen[it.ItemID] {
			return Kit{}, bad("Producto inválido o repetido", "")
		}
		if !validQty(it.Quantity) {
			return Kit{}, bad("Cantidad inválida", "")
		}
		seen[it.ItemID] = true
		ids = append(ids, it.ItemID)
	}
	pr := principal(ctx)
	var out Kit
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM reference.cups WHERE code = $1)`, cups).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return bad("Procedimiento CUPS desconocido", cups)
		}
		labels, err := inventory.ItemLabels(ctx, tx, ids)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if l, ok := labels[id]; !ok || !l.Active {
				return bad("Producto inválido o inactivo", "")
			}
		}
		var id string
		if err := tx.QueryRow(ctx, `INSERT INTO surgery.kits (site_id, cups_code, name, updated_by, updated_at) VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (site_id, cups_code) DO UPDATE SET name = excluded.name, updated_by = excluded.updated_by, updated_at = excluded.updated_at
			RETURNING id`, pr.SiteID, cups, in.Name, pr.UserID, s.now()).Scan(&id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM surgery.kit_items WHERE kit_id = $1`, id); err != nil {
			return err
		}
		for _, it := range in.Items {
			if _, err := tx.Exec(ctx, `INSERT INTO surgery.kit_items (kit_id, item_id, quantity) VALUES ($1, $2, $3)`, id, it.ItemID, it.Quantity); err != nil {
				return err
			}
		}
		if err := record(ctx, tx, "surgery.kit_save", "surgery_kit", id, ""); err != nil {
			return err
		}
		list, err := s.kits(ctx, tx, `k.id = $1`, id)
		if err == nil && len(list) == 1 {
			out = list[0]
		}
		return err
	})
	return out, err
}

// ---------- hoja de gastos ----------

// Supply es una línea de la hoja de gastos.
type Supply struct {
	ID          string    `json:"id"`
	ItemID      string    `json:"item_id"`
	Code        string    `json:"code"`
	Name        string    `json:"name"`
	Unit        string    `json:"unit"`
	LotNumber   string    `json:"lot_number"`
	ExpiresOn   string    `json:"expires_on"`
	Warehouse   string    `json:"warehouse"`
	Quantity    float64   `json:"quantity"`
	UnitCost    float64   `json:"unit_cost"`
	TotalCost   float64   `json:"total_cost"`
	Returned    float64   `json:"returned"`
	ReturnsOf   *string   `json:"returns_of"`
	Reason      *string   `json:"reason"`
	RecordedBy  string    `json:"recorded_by"`
	RecordedAt  time.Time `json:"recorded_at"`
	lotID       string
	warehouseID string
}

// Planned es un insumo del carro de los procedimientos de la cirugía, con lo
// que ya se usó y lo que hay en la bodega elegida.
type Planned struct {
	KitItem
	Used      float64  `json:"used"`
	Available *float64 `json:"available"`
}

// Sheet es la hoja de gastos de una cirugía.
type Sheet struct {
	SurgeryID  string                `json:"surgery_id"`
	Status     string                `json:"status"`
	Warehouses []inventory.Warehouse `json:"warehouses"`
	Kit        []Planned             `json:"kit"`
	Lines      []Supply              `json:"lines"`
	Total      float64               `json:"total"`
}

// canRecord: quien registra gastos está en el equipo quirúrgico y la cirugía
// está en sala o cumplida hace menos de 24 horas.
const supplyWindow = 24 * time.Hour

// Sheet devuelve la hoja de gastos, con las reglas de la historia.
func (s *Service) Sheet(ctx context.Context, id, warehouseID string) (Sheet, error) {
	if !httpx.ValidUUID(id) {
		return Sheet{}, errNotFound
	}
	g, err := s.load(ctx, id)
	if err != nil {
		return Sheet{}, err
	}
	if err := s.readable(ctx, g.PatientID, id); err != nil {
		return Sheet{}, err
	}
	var out Sheet
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if warehouseID != "" {
			if err := inventory.WarehouseOfKind(ctx, tx, warehouseID, principal(ctx).SiteID, "surgery"); err != nil {
				return err
			}
		}
		var err error
		out, err = s.sheet(ctx, tx, g, warehouseID)
		return err
	})
	return out, err
}

func (s *Service) sheet(ctx context.Context, tx pgx.Tx, g Surgery, warehouseID string) (Sheet, error) {
	out := Sheet{SurgeryID: g.ID, Status: g.Status, Kit: []Planned{}, Lines: []Supply{}}
	pr := principal(ctx)
	var err error
	if out.Warehouses, err = inventory.WarehousesOfKind(ctx, tx, pr.SiteID, "surgery"); err != nil {
		return out, err
	}
	rows, err := tx.Query(ctx, `SELECT s.id, s.item_id, s.lot_id, s.warehouse_id, s.quantity, s.unit_cost, s.total_cost, s.returns_of, s.reason,
			u.full_name, s.recorded_at,
			coalesce((SELECT -sum(r.quantity) FROM surgery.supplies r WHERE r.returns_of = s.id), 0)
		FROM surgery.supplies s JOIN identity.users u ON u.id = s.recorded_by
		WHERE s.surgery_id = $1 ORDER BY s.recorded_at, s.id`, g.ID)
	if err != nil {
		return out, err
	}
	out.Lines, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Supply, error) {
		var x Supply
		err := r.Scan(&x.ID, &x.ItemID, &x.lotID, &x.warehouseID, &x.Quantity, &x.UnitCost, &x.TotalCost, &x.ReturnsOf, &x.Reason,
			&x.RecordedBy, &x.RecordedAt, &x.Returned)
		return x, err
	})
	if err != nil {
		return out, err
	}
	var procs []string
	for _, p := range g.Procedures {
		procs = append(procs, p.Code)
	}
	kits, err := s.kits(ctx, tx, `k.site_id = $1 AND k.cups_code = ANY($2::text[])`, pr.SiteID, procs)
	if err != nil {
		return out, err
	}
	planned := map[string]*Planned{}
	order := []string{}
	for _, k := range kits {
		for _, it := range k.Items {
			if p, ok := planned[it.ItemID]; ok {
				p.Quantity += it.Quantity
				continue
			}
			planned[it.ItemID] = &Planned{KitItem: it}
			order = append(order, it.ItemID)
		}
	}
	itemIDs, lotIDs, whIDs := []string{}, []string{}, []string{}
	for _, l := range out.Lines {
		itemIDs, lotIDs, whIDs = append(itemIDs, l.ItemID), append(lotIDs, l.lotID), append(whIDs, l.warehouseID)
		if p, ok := planned[l.ItemID]; ok {
			p.Used += l.Quantity
		}
		out.Total += l.TotalCost
	}
	items, err := inventory.ItemLabels(ctx, tx, itemIDs)
	if err != nil {
		return out, err
	}
	lots, names, err := inventory.Labels(ctx, tx, lotIDs, whIDs)
	if err != nil {
		return out, err
	}
	for i := range out.Lines {
		l := &out.Lines[i]
		it, lot := items[l.ItemID], lots[l.lotID]
		l.Code, l.Name, l.Unit, l.LotNumber, l.ExpiresOn, l.Warehouse = it.Code, it.Name, it.Unit, lot.Number, lot.ExpiresOn, names[l.warehouseID]
	}
	var onHand map[string]float64
	if warehouseID != "" && len(order) > 0 {
		if onHand, err = inventory.OnHand(ctx, tx, s.now().In(Bogota).Format(time.DateOnly), warehouseID, order); err != nil {
			return out, err
		}
	}
	for _, id := range order {
		p := *planned[id]
		if onHand != nil {
			v := onHand[id]
			p.Available = &v
		}
		out.Kit = append(out.Kit, p)
	}
	out.Total = float64(int64(out.Total*100+0.5)) / 100
	return out, nil
}

// SupplyLine es un insumo usado. LotNumber es opcional (el lote leído del
// empaque); sin él sale primero el que vence antes.
type SupplyLine struct {
	ItemID    string  `json:"item_id"`
	Quantity  float64 `json:"quantity"`
	LotNumber *string `json:"lot_number"`
}

type SupplyInput struct {
	WarehouseID string       `json:"warehouse_id"`
	Lines       []SupplyLine `json:"lines"`
}

// supplyLock bloquea la cirugía y revisa que quien registra esté en el
// equipo y que la cirugía esté en sala o cumplida hace menos de 24 horas.
func (s *Service) supplyLock(ctx context.Context, tx pgx.Tx, id string) (Surgery, error) {
	status, _, _, role, _, err := s.locked(ctx, tx, id)
	if err != nil {
		return Surgery{}, err
	}
	if role == "" {
		return Surgery{}, httpx.Errf(http.StatusForbidden, "No estás en el equipo de esta cirugía", "")
	}
	g, err := s.load(ctx, id)
	if err != nil {
		return Surgery{}, err
	}
	switch {
	case status == "in_progress":
	case status == "completed" && g.EndedAt != nil && s.now().Sub(*g.EndedAt) <= supplyWindow:
	case status == "completed":
		return Surgery{}, conflict("La hoja de gastos ya se cerró", "Se registra hasta 24 horas después de terminar la cirugía")
	default:
		return Surgery{}, conflict("La cirugía no ha entrado a sala", "")
	}
	return g, nil
}

// RecordSupplies registra lo usado en la cirugía: sale de la bodega de
// cirugía al costo promedio y queda como cargo de la atención.
func (s *Service) RecordSupplies(ctx context.Context, id string, in SupplyInput) (Sheet, error) {
	if !httpx.ValidUUID(id) {
		return Sheet{}, errNotFound
	}
	if len(in.Lines) == 0 || len(in.Lines) > 60 {
		return Sheet{}, bad("Registra de 1 a 60 insumos", "")
	}
	for i, l := range in.Lines {
		if !httpx.ValidUUID(l.ItemID) {
			return Sheet{}, bad("Producto inválido", "")
		}
		if !validQty(l.Quantity) {
			return Sheet{}, bad("Cantidad inválida", "")
		}
		if l.LotNumber != nil {
			v := strings.ToUpper(strings.TrimSpace(*l.LotNumber))
			if v == "" {
				in.Lines[i].LotNumber = nil
			} else {
				in.Lines[i].LotNumber = &v
			}
		}
	}
	pr := principal(ctx)
	now := s.now()
	today := now.In(Bogota).Format(time.DateOnly)
	var out Sheet
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		g, err := s.supplyLock(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := inventory.WarehouseOfKind(ctx, tx, in.WarehouseID, pr.SiteID, "surgery"); err != nil {
			return err
		}
		for _, l := range in.Lines {
			lot := ""
			if l.LotNumber != nil {
				lot = *l.LotNumber
			}
			allocs, err := inventory.AllocateItem(ctx, tx, today, in.WarehouseID, l.ItemID, l.Quantity, lot)
			if err != nil {
				return err
			}
			for _, a := range allocs {
				if a.Controlled {
					ok, err := s.access.Can(ctx, pr.UserID, pr.SiteID, access.ControlledDrugs)
					if err != nil {
						return err
					}
					if !ok {
						return httpx.Errf(http.StatusForbidden, "Sin permiso para medicamentos de control especial", "")
					}
				}
				supplyID := newID()
				cost, err := inventory.Issue(ctx, tx, now, in.WarehouseID, a.LotID, a.Quantity, "surgery", g.ID)
				if err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `INSERT INTO surgery.supplies (id, surgery_id, encounter_id, patient_id, warehouse_id, item_id, lot_id,
						quantity, unit_cost, recorded_by, recorded_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
					supplyID, g.ID, g.EncounterID, g.PatientID, in.WarehouseID, a.ItemID, a.LotID, a.Quantity, cost, pr.UserID, now); err != nil {
					return err
				}
			}
		}
		if err := record(ctx, tx, "surgery.supplies", "surgery", g.ID, g.PatientID); err != nil {
			return err
		}
		out, err = s.sheet(ctx, tx, g, in.WarehouseID)
		return err
	})
	return out, err
}

type SupplyReturnLine struct {
	SupplyID string  `json:"supply_id"`
	Quantity float64 `json:"quantity"`
}

type SupplyReturnInput struct {
	Reason string             `json:"reason"`
	Lines  []SupplyReturnLine `json:"lines"`
}

// ReturnSupplies devuelve a la bodega lo que salió y no se usó: vuelve al
// mismo lote al costo con que salió y descuenta el cargo.
func (s *Service) ReturnSupplies(ctx context.Context, id string, in SupplyReturnInput) (Sheet, error) {
	if !httpx.ValidUUID(id) {
		return Sheet{}, errNotFound
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if !textBetween(in.Reason, 10, 500) {
		return Sheet{}, bad("Escribe el motivo de la devolución", "De 10 a 500 caracteres")
	}
	if len(in.Lines) == 0 || len(in.Lines) > 60 {
		return Sheet{}, bad("Elige qué se devuelve", "")
	}
	for _, l := range in.Lines {
		if !httpx.ValidUUID(l.SupplyID) || !validQty(l.Quantity) {
			return Sheet{}, bad("Línea inválida", "")
		}
	}
	pr := principal(ctx)
	now := s.now()
	today := now.In(Bogota).Format(time.DateOnly)
	var out Sheet
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		g, err := s.supplyLock(ctx, tx, id)
		if err != nil {
			return err
		}
		for _, l := range in.Lines {
			var itemID, lotID, warehouseID string
			var qty, cost, back float64
			err := tx.QueryRow(ctx, `SELECT item_id, lot_id, warehouse_id, quantity, unit_cost,
					coalesce((SELECT -sum(r.quantity) FROM surgery.supplies r WHERE r.returns_of = s.id), 0)
				FROM surgery.supplies s WHERE s.id = $1 AND s.surgery_id = $2 AND s.quantity > 0`, l.SupplyID, g.ID).
				Scan(&itemID, &lotID, &warehouseID, &qty, &cost, &back)
			if errors.Is(err, pgx.ErrNoRows) {
				return bad("Línea inválida", "No es un consumo de esta cirugía")
			}
			if err != nil {
				return err
			}
			if l.Quantity > qty-back+1e-9 {
				return conflict("Es más de lo que salió", fmt.Sprintf("Se pueden devolver %g", qty-back))
			}
			if err := inventory.Return(ctx, tx, now, today, warehouseID, lotID, l.Quantity, cost, "surgery", g.ID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO surgery.supplies (id, surgery_id, encounter_id, patient_id, warehouse_id, item_id, lot_id,
					quantity, unit_cost, returns_of, reason, recorded_by, recorded_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
				newID(), g.ID, g.EncounterID, g.PatientID, warehouseID, itemID, lotID, -l.Quantity, cost, l.SupplyID, in.Reason, pr.UserID, now); err != nil {
				return err
			}
		}
		if err := record(ctx, tx, "surgery.supplies_return", "surgery", g.ID, g.PatientID); err != nil {
			return err
		}
		out, err = s.sheet(ctx, tx, g, "")
		return err
	})
	return out, err
}

// Charge es el cargo de insumos de una atención: lo que la cuenta del
// paciente cobrará por producto (lo usado menos lo devuelto).
type Charge struct {
	ItemID    string  `json:"item_id"`
	Code      string  `json:"code"`
	Name      string  `json:"name"`
	Unit      string  `json:"unit"`
	Quantity  float64 `json:"quantity"`
	TotalCost float64 `json:"total_cost"`
}

// Charges suma los insumos quirúrgicos de una atención de la sede, para la
// cuenta del paciente. Solo cantidades y costos por producto: nada clínico.
func (s *Service) Charges(ctx context.Context, encounterID string) ([]Charge, error) {
	if !httpx.ValidUUID(encounterID) {
		return nil, errNotFound
	}
	e, err := s.encounters.Get(ctx, encounterID)
	if err != nil {
		return nil, err
	}
	if e.SiteID != principal(ctx).SiteID {
		return nil, errNotFound
	}
	rows, err := s.db.Query(ctx, `SELECT item_id, sum(quantity), sum(total_cost) FROM surgery.supplies
		WHERE encounter_id = $1 GROUP BY item_id HAVING sum(quantity) > 0`, encounterID)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Charge, error) {
		var c Charge
		err := r.Scan(&c.ItemID, &c.Quantity, &c.TotalCost)
		return c, err
	})
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(list))
	for i := range list {
		ids[i] = list[i].ItemID
	}
	labels, err := inventory.ItemLabels(ctx, s.db, ids)
	if err != nil {
		return nil, err
	}
	for i := range list {
		l := labels[list[i].ItemID]
		list[i].Code, list[i].Name, list[i].Unit = l.Code, l.Name, l.Unit
	}
	sort.Slice(list, func(a, b int) bool { return list[a].Name < list[b].Name })
	return list, nil
}

// LotUse es a quién llegó parte de un lote en cirugía.
type LotUse struct {
	PatientID string    `json:"patient_id"`
	Quantity  float64   `json:"quantity"`
	At        time.Time `json:"at"`
	Reference string    `json:"reference"`
}

// LotPatients dice en qué cirugías de la sede se usó un lote (lo usado menos
// lo devuelto), para un retiro del mercado.
func LotPatients(ctx context.Context, q inventory.Querier, siteID, lotID string) ([]LotUse, error) {
	rows, err := q.Query(ctx, `SELECT s.patient_id, sum(s.quantity), min(s.recorded_at), s.surgery_id::text
		FROM surgery.supplies s JOIN surgery.surgeries g ON g.id = s.surgery_id
		WHERE s.lot_id = $1 AND g.site_id = $2 GROUP BY s.patient_id, s.surgery_id HAVING sum(s.quantity) > 0 ORDER BY min(s.recorded_at)`, lotID, siteID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[LotUse])
}
