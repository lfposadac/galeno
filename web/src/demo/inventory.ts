// Inventario en la demo, con las reglas del servidor (internal/modules/inventory):
// existencias que solo cambian por movimientos, lotes con vencimiento y costo
// promedio ponderado por bodega.

export interface DemoWarehouse { id: string; site_id: string; code: string; name: string; kind: 'central' | 'pharmacy' | 'surgery' | 'ward'; active: boolean }
export interface DemoItem {
  id: string; code: string; name: string; kind: 'medication' | 'supply' | 'device'; unit: string; medication_code: string | null
  cum: string | null; invima: string | null; controlled: boolean; active: boolean
}
export interface DemoLot { id: string; item_id: string; lot_number: string; expires_on: string }
export interface DemoMovement {
  id: number; warehouse_id: string; item_id: string; lot_id: string; kind: string; quantity: number; unit_cost: number; total_cost: number
  balance_after: number; average_after: number; reference_type: string | null; reference_id: string | null; reason: string | null
  created_by: string; created_at: string
}
export interface InventoryStore {
  warehouses: DemoWarehouse[]; items: DemoItem[]; lots: DemoLot[]; movements: DemoMovement[]
  balances: Map<string, number>; costs: Map<string, { quantity: number; average_cost: number }>; levels: Map<string, { min_qty: number; max_qty: number }>
  id: () => string
}

export class StockError extends Error {
  constructor(public status: number, title: string, public detail = '') { super(title) }
}
const r4 = (x: number) => Math.round(x * 10000) / 10000
const r2 = (x: number) => Math.round(x * 100) / 100
const r3 = (x: number) => Math.round(x * 1000) / 1000
export const validQty = (v: unknown) => typeof v === 'number' && v > 0 && v <= 1_000_000 && Math.abs(v * 1000 - Math.round(v * 1000)) < 1e-6
export const bogotaToday = () => new Date().toLocaleDateString('en-CA', { timeZone: 'America/Bogota' })

/** Aplica un movimiento (como move en Go) y devuelve el costo unitario usado. */
export function move(db: InventoryStore, userId: string, warehouseId: string, lotId: string, kind: string, qty: number, unitCost: number,
  refType: string | null, refId: string | null, reason: string | null): number {
  const lot = db.lots.find((l) => l.id === lotId)
  if (!lot) throw new StockError(400, 'Lote inválido')
  const bk = `${warehouseId}|${lotId}`, ck = `${warehouseId}|${lot.item_id}`
  const lotQty = db.balances.get(bk) ?? 0
  const c = db.costs.get(ck) ?? { quantity: 0, average_cost: 0 }
  if (qty < 0 && lotQty + qty < -1e-9) throw new StockError(409, 'No hay existencias suficientes de ese lote', `Hay ${lotQty}`)
  const cost = qty > 0 ? unitCost : c.average_cost
  const stock = r3(c.quantity + qty)
  const avg = qty > 0 && stock > 0 ? r4((c.quantity * c.average_cost + qty * cost) / stock) : c.average_cost
  db.balances.set(bk, r3(lotQty + qty))
  db.costs.set(ck, { quantity: stock, average_cost: avg })
  db.movements.push({ id: db.movements.length + 1, warehouse_id: warehouseId, item_id: lot.item_id, lot_id: lotId, kind, quantity: qty,
    unit_cost: cost, total_cost: r2(qty * cost), balance_after: stock, average_after: avg, reference_type: refType, reference_id: refId,
    reason, created_by: userId, created_at: new Date().toISOString() })
  return cost
}

/** Lote del producto, o uno nuevo; si ya existe, el vencimiento debe coincidir. */
export function lotFor(db: InventoryStore, itemId: string, number: string, expires: string): string {
  const l = db.lots.find((x) => x.item_id === itemId && x.lot_number === number)
  if (l) {
    if (l.expires_on !== expires) throw new StockError(409, `El lote ${number} ya existe con otro vencimiento`, l.expires_on)
    return l.id
  }
  const n = { id: db.id(), item_id: itemId, lot_number: number, expires_on: expires }
  db.lots.push(n)
  return n.id
}

export function stock(db: InventoryStore, warehouseId: string) {
  const today = bogotaToday()
  const soon = new Date(Date.now() + 90 * 86400_000).toLocaleDateString('en-CA', { timeZone: 'America/Bogota' })
  return db.items.filter((i) => db.costs.has(`${warehouseId}|${i.id}`) || db.levels.has(`${warehouseId}|${i.id}`))
    .sort((a, b) => a.name.localeCompare(b.name)).map((item) => {
      const c = db.costs.get(`${warehouseId}|${item.id}`) ?? { quantity: 0, average_cost: 0 }
      const lv = db.levels.get(`${warehouseId}|${item.id}`)
      const lots = db.lots.filter((l) => l.item_id === item.id && (db.balances.get(`${warehouseId}|${l.id}`) ?? 0) > 0)
        .sort((a, b) => a.expires_on.localeCompare(b.expires_on) || a.lot_number.localeCompare(b.lot_number))
        .map((l) => ({ lot_id: l.id, lot_number: l.lot_number, expires_on: l.expires_on, quantity: db.balances.get(`${warehouseId}|${l.id}`)!,
          expired: l.expires_on <= today, expires_soon: l.expires_on > today && l.expires_on <= soon }))
      return { item, quantity: c.quantity, average_cost: c.average_cost, value: r2(c.quantity * c.average_cost), min_qty: lv?.min_qty ?? null,
        max_qty: lv?.max_qty ?? null, below_min: !!lv && c.quantity < lv.min_qty, lots }
    })
}

export interface InventoryCtx {
  db: InventoryStore; site: string; me: string
  is: (method: string, pattern: string) => boolean
  at: (i: number) => string
  q: (name: string) => string
  body: <T>() => Promise<T>
  need: (permission: string) => void
  record: (action: string, type: string, id: string | null) => void
  name: (userId: string) => string
  medication: (code: string) => boolean
}

export async function inventory(c: InventoryCtx): Promise<{ status: number; body?: unknown } | null> {
  const { db, is, at } = c
  const bad = (title: string, detail = '') => new StockError(400, title, detail)
  const wh = (id: string) => {
    const w = db.warehouses.find((x) => x.id === id && x.site_id === c.site)
    if (!w) throw bad('Bodega inválida')
    if (!w.active) throw new StockError(409, 'La bodega está inactiva')
    return w
  }
  if (is('GET', '/v1/warehouses')) {
    c.need('inventory.manage')
    return { status: 200, body: db.warehouses.filter((w) => w.site_id === c.site).sort((a, b) => a.code.localeCompare(b.code)) }
  }
  if (is('POST', '/v1/warehouses')) {
    c.need('inventory.manage')
    const i = await c.body<{ code: string; name: string; kind: DemoWarehouse['kind'] }>()
    const code = (i.code ?? '').trim().toUpperCase()
    if (!/^[A-Z0-9-]{1,20}$/.test(code)) throw bad('Código inválido')
    if (!i.name?.trim() || i.name.trim().length < 2) throw bad('Escribe el nombre de la bodega')
    if (!['central', 'pharmacy', 'surgery', 'ward'].includes(i.kind)) throw bad('Tipo de bodega inválido')
    if (db.warehouses.some((w) => w.site_id === c.site && w.code === code)) throw new StockError(409, 'Ya hay una bodega con ese código')
    const w: DemoWarehouse = { id: db.id(), site_id: c.site, code, name: i.name.trim(), kind: i.kind, active: true }
    db.warehouses.push(w)
    c.record('inventory.warehouse_create', 'warehouse', w.id)
    return { status: 201, body: w }
  }
  if (is('GET', '/v1/warehouses/:id/stock')) {
    c.need('inventory.manage')
    const w = db.warehouses.find((x) => x.id === at(2) && x.site_id === c.site)
    if (!w) throw new StockError(404, 'No encontrado')
    return { status: 200, body: stock(db, w.id) }
  }
  if (is('PUT', '/v1/warehouses/:id/levels')) {
    c.need('inventory.manage')
    const w = wh(at(2))
    const i = await c.body<{ item_id: string; min_qty: number; max_qty: number }>()
    if (!(i.min_qty >= 0 && i.max_qty >= i.min_qty)) throw bad('Mínimo y máximo inválidos')
    if (!db.items.some((x) => x.id === i.item_id)) throw bad('Producto inválido')
    db.levels.set(`${w.id}|${i.item_id}`, { min_qty: i.min_qty, max_qty: i.max_qty })
    c.record('inventory.level_set', 'warehouse', w.id)
    return { status: 204 }
  }
  if (is('GET', '/v1/warehouses/:id/items/:item/kardex')) {
    c.need('inventory.manage')
    const w = db.warehouses.find((x) => x.id === at(2) && x.site_id === c.site)
    if (!w) throw new StockError(404, 'No encontrado')
    return { status: 200, body: db.movements.filter((m) => m.warehouse_id === w.id && m.item_id === at(4)).sort((a, b) => b.id - a.id)
      .map((m) => ({ ...m, lot_number: db.lots.find((l) => l.id === m.lot_id)!.lot_number, created_by: c.name(m.created_by) })) }
  }
  if (is('GET', '/v1/items')) {
    c.need('inventory.manage')
    const q = c.q('q').toLowerCase()
    return { status: 200, body: db.items.filter((i) => !q || i.code.toLowerCase().includes(q) || i.name.toLowerCase().includes(q))
      .sort((a, b) => a.name.localeCompare(b.name)) }
  }
  if (is('POST', '/v1/items')) {
    c.need('inventory.manage')
    const i = await c.body<Partial<DemoItem>>()
    const code = (i.code ?? '').trim().toUpperCase()
    const med = i.medication_code?.trim() || null
    if (!/^[A-Z0-9-]{2,30}$/.test(code)) throw bad('Código inválido')
    if (!i.name || i.name.trim().length < 2) throw bad('Escribe el nombre del producto')
    if (!['medication', 'supply', 'device'].includes(i.kind ?? '')) throw bad('Tipo de producto inválido')
    if (!i.unit?.trim()) throw bad('Escribe la unidad de dispensación')
    if ((i.kind === 'medication') !== !!med) throw bad('Un medicamento se asocia a la tabla de medicamentos')
    if (med && !c.medication(med)) throw bad('Medicamento desconocido')
    if (i.cum && !/^[0-9]{1,12}-[0-9]{1,3}$/.test(i.cum)) throw bad('CUM inválido')
    if (i.controlled && i.kind !== 'medication') throw bad('Solo un medicamento es de control especial')
    if (db.items.some((x) => x.code === code)) throw new StockError(409, 'Ya hay un producto con ese código')
    const it: DemoItem = { id: db.id(), code, name: i.name.trim(), kind: i.kind as DemoItem['kind'], unit: i.unit.trim(), medication_code: med,
      cum: i.cum || null, invima: i.invima?.trim() || null, controlled: !!i.controlled, active: true }
    db.items.push(it)
    c.record('inventory.item_create', 'item', it.id)
    return { status: 201, body: it }
  }
  if (is('POST', '/v1/inventory/receipts')) {
    c.need('inventory.manage')
    const i = await c.body<{ warehouse_id: string; document: string; lines: { item_id: string; lot_number: string; expires_on: string; quantity: number; unit_cost: number }[] }>()
    const doc = (i.document ?? '').trim()
    if (doc.length < 3 || doc.length > 60) throw bad('Escribe el documento de la entrada')
    if (!i.lines?.length || i.lines.length > 100) throw bad('La entrada lleva entre 1 y 100 líneas')
    const w = wh(i.warehouse_id)
    const today = bogotaToday()
    for (const l of i.lines) {
      l.lot_number = (l.lot_number ?? '').trim().toUpperCase()
      if (!db.items.some((x) => x.id === l.item_id && x.active)) throw bad('Producto inválido o inactivo')
      if (!/^[A-Z0-9/.-]{1,30}$/.test(l.lot_number)) throw bad('Lote inválido')
      if (!validQty(l.quantity)) throw bad('Cantidad inválida')
      if (!(l.unit_cost >= 0)) throw bad('Costo unitario inválido')
      if (!/^\d{4}-\d{2}-\d{2}$/.test(l.expires_on ?? '')) throw bad('Vencimiento inválido')
      if (l.expires_on <= today) throw bad(`Ese lote ya está vencido: ${l.lot_number}`)
    }
    const id = db.id()
    let total = 0
    for (const l of i.lines) {
      const lot = lotFor(db, l.item_id, l.lot_number, l.expires_on)
      move(db, c.me, w.id, lot, 'receipt', l.quantity, l.unit_cost, 'receipt', id, `Entrada ${doc}`)
      total += r2(l.quantity * l.unit_cost)
    }
    c.record('inventory.receive', 'receipt', id)
    return { status: 201, body: { id, lines: i.lines.length, total: r2(total) } }
  }
  if (is('POST', '/v1/inventory/transfers')) {
    c.need('inventory.manage')
    const i = await c.body<{ from_warehouse_id: string; to_warehouse_id: string; lines: { lot_id: string; quantity: number }[] }>()
    if (i.from_warehouse_id === i.to_warehouse_id) throw bad('La bodega de origen y la de destino son la misma')
    const from = wh(i.from_warehouse_id), to = wh(i.to_warehouse_id)
    if (!i.lines?.length) throw bad('El traslado lleva entre 1 y 100 líneas')
    for (const l of i.lines) if (!validQty(l.quantity)) throw bad('Cantidad inválida')
    for (const l of i.lines) {
      const have = db.balances.get(`${from.id}|${l.lot_id}`) ?? 0
      if (have < l.quantity) throw new StockError(409, 'No hay existencias suficientes de ese lote', `Hay ${have}`)
    }
    const id = db.id()
    for (const l of i.lines) {
      const cost = move(db, c.me, from.id, l.lot_id, 'transfer_out', -l.quantity, 0, 'transfer', id, null)
      move(db, c.me, to.id, l.lot_id, 'transfer_in', l.quantity, cost, 'transfer', id, null)
    }
    c.record('inventory.transfer', 'transfer', id)
    return { status: 201, body: { id } }
  }
  if (is('POST', '/v1/inventory/adjustments')) {
    c.need('inventory.manage')
    const i = await c.body<{ warehouse_id: string; lot_id: string; quantity: number; reason: string }>()
    if (!validQty(Math.abs(i.quantity ?? 0))) throw bad('Cantidad inválida')
    const reason = (i.reason ?? '').trim()
    if (reason.length < 10 || reason.length > 500) throw bad('Escribe el motivo del ajuste', 'Entre 10 y 500 caracteres')
    const w = wh(i.warehouse_id)
    const lot = db.lots.find((l) => l.id === i.lot_id)
    if (!lot) throw bad('Lote inválido')
    const avg = db.costs.get(`${w.id}|${lot.item_id}`)?.average_cost ?? 0
    const id = db.id()
    move(db, c.me, w.id, lot.id, i.quantity > 0 ? 'adjustment_in' : 'adjustment_out', i.quantity, avg, 'adjustment', id, reason)
    c.record('inventory.adjust', 'adjustment', id)
    return { status: 204 }
  }
  return null
}
