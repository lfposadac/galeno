// Carro quirúrgico y hoja de gastos en la demo, con las reglas del servidor
// (internal/modules/surgery/supplies.go): plantillas por procedimiento, consumo
// desde la bodega de cirugía por el lote que vence antes y devoluciones.
import { bogotaToday, move, StockError, type InventoryStore } from './inventory'
import type { DemoSurgery } from './surgery'

export interface DemoKit { id: string; site_id: string; cups_code: string; name: string; updated_by: string; updated_at: string; items: { item_id: string; quantity: number }[] }
export interface DemoSupply {
  id: string; surgery_id: string; encounter_id: string; patient_id: string; warehouse_id: string; item_id: string; lot_id: string
  quantity: number; unit_cost: number; returns_of: string | null; reason: string | null; recorded_by: string; recorded_at: string
}
export interface SuppliesStore extends InventoryStore {
  surgeries: DemoSurgery[]; kits: DemoKit[]; supplies: DemoSupply[]
  encounters: { id: string; site_id: string }[]
}

export interface SuppliesCtx {
  db: SuppliesStore; site: string; me: string
  is: (method: string, pattern: string) => boolean
  at: (i: number) => string
  q: (name: string) => string
  body: <T>() => Promise<T>
  need: (permission: string) => void
  can: (permission: string) => boolean
  readable: (patientId: string, resourceId: string) => void
  record: (action: string, type: string, id: string | null, patient: string | null) => void
  name: (userId: string) => string
  cups: (code: string) => { description: string } | undefined
}

const r2 = (x: number) => Math.round(x * 100) / 100
const validQty = (v: unknown) => typeof v === 'number' && v > 0 && v <= 100000 && Math.abs(v * 1000 - Math.round(v * 1000)) < 1e-6
const WINDOW_MS = 24 * 3600_000

export async function supplies(c: SuppliesCtx): Promise<{ status: number; body?: unknown } | null> {
  const { db, is, at } = c
  const bad = (title: string, detail = '') => new StockError(400, title, detail)
  const conflict = (title: string, detail = '') => new StockError(409, title, detail)
  const label = (id: string) => {
    const i = db.items.find((x) => x.id === id)!
    return { code: i.code, name: i.name, unit: i.unit }
  }
  const kitOut = (k: DemoKit) => ({
    id: k.id, cups_code: k.cups_code, description: c.cups(k.cups_code)?.description ?? '', name: k.name, updated_by: c.name(k.updated_by),
    updated_at: k.updated_at,
    items: k.items.map((i) => ({ item_id: i.item_id, ...label(i.item_id), quantity: i.quantity })).sort((a, b) => a.name.localeCompare(b.name)),
  })
  const surgeryWh = (id: string) => {
    const w = db.warehouses.find((x) => x.id === id && x.site_id === c.site)
    if (!w) throw bad('Bodega inválida', 'No es una bodega de esta sede')
    if (w.kind !== 'surgery' || !w.active) throw bad('Bodega inválida', 'Se usa una bodega de cirugía activa')
    return w
  }
  const returnedOf = (id: string) => -db.supplies.filter((s) => s.returns_of === id).reduce((a, s) => a + s.quantity, 0)
  const sheet = (g: DemoSurgery, warehouseId: string | null) => {
    const today = bogotaToday()
    const lines = db.supplies.filter((s) => s.surgery_id === g.id).sort((a, b) => a.recorded_at.localeCompare(b.recorded_at))
    const planned = new Map<string, { item_id: string; code: string; name: string; unit: string; quantity: number; used: number; available: number | null }>()
    for (const k of db.kits.filter((x) => x.site_id === c.site && g.procedures.includes(x.cups_code)).sort((a, b) => a.cups_code.localeCompare(b.cups_code))) {
      for (const i of kitOut(k).items) {
        const p = planned.get(i.item_id)
        if (p) p.quantity += i.quantity
        else planned.set(i.item_id, { ...i, used: 0, available: null })
      }
    }
    for (const l of lines) { const p = planned.get(l.item_id); if (p) p.used += l.quantity }
    if (warehouseId) {
      for (const p of planned.values()) {
        p.available = db.lots.filter((l) => l.item_id === p.item_id && l.expires_on > today).reduce((a, l) => a + (db.balances.get(`${warehouseId}|${l.id}`) ?? 0), 0)
      }
    }
    return {
      surgery_id: g.id, status: g.status,
      warehouses: db.warehouses.filter((w) => w.site_id === c.site && w.kind === 'surgery' && w.active).map(({ site_id: _s, ...w }) => { void _s; return w }),
      kit: [...planned.values()],
      lines: lines.map((l) => {
        const lot = db.lots.find((x) => x.id === l.lot_id)!
        const w = db.warehouses.find((x) => x.id === l.warehouse_id)!
        return { id: l.id, item_id: l.item_id, ...label(l.item_id), lot_number: lot.lot_number, expires_on: lot.expires_on, warehouse: `${w.code} · ${w.name}`,
          quantity: l.quantity, unit_cost: l.unit_cost, total_cost: r2(l.quantity * l.unit_cost), returned: returnedOf(l.id), returns_of: l.returns_of,
          reason: l.reason, recorded_by: c.name(l.recorded_by), recorded_at: l.recorded_at }
      }),
      total: r2(lines.reduce((a, l) => a + r2(l.quantity * l.unit_cost), 0)),
    }
  }
  const surgeryOf = (id: string) => {
    const g = db.surgeries.find((x) => x.id === id && x.site_id === c.site)
    if (!g) throw new StockError(404, 'No encontrado')
    return g
  }
  const writable = (g: DemoSurgery) => {
    if (!g.team.some((m) => m.user_id === c.me)) throw new StockError(403, 'No estás en el equipo de esta cirugía')
    if (g.status === 'in_progress') return
    if (g.status === 'completed' && g.ended_at && Date.now() - new Date(g.ended_at).getTime() <= WINDOW_MS) return
    if (g.status === 'completed') throw conflict('La hoja de gastos ya se cerró', 'Se registra hasta 24 horas después de terminar la cirugía')
    throw conflict('La cirugía no ha entrado a sala')
  }

  if (is('GET', '/v1/surgery-kits')) {
    c.need('patients.read')
    return { status: 200, body: db.kits.filter((k) => k.site_id === c.site).sort((a, b) => a.cups_code.localeCompare(b.cups_code)).map(kitOut) }
  }
  if (is('PUT', '/v1/surgery-kits/:cups')) {
    c.need('inventory.manage')
    const cups = decodeURIComponent(at(2)).trim().toUpperCase()
    const i = await c.body<{ name: string; items: { item_id: string; quantity: number }[] }>()
    const name = (i.name ?? '').split(/\s+/).filter(Boolean).join(' ')
    if (name.length < 3 || name.length > 120) throw bad('Escribe el nombre del carro', 'De 3 a 120 caracteres')
    if (!i.items?.length || i.items.length > 60) throw bad('El carro lleva de 1 a 60 insumos')
    if (new Set(i.items.map((x) => x.item_id)).size !== i.items.length) throw bad('Producto inválido o repetido')
    for (const x of i.items) {
      if (!db.items.some((y) => y.id === x.item_id && y.active)) throw bad('Producto inválido o inactivo')
      if (!validQty(x.quantity)) throw bad('Cantidad inválida')
    }
    if (!c.cups(cups)) throw bad('Procedimiento CUPS desconocido', cups)
    let k = db.kits.find((x) => x.site_id === c.site && x.cups_code === cups)
    if (!k) { k = { id: db.id(), site_id: c.site, cups_code: cups, name, updated_by: c.me, updated_at: '', items: [] }; db.kits.push(k) }
    Object.assign(k, { name, updated_by: c.me, updated_at: new Date().toISOString(), items: i.items.map((x) => ({ item_id: x.item_id, quantity: x.quantity })) })
    c.record('surgery.kit_save', 'surgery_kit', k.id, null)
    return { status: 200, body: kitOut(k) }
  }
  if (is('GET', '/v1/surgeries/:id/supplies')) {
    c.need('patients.read')
    const g = surgeryOf(at(2))
    c.readable(g.patient_id, g.id)
    const w = c.q('warehouse_id') ? surgeryWh(c.q('warehouse_id')).id : null
    return { status: 200, body: sheet(g, w) }
  }
  if (is('POST', '/v1/surgeries/:id/supplies')) {
    c.need('patients.read')
    const i = await c.body<{ warehouse_id: string; lines: { item_id: string; quantity: number; lot_number?: string | null }[] }>()
    if (!i.lines?.length || i.lines.length > 60) throw bad('Registra de 1 a 60 insumos')
    for (const l of i.lines) {
      if (!validQty(l.quantity)) throw bad('Cantidad inválida')
      l.lot_number = (l.lot_number ?? '').trim().toUpperCase() || null
    }
    const g = surgeryOf(at(2))
    writable(g)
    const w = surgeryWh(i.warehouse_id)
    const today = bogotaToday()
    // Se reparte todo antes de mover: la demo no tiene transacciones.
    const plan: { item_id: string; lot_id: string; quantity: number }[] = []
    const taken = new Map<string, number>()
    for (const l of i.lines) {
      const item = db.items.find((x) => x.id === l.item_id && x.active)
      if (!item) throw bad('Producto inválido')
      const lots = db.lots.filter((x) => x.item_id === item.id && x.expires_on > today && (!l.lot_number || x.lot_number === l.lot_number))
        .sort((a, b) => a.expires_on.localeCompare(b.expires_on) || a.lot_number.localeCompare(b.lot_number))
      if (l.lot_number && !lots.length) throw conflict('Ese lote no sirve para esta línea', 'No es de este producto, está vencido o no tiene existencias en esta bodega')
      if (item.controlled && !c.can('pharmacy.controlled')) throw new StockError(403, 'Sin permiso para medicamentos de control especial')
      let left = l.quantity
      for (const lot of lots) {
        const have = (db.balances.get(`${w.id}|${lot.id}`) ?? 0) - (taken.get(lot.id) ?? 0)
        if (have <= 0 || left <= 0) continue
        const take = Math.min(have, left)
        plan.push({ item_id: item.id, lot_id: lot.id, quantity: take })
        taken.set(lot.id, (taken.get(lot.id) ?? 0) + take)
        left -= take
      }
      if (left > 0) throw conflict('No hay existencias suficientes sin vencer', `Faltan ${left}`)
    }
    for (const p of plan) {
      const cost = move(db, c.me, w.id, p.lot_id, 'issue', -p.quantity, 0, 'surgery', g.id, null)
      db.supplies.push({ id: db.id(), surgery_id: g.id, encounter_id: g.encounter_id, patient_id: g.patient_id, warehouse_id: w.id, item_id: p.item_id,
        lot_id: p.lot_id, quantity: p.quantity, unit_cost: cost, returns_of: null, reason: null, recorded_by: c.me, recorded_at: new Date().toISOString() })
    }
    c.record('surgery.supplies', 'surgery', g.id, g.patient_id)
    return { status: 201, body: sheet(g, w.id) }
  }
  if (is('POST', '/v1/surgeries/:id/supplies/returns')) {
    c.need('patients.read')
    const i = await c.body<{ reason: string; lines: { supply_id: string; quantity: number }[] }>()
    const reason = (i.reason ?? '').trim()
    if (reason.length < 10 || reason.length > 500) throw bad('Escribe el motivo de la devolución', 'De 10 a 500 caracteres')
    if (!i.lines?.length) throw bad('Elige qué se devuelve')
    const g = surgeryOf(at(2))
    writable(g)
    const today = bogotaToday()
    const plan = i.lines.map((l) => {
      const s = db.supplies.find((x) => x.id === l.supply_id && x.surgery_id === g.id && x.quantity > 0)
      if (!s || !validQty(l.quantity)) throw bad('Línea inválida', 'No es un consumo de esta cirugía')
      const left = s.quantity - returnedOf(s.id)
      if (l.quantity > left) throw conflict('Es más de lo que salió', `Se pueden devolver ${left}`)
      if (db.lots.find((x) => x.id === s.lot_id)!.expires_on <= today) throw conflict('El lote está vencido', 'Lo vencido no vuelve al inventario: sepáralo para su destrucción')
      return { s, quantity: l.quantity }
    })
    for (const { s, quantity } of plan) {
      move(db, c.me, s.warehouse_id, s.lot_id, 'return', quantity, s.unit_cost, 'surgery', g.id, null)
      db.supplies.push({ ...s, id: db.id(), quantity: -quantity, returns_of: s.id, reason, recorded_by: c.me, recorded_at: new Date().toISOString() })
    }
    c.record('surgery.supplies_return', 'surgery', g.id, g.patient_id)
    return { status: 201, body: sheet(g, null) }
  }
  if (is('GET', '/v1/encounters/:id/surgery-charges')) {
    c.need('billing.manage')
    const e = db.encounters.find((x) => x.id === at(2) && x.site_id === c.site)
    if (!e) throw new StockError(404, 'No encontrado')
    const by = new Map<string, { quantity: number; total_cost: number }>()
    for (const s of db.supplies.filter((x) => x.encounter_id === e.id)) {
      const a = by.get(s.item_id) ?? { quantity: 0, total_cost: 0 }
      a.quantity += s.quantity
      a.total_cost = r2(a.total_cost + r2(s.quantity * s.unit_cost))
      by.set(s.item_id, a)
    }
    return { status: 200, body: [...by.entries()].filter(([, a]) => a.quantity > 0).map(([id, a]) => ({ item_id: id, ...label(id), ...a }))
      .sort((a, b) => a.name.localeCompare(b.name)) }
  }
  return null
}
