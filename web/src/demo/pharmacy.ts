// Dispensación en la demo, con las reglas del servidor (internal/modules/pharmacy):
// primero el lote que vence antes, pendientes que vencen a las 48 horas de la
// reclamación, control especial con recetario y 15 días, y devoluciones al lote.
import { bogotaToday, move, StockError, type InventoryStore } from './inventory'
import type { DemoPrescription } from './orders'

export interface DemoDispensation {
  id: string; prescription_id: string; patient_id: string; site_id: string; warehouse_id: string; received_by: string
  control_document: string | null; dispensed_by: string; dispensed_at: string
}
export interface DemoDispLine {
  id: string; seq: number; dispensation_id: string; prescription_id: string; line: number; item_id: string | null; lot_id: string | null
  quantity: number; unit_cost: number; pending_after: number
}
export interface DemoReturn { id: string; line_id: string; quantity: number; reason: string; returned_by: string; returned_at: string }
export interface PharmacyStore extends InventoryStore {
  prescriptions: DemoPrescription[]; dispensations: DemoDispensation[]; dispLines: DemoDispLine[]; pharmacyReturns: DemoReturn[]
}

export const PENDING_HOURS = 48
export const CONTROLLED_DAYS = 15
const r2 = (x: number) => Math.round(x * 100) / 100
const whole = (v: unknown, min: number) => typeof v === 'number' && Number.isInteger(v) && v >= min && v <= 9999
const bogotaDay = (iso: string) => new Date(iso).toLocaleDateString('en-CA', { timeZone: 'America/Bogota' })

/** Cuánto hay sin vencer de un medicamento en la bodega y si es de control especial. */
export function available(db: InventoryStore, warehouseId: string, med: string) {
  const today = bogotaToday()
  const items = db.items.filter((i) => i.medication_code === med && i.active)
  let qty = 0
  for (const l of db.lots) if (items.some((i) => i.id === l.item_id) && l.expires_on > today) qty += db.balances.get(`${warehouseId}|${l.id}`) ?? 0
  return { qty, controlled: items.some((i) => i.controlled) }
}

/** Reparte una salida entre lotes: primero el que vence antes, nunca uno vencido. */
export function allocate(db: InventoryStore, warehouseId: string, med: string, qty: number, lotNumber: string | null) {
  const today = bogotaToday()
  const items = db.items.filter((i) => i.medication_code === med && i.active)
  const lots = db.lots.filter((l) => items.some((i) => i.id === l.item_id) && l.expires_on > today && (db.balances.get(`${warehouseId}|${l.id}`) ?? 0) > 0
      && (!lotNumber || l.lot_number === lotNumber))
    .sort((a, b) => a.expires_on.localeCompare(b.expires_on) || a.lot_number.localeCompare(b.lot_number))
  if (lotNumber && !lots.length) throw new StockError(409, 'Ese lote no sirve para esta línea', 'No es de este medicamento, está vencido o no tiene existencias en esta bodega')
  const out: { lot_id: string; item_id: string; quantity: number; controlled: boolean }[] = []
  let left = qty
  for (const l of lots) {
    if (left <= 0) break
    const take = Math.min(db.balances.get(`${warehouseId}|${l.id}`)!, left)
    out.push({ lot_id: l.id, item_id: l.item_id, quantity: take, controlled: items.find((i) => i.id === l.item_id)!.controlled })
    left -= take
  }
  if (left > 0) throw new StockError(409, 'No hay existencias suficientes sin vencer', `Faltan ${left}`)
  return out
}

export interface PharmacyCtx {
  db: PharmacyStore; site: string; me: string
  is: (method: string, pattern: string) => boolean
  at: (i: number) => string
  q: (name: string) => string
  body: <T>() => Promise<T>
  need: (permission: string) => void
  can: (permission: string) => boolean
  record: (action: string, type: string, id: string | null, patient: string | null) => void
  name: (userId: string) => string
  prescriptionOut: (p: DemoPrescription) => unknown
}

export async function pharmacy(c: PharmacyCtx): Promise<{ status: number; body?: unknown } | null> {
  const { db, is, at } = c
  const bad = (title: string, detail = '') => new StockError(400, title, detail)
  const conflict = (title: string, detail = '') => new StockError(409, title, detail)
  const rx = (id: string) => {
    const p = db.prescriptions.find((x) => x.id === id && x.site_id === c.site)
    if (!p) throw new StockError(404, 'No encontrado')
    return p
  }
  const pharmacyWh = (id: string) => {
    const w = db.warehouses.find((x) => x.id === id && x.site_id === c.site)
    if (!w) throw bad('Bodega inválida', 'No es una bodega de esta sede')
    if (w.kind !== 'pharmacy' || !w.active) throw bad('Bodega inválida', 'Se dispensa desde una farmacia activa')
    return w
  }
  const returnedOf = (lineId: string) => db.pharmacyReturns.filter((r) => r.line_id === lineId).reduce((s, r) => s + r.quantity, 0)

  const state = (p: DemoPrescription, warehouseId: string | null) => {
    const now = Date.now()
    const today = bogotaToday()
    const disps = db.dispensations.filter((d) => d.prescription_id === p.id).sort((a, b) => a.dispensed_at.localeCompare(b.dispensed_at))
    const lines = db.dispLines.filter((l) => l.prescription_id === p.id).sort((a, b) => a.line - b.line || a.seq - b.seq)
    const dispensed = new Map<number, number>(), returned = new Map<number, number>(), since = new Map<number, string>()
    for (const l of lines) {
      dispensed.set(l.line, (dispensed.get(l.line) ?? 0) + l.quantity)
      returned.set(l.line, (returned.get(l.line) ?? 0) + returnedOf(l.id))
      const at = disps.find((d) => d.id === l.dispensation_id)!.dispensed_at
      if (l.pending_after > 0 && (!since.has(l.line) || at < since.get(l.line)!)) since.set(l.line, at)
    }
    let complete = true
    return {
      prescription: c.prescriptionOut(p),
      expired: p.valid_until < today,
      lines: p.items.map((it) => {
        const d = dispensed.get(it.line) ?? 0
        const pending = it.total_units - d
        let pending_since: string | null = null, due_at: string | null = null, overdue = false
        if (pending > 0) {
          complete = false
          const s = since.get(it.line)
          if (s) {
            pending_since = s
            due_at = new Date(new Date(s).getTime() + PENDING_HOURS * 3600_000).toISOString()
            overdue = now > new Date(due_at).getTime()
          }
        }
        const av = warehouseId ? available(db, warehouseId, it.medication_code) : null
        return { ...it, dispensed: d, returned: returned.get(it.line) ?? 0, pending, pending_since, due_at, overdue,
          available: av ? av.qty : null, controlled: av ? av.controlled : false }
      }),
      get complete() { return complete },
      dispensations: disps.map((d) => {
        const w = db.warehouses.find((x) => x.id === d.warehouse_id)!
        return { id: d.id, warehouse: `${w.code} · ${w.name}`, received_by: d.received_by, control_document: d.control_document,
          dispensed_by: c.name(d.dispensed_by), dispensed_at: d.dispensed_at,
          lines: lines.filter((l) => l.dispensation_id === d.id).map((l) => {
            const lot = l.lot_id ? db.lots.find((x) => x.id === l.lot_id)! : null
            return { id: l.id, line: l.line, lot_number: lot?.lot_number ?? null, expires_on: lot?.expires_on ?? null, quantity: l.quantity,
              unit_cost: l.unit_cost, total_cost: r2(l.quantity * l.unit_cost), returned: returnedOf(l.id), pending_after: l.pending_after }
          }) }
      }),
    }
  }
  const snapshot = (p: DemoPrescription, w: string | null) => {
    const s = state(p, w)
    return { ...s, complete: s.complete }
  }

  if (is('GET', '/v1/pharmacy/queue')) {
    c.need('pharmacy.dispense')
    const now = Date.now(), today = bogotaToday(), since = new Date(now - 30 * 86400_000).toISOString()
    const rows = db.prescriptions.filter((p) => p.site_id === c.site && !p.cancellation && p.created_at >= since && p.valid_until >= today).map((p) => {
      const s = snapshot(p, null)
      const pending = s.lines.reduce((a, l) => a + l.pending, 0)
      const dues = s.lines.filter((l) => l.pending > 0 && l.due_at).map((l) => l.due_at!).sort()
      const out = c.prescriptionOut(p) as { patient_name: string; patient_document: string }
      return { prescription_id: p.id, patient_name: out.patient_name, patient_document: out.patient_document, prescriber_name: p.prescriber_name,
        created_at: p.created_at, valid_until: p.valid_until, lines: p.items.length, pending_units: pending,
        started: s.dispensations.length > 0, due_at: dues[0] ?? null, overdue: !!dues[0] && now > new Date(dues[0]).getTime() }
    }).filter((r) => r.pending_units > 0)
      .sort((a, b) => (a.due_at ? 0 : 1) - (b.due_at ? 0 : 1) || (a.due_at ?? '').localeCompare(b.due_at ?? '') || a.created_at.localeCompare(b.created_at))
    c.record('pharmacy.queue', 'site', c.site, null)
    return { status: 200, body: rows }
  }
  if (is('GET', '/v1/pharmacy/warehouses')) {
    c.need('pharmacy.dispense')
    return { status: 200, body: db.warehouses.filter((w) => w.site_id === c.site && w.kind === 'pharmacy' && w.active).sort((a, b) => a.code.localeCompare(b.code))
      .map(({ site_id: _s, ...w }) => { void _s; return w }) }
  }
  if (is('GET', '/v1/prescriptions/:id/dispensing')) {
    c.need('pharmacy.dispense')
    const p = rx(at(2))
    const w = c.q('warehouse_id') ? pharmacyWh(c.q('warehouse_id')).id : null
    c.record('pharmacy.read', 'prescription', p.id, p.patient_id)
    return { status: 200, body: snapshot(p, w) }
  }
  if (is('POST', '/v1/prescriptions/:id/dispensations')) {
    c.need('pharmacy.dispense')
    const i = await c.body<{ warehouse_id: string; received_by: string; control_document?: string | null; lines: { line: number; quantity: number; lot_number?: string | null }[] }>()
    const received = (i.received_by ?? '').split(/\s+/).filter(Boolean).join(' ')
    if (received.length < 3 || received.length > 120) throw bad('Escribe quién recibe', 'El paciente o quien reclama por él, de 3 a 120 caracteres')
    const doc = (i.control_document ?? '').trim().toUpperCase() || null
    if (doc && !/^[A-Z0-9/.-]{3,30}$/.test(doc)) throw bad('Número de recetario inválido', 'De 3 a 30 letras, números, puntos, barras o guiones')
    if (!i.lines?.length || i.lines.length > 20) throw bad('Elige qué entregas', 'De 1 a 20 líneas')
    if (new Set(i.lines.map((l) => l.line)).size !== i.lines.length) throw bad('Línea repetida')
    for (const l of i.lines) {
      if (!whole(l.quantity, 0)) throw bad('Cantidad inválida', 'Unidades enteras, de 0 a 9999')
      l.lot_number = (l.lot_number ?? '').trim().toUpperCase() || null
      if (l.lot_number && !/^[A-Z0-9/.-]{1,30}$/.test(l.lot_number)) throw bad('Lote inválido')
    }
    const p = rx(at(2))
    if (p.cancellation) throw conflict('La fórmula está anulada', p.cancellation.reason)
    if (p.valid_until < bogotaToday()) throw conflict('La fórmula venció', `Estuvo vigente hasta el ${p.valid_until}; el paciente necesita una nueva`)
    const w = pharmacyWh(i.warehouse_id)
    // Se calcula todo antes de mover: la demo no tiene transacciones.
    const plan: { line: number; pending: number; allocs: ReturnType<typeof allocate> }[] = []
    let controlled = false
    for (const l of i.lines) {
      const it = p.items.find((x) => x.line === l.line)
      if (!it) throw bad('Línea inválida', `La fórmula no tiene línea ${l.line}`)
      const done = db.dispLines.filter((x) => x.prescription_id === p.id && x.line === l.line).reduce((s, x) => s + x.quantity, 0)
      const pending = it.total_units - done
      if (pending <= 0) throw conflict('Esa línea ya se entregó completa', it.dci)
      if (l.quantity > pending) throw conflict('Es más de lo pendiente', `${it.dci}: quedan ${pending}`)
      if (available(db, w.id, it.medication_code).controlled) controlled = true
      const allocs = l.quantity > 0 ? allocate(db, w.id, it.medication_code, l.quantity, l.lot_number ?? null) : []
      if (allocs.some((a) => a.controlled)) controlled = true
      plan.push({ line: l.line, pending, allocs })
    }
    if (controlled) {
      if (!c.can('pharmacy.controlled')) throw new StockError(403, 'Sin permiso para medicamentos de control especial', 'Los dispensa el químico farmacéutico o el regente con ese permiso')
      if (!doc) throw bad('Falta el número del recetario oficial', 'Un medicamento de control especial se dispensa con el recetario oficial o la fórmula que exige la Resolución 1478 de 2006')
      const issued = new Date(`${bogotaDay(p.created_at)}T12:00:00Z`)
      issued.setUTCDate(issued.getUTCDate() + CONTROLLED_DAYS)
      const limit = issued.toISOString().slice(0, 10)
      if (bogotaToday() > limit) throw conflict('La fórmula de control especial pasó de 15 días', `Se podía dispensar hasta el ${limit}; el paciente necesita una nueva`)
    }
    const id = db.id()
    db.dispensations.push({ id, prescription_id: p.id, patient_id: p.patient_id, site_id: c.site, warehouse_id: w.id, received_by: received,
      control_document: doc, dispensed_by: c.me, dispensed_at: new Date().toISOString() })
    for (const pl of plan) {
      if (!pl.allocs.length) {
        db.dispLines.push({ id: db.id(), seq: db.dispLines.length, dispensation_id: id, prescription_id: p.id, line: pl.line, item_id: null, lot_id: null,
          quantity: 0, unit_cost: 0, pending_after: pl.pending })
        continue
      }
      let left = pl.pending
      for (const a of pl.allocs) {
        const cost = move(db, c.me, w.id, a.lot_id, 'issue', -a.quantity, 0, 'dispensation', id, null)
        left -= a.quantity
        db.dispLines.push({ id: db.id(), seq: db.dispLines.length, dispensation_id: id, prescription_id: p.id, line: pl.line, item_id: a.item_id,
          lot_id: a.lot_id, quantity: a.quantity, unit_cost: cost, pending_after: left })
      }
    }
    c.record('pharmacy.dispense', 'dispensation', id, p.patient_id)
    return { status: 201, body: snapshot(p, w.id) }
  }
  if (is('POST', '/v1/dispensations/:id/returns')) {
    c.need('pharmacy.dispense')
    const i = await c.body<{ reason: string; lines: { line_id: string; quantity: number }[] }>()
    const reason = (i.reason ?? '').trim()
    if (reason.length < 10 || reason.length > 500) throw bad('Escribe el motivo de la devolución', 'De 10 a 500 caracteres')
    if (!i.lines?.length || i.lines.length > 20) throw bad('Elige qué se devuelve', 'De 1 a 20 líneas')
    for (const l of i.lines) if (!whole(l.quantity, 1)) throw bad('Cantidad inválida', 'Unidades enteras, de 1 a 9999')
    const d = db.dispensations.find((x) => x.id === at(2) && x.site_id === c.site)
    if (!d) throw new StockError(404, 'No encontrado')
    const p = rx(d.prescription_id)
    const today = bogotaToday()
    const plan = i.lines.map((l) => {
      const dl = db.dispLines.find((x) => x.id === l.line_id && x.dispensation_id === d.id)
      if (!dl || !dl.lot_id) throw bad('Línea inválida', 'No es una entrega de esta dispensación')
      const left = dl.quantity - returnedOf(dl.id)
      if (l.quantity > left) throw conflict('Es más de lo entregado', `Se pueden devolver ${left}`)
      if (db.lots.find((x) => x.id === dl.lot_id)!.expires_on <= today) throw conflict('El lote está vencido', 'Lo vencido no vuelve al inventario: sepáralo para su destrucción')
      return { dl, quantity: l.quantity }
    })
    for (const { dl, quantity } of plan) {
      move(db, c.me, d.warehouse_id, dl.lot_id!, 'return', quantity, dl.unit_cost, 'dispensation', d.id, null)
      db.pharmacyReturns.push({ id: db.id(), line_id: dl.id, quantity, reason, returned_by: c.me, returned_at: new Date().toISOString() })
    }
    c.record('pharmacy.return', 'dispensation', d.id, p.patient_id)
    return { status: 201, body: snapshot(p, null) }
  }
  if (is('GET', '/v1/warehouses/:id/controlled')) {
    c.need('pharmacy.controlled')
    const w = db.warehouses.find((x) => x.id === at(2) && x.site_id === c.site)
    if (!w) throw new StockError(404, 'No encontrado')
    const from = c.q('from'), to = c.q('to')
    if (!/^\d{4}-\d{2}-\d{2}$/.test(from)) throw bad('Fecha inicial inválida')
    if (!/^\d{4}-\d{2}-\d{2}$/.test(to) || to < from) throw bad('Fecha final inválida', 'El periodo va de la fecha inicial a la final, máximo un año')
    const body = db.movements.filter((m) => m.warehouse_id === w.id && db.items.find((i) => i.id === m.item_id)!.controlled
        && bogotaDay(m.created_at) >= from && bogotaDay(m.created_at) <= to)
      .map((m) => {
        const it = db.items.find((i) => i.id === m.item_id)!
        return { ...m, item_code: it.code, item_name: it.name, lot_number: db.lots.find((l) => l.id === m.lot_id)!.lot_number, created_by: c.name(m.created_by) }
      })
      .sort((a, b) => a.item_code.localeCompare(b.item_code) || a.id - b.id)
    return { status: 200, body }
  }
  return null
}
