// Trazabilidad en la demo, con las reglas del servidor
// (internal/modules/traceability): rastreo de un lote en la sede, pacientes
// que lo recibieron solo para farmacia y con motivo, y consolidado del SISMED.
import { StockError } from './inventory'
import type { PharmacyStore } from './pharmacy'
import type { SuppliesStore } from './supplies'

export type TraceStore = PharmacyStore & SuppliesStore

export interface TraceCtx {
  db: TraceStore; site: string
  is: (method: string, pattern: string) => boolean
  q: (name: string) => string
  body: <T>() => Promise<T>
  need: (permission: string) => void
  record: (action: string, type: string, id: string | null, patient: string | null, reason: string) => void
  patient: (id: string) => { id: string; full_name: string; document_type: string; document_number: string; birth_date: string; sex: string; has_photo: boolean }
}

const r2 = (x: number) => Math.round(x * 100) / 100
const lotRe = /^[A-Z0-9/.-]{1,30}$/
const uuidRe = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i
const bogotaMonth = (iso: string) => new Date(iso).toLocaleDateString('en-CA', { timeZone: 'America/Bogota' }).slice(0, 7)

/** Primer día del trimestre, último día y fecha límite (Circular 21 de 2026). */
export function quarter(year: number, q: number) {
  const m = 3 * (q - 1) + 1
  const from = `${year}-${String(m).padStart(2, '0')}-01`
  const last = new Date(Date.UTC(year, m + 2, 0)).toISOString().slice(0, 10)
  const due = q === 4 ? `${year + 1}-02-15` : `${year}-${['04-30', '07-31', '10-31'][q - 1]}`
  return { from, to: last, due }
}

export async function traceability(c: TraceCtx): Promise<{ status: number; body?: unknown } | null> {
  const { db, is, site } = c
  const siteWh = new Set(db.warehouses.filter((w) => w.site_id === site).map((w) => w.id))

  const find = (itemId: string, lotNumber: string) => {
    const n = lotNumber.trim().toUpperCase()
    if (!uuidRe.test(itemId) || !lotRe.test(n)) throw new StockError(400, 'Indica el producto y el número de lote')
    const lot = db.lots.find((l) => l.item_id === itemId && l.lot_number === n)
    if (!lot) throw new StockError(404, 'No hay un lote con ese número para ese producto')
    return lot
  }
  const uses = (lotId: string) => {
    const out: { patient_id: string; source: string; reference: string; quantity: number; at: string }[] = []
    const byRx = new Map<string, { patient_id: string; reference: string; quantity: number; at: string }>()
    for (const l of db.dispLines.filter((x) => x.lot_id === lotId)) {
      const d = db.dispensations.find((x) => x.id === l.dispensation_id)!
      if (d.site_id !== site) continue
      const back = db.pharmacyReturns.filter((x) => x.line_id === l.id).reduce((a, x) => a + x.quantity, 0)
      const k = `${d.patient_id}|${d.prescription_id}`
      const cur = byRx.get(k) ?? { patient_id: d.patient_id, reference: d.prescription_id, quantity: 0, at: d.dispensed_at }
      cur.quantity += l.quantity - back
      if (d.dispensed_at < cur.at) cur.at = d.dispensed_at
      byRx.set(k, cur)
    }
    for (const v of byRx.values()) if (v.quantity > 0) out.push({ ...v, source: 'dispensation' })
    const bySurgery = new Map<string, { patient_id: string; reference: string; quantity: number; at: string }>()
    for (const s of db.supplies.filter((x) => x.lot_id === lotId && siteWh.has(x.warehouse_id))) {
      const k = `${s.patient_id}|${s.surgery_id}`
      const cur = bySurgery.get(k) ?? { patient_id: s.patient_id, reference: s.surgery_id, quantity: 0, at: s.recorded_at }
      cur.quantity += s.quantity
      if (s.recorded_at < cur.at) cur.at = s.recorded_at
      bySurgery.set(k, cur)
    }
    for (const v of bySurgery.values()) if (v.quantity > 0) out.push({ ...v, source: 'surgery' })
    return out.sort((a, b) => a.at.localeCompare(b.at))
  }

  if (is('GET', '/v1/lot-trace')) {
    c.need('inventory.manage')
    const lot = find(c.q('item_id'), c.q('lot_number'))
    const it = db.items.find((i) => i.id === lot.item_id)!
    let onHand = 0
    for (const w of siteWh) onHand += db.balances.get(`${w}|${lot.id}`) ?? 0
    const u = uses(lot.id)
    return { status: 200, body: {
      lot: { lot_id: lot.id, lot_number: lot.lot_number, expires_on: lot.expires_on, item_id: it.id, code: it.code, name: it.name, cum: it.cum, invima: it.invima, on_hand: onHand },
      movements: db.movements.filter((m) => m.lot_id === lot.id && siteWh.has(m.warehouse_id)).map((m) => {
        const w = db.warehouses.find((x) => x.id === m.warehouse_id)!
        return { warehouse: `${w.code} · ${w.name}`, kind: m.kind, quantity: m.quantity, unit_cost: m.unit_cost, reference_type: m.reference_type, at: m.created_at }
      }),
      patients: new Set(u.map((x) => x.patient_id)).size,
      dispensed: u.reduce((a, x) => a + x.quantity, 0),
    } }
  }

  if (is('POST', '/v1/lot-trace/recipients')) {
    c.need('inventory.manage')
    c.need('pharmacy.dispense')
    const b = await c.body<{ item_id?: string; lot_number?: string; reason?: string }>()
    const lot = find(b.item_id ?? '', b.lot_number ?? '')
    const reason = (b.reason ?? '').trim()
    if (reason.length < 10 || reason.length > 500) throw new StockError(400, 'Escribe el motivo: la alerta sanitaria o el retiro del mercado (10 a 500 caracteres)')
    const u = uses(lot.id)
    for (const id of new Set(u.map((x) => x.patient_id))) c.record('traceability.recipients', 'lot', lot.id, id, reason)
    return { status: 200, body: u.map((x) => ({ patient: c.patient(x.patient_id), source: x.source, reference: x.reference, quantity: x.quantity, at: x.at })) }
  }

  if (is('GET', '/v1/reports/sismed')) {
    c.need('inventory.manage')
    const year = Number(c.q('year')), qn = Number(c.q('quarter'))
    if (!Number.isInteger(year) || year < 2020 || year > 2100 || !Number.isInteger(qn) || qn < 1 || qn > 4) throw new StockError(400, 'Indica el año y el trimestre (1 a 4)')
    const { from, to, due } = quarter(year, qn)
    const today = new Date().toLocaleDateString('en-CA', { timeZone: 'America/Bogota' })
    if (from > today) throw new StockError(400, 'Ese trimestre todavía no empieza')
    type Row = { month: string; item_id: string; code: string; name: string; unit: string; cum: string; invima: string | null
      purchased_units: number; purchase_value: number; min_unit_cost: number | null; max_unit_cost: number | null; dispensed_units: number; dispensed_value: number }
    const rows = new Map<string, Row>()
    for (const m of db.movements) {
      if (!siteWh.has(m.warehouse_id)) continue
      const day = new Date(m.created_at).toLocaleDateString('en-CA', { timeZone: 'America/Bogota' })
      if (day < from || day > to) continue
      const it = db.items.find((i) => i.id === m.item_id)!
      if (!it.cum) continue
      const receipt = m.kind === 'receipt', out = m.reference_type === 'dispensation' || m.reference_type === 'surgery'
      if (!receipt && !out) continue
      const k = `${bogotaMonth(m.created_at)}|${it.id}`
      const r = rows.get(k) ?? { month: bogotaMonth(m.created_at), item_id: it.id, code: it.code, name: it.name, unit: it.unit, cum: it.cum, invima: it.invima,
        purchased_units: 0, purchase_value: 0, min_unit_cost: null, max_unit_cost: null, dispensed_units: 0, dispensed_value: 0 }
      if (receipt) {
        r.purchased_units += m.quantity
        r.purchase_value = r2(r.purchase_value + m.total_cost)
        r.min_unit_cost = r.min_unit_cost === null ? m.unit_cost : Math.min(r.min_unit_cost, m.unit_cost)
        r.max_unit_cost = r.max_unit_cost === null ? m.unit_cost : Math.max(r.max_unit_cost, m.unit_cost)
      } else {
        r.dispensed_units -= m.quantity
        r.dispensed_value = r2(r.dispensed_value - m.total_cost)
      }
      rows.set(k, r)
    }
    const list = [...rows.values()].sort((a, b) => a.month.localeCompare(b.month) || a.name.localeCompare(b.name, 'es'))
    return { status: 200, body: { year, quarter: qn, from, to, due_on: due, rows: list } }
  }
  return null
}
