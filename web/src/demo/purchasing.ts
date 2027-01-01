// Compras en la demo, con las reglas del servidor (internal/modules/purchasing):
// NIT con dígito de verificación, aprobación por otra persona, recepción al
// inventario, factura que cuadra con lo recibido y cuentas por pagar por edades.
import { bogotaToday, lotFor, move, StockError, type InventoryStore } from './inventory'

export interface DemoSupplier { id: string; nit: string; dv: number; name: string; email: string | null; terms_days: number; active: boolean }
export interface DemoPOLine { line: number; item_id: string; quantity: number; unit_price: number; tax_rate: number }
export interface DemoPO {
  id: string; site_id: string; number: string; supplier_id: string; status: 'draft' | 'approved' | 'partial' | 'received' | 'cancelled'
  notes: string | null; created_by: string; created_at: string; approved_by: string | null; approved_at: string | null; cancel_reason: string | null
  lines: DemoPOLine[]
}
export interface DemoPOReceipt {
  id: string; order_id: string; warehouse_id: string; document: string; received_by: string; received_at: string; invoice_id: string | null
  lines: { line: number; lot_number: string; expires_on: string; quantity: number }[]
}
export interface DemoSupplierInvoice {
  id: string; supplier_id: string; site_id: string; number: string; cufe: string | null; issued_on: string; due_on: string
  subtotal: number; tax: number; recorded_at: string; payments: { id: string; amount: number; paid_on: string; reference: string }[]
}
export interface PurchasingStore extends InventoryStore {
  suppliers: DemoSupplier[]; purchaseOrders: DemoPO[]; poReceipts: DemoPOReceipt[]; supplierInvoices: DemoSupplierInvoice[]
}

export function verificationDigit(nit: string) {
  const w = [3, 7, 13, 17, 19, 23, 29, 37, 41, 43, 47, 53, 59, 67, 71]
  let sum = 0
  for (let i = 0; i < nit.length && i < w.length; i++) sum += Number(nit[nit.length - 1 - i]) * w[i]!
  const r = sum % 11
  return r > 1 ? 11 - r : r
}

const r2 = (x: number) => Math.round(x * 100) / 100
const daysBetween = (a: string, b: string) => Math.round((Date.parse(`${a}T00:00:00Z`) - Date.parse(`${b}T00:00:00Z`)) / 86400_000)
const addDays = (d: string, n: number) => { const x = new Date(`${d}T12:00:00Z`); x.setUTCDate(x.getUTCDate() + n); return x.toISOString().slice(0, 10) }

export interface PurchasingCtx {
  db: PurchasingStore; site: string; me: string
  is: (method: string, pattern: string) => boolean
  at: (i: number) => string
  body: <T>() => Promise<T>
  need: (permission: string) => void
  record: (action: string, type: string, id: string | null) => void
  name: (userId: string) => string
}

export async function purchasing(c: PurchasingCtx): Promise<{ status: number; body?: unknown } | null> {
  const { db, is, at } = c
  const bad = (title: string, detail = '') => new StockError(400, title, detail)
  const conflict = (title: string, detail = '') => new StockError(409, title, detail)
  const notFound = () => new StockError(404, 'No encontrado')
  const supplier = (id: string) => db.suppliers.find((s) => s.id === id)!
  const received = (o: DemoPO, line: number) => db.poReceipts.filter((r) => r.order_id === o.id).flatMap((r) => r.lines).filter((l) => l.line === line)
    .reduce((a, l) => a + l.quantity, 0)
  const lineOut = (o: DemoPO, l: DemoPOLine) => {
    const it = db.items.find((i) => i.id === l.item_id)!
    return { ...l, code: it.code, name: it.name, unit: it.unit, subtotal: r2(l.quantity * l.unit_price), tax: r2(l.quantity * l.unit_price * l.tax_rate / 100),
      received: received(o, l.line) }
  }
  const receiptTotals = (r: DemoPOReceipt) => {
    const o = db.purchaseOrders.find((x) => x.id === r.order_id)!
    let subtotal = 0, tax = 0
    for (const rl of r.lines) {
      const l = o.lines.find((x) => x.line === rl.line)!
      subtotal += r2(rl.quantity * l.unit_price); tax += r2(rl.quantity * l.unit_price * l.tax_rate / 100)
    }
    return { subtotal: r2(subtotal), tax: r2(tax) }
  }
  const orderOut = (o: DemoPO, full: boolean) => {
    const lines = o.lines.map((l) => lineOut(o, l))
    const subtotal = r2(lines.reduce((a, l) => a + l.subtotal, 0)), tax = r2(lines.reduce((a, l) => a + l.tax, 0))
    return { id: o.id, number: o.number, supplier: supplier(o.supplier_id), status: o.status, notes: o.notes, created_by: c.name(o.created_by),
      created_at: o.created_at, approved_by: o.approved_by ? c.name(o.approved_by) : null, approved_at: o.approved_at, cancel_reason: o.cancel_reason,
      subtotal, tax, total: r2(subtotal + tax), lines: full ? lines : [],
      receipts: full ? db.poReceipts.filter((r) => r.order_id === o.id).map((r) => {
        const w = db.warehouses.find((x) => x.id === r.warehouse_id)!
        return { id: r.id, warehouse: `${w.code} · ${w.name}`, document: r.document, received_by: c.name(r.received_by), received_at: r.received_at,
          invoice_id: r.invoice_id, ...receiptTotals(r) }
      }) : [] }
  }
  const invoiceOut = (x: DemoSupplierInvoice) => {
    const total = r2(x.subtotal + x.tax), paid = r2(x.payments.reduce((a, p) => a + p.amount, 0)), balance = r2(total - paid)
    return { id: x.id, supplier: supplier(x.supplier_id), number: x.number, cufe: x.cufe, issued_on: x.issued_on, due_on: x.due_on, subtotal: x.subtotal,
      tax: x.tax, total, paid, balance, days_late: balance > 0 ? Math.max(daysBetween(bogotaToday(), x.due_on), 0) : 0, recorded_at: x.recorded_at, payments: x.payments }
  }
  const order = (id: string) => {
    const o = db.purchaseOrders.find((x) => x.id === id && x.site_id === c.site)
    if (!o) throw notFound()
    return o
  }
  const text = (v: unknown) => (typeof v === 'string' ? v.trim() : '')

  if (is('GET', '/v1/suppliers')) {
    c.need('purchasing.manage')
    return { status: 200, body: [...db.suppliers].sort((a, b) => Number(b.active) - Number(a.active) || a.name.localeCompare(b.name)) }
  }
  if (is('POST', '/v1/suppliers')) {
    c.need('purchasing.manage')
    const i = await c.body<{ nit: string; dv: number; name: string; email?: string | null; terms_days?: number }>()
    const nit = text(i.nit).replaceAll('.', '').replaceAll(' ', ''), name = text(i.name).split(/\s+/).join(' '), terms = i.terms_days ?? 30
    if (!/^[0-9]{5,15}$/.test(nit)) throw bad('NIT inválido', 'De 5 a 15 dígitos, sin el dígito de verificación')
    if (i.dv !== verificationDigit(nit)) throw bad('El dígito de verificación no corresponde al NIT', 'Revisa el RUT del proveedor')
    if (name.length < 3 || name.length > 200) throw bad('Escribe la razón social', 'De 3 a 200 caracteres')
    if (!(terms >= 0 && terms <= 180)) throw bad('Plazo de pago inválido', 'De 0 a 180 días')
    const email = text(i.email) || null
    if (email && !/^[^@\s]+@[^@\s]+\.[^@\s]+$/.test(email)) throw bad('Correo inválido')
    if (db.suppliers.some((s) => s.nit === nit)) throw conflict('Ya hay un proveedor con ese NIT')
    const s: DemoSupplier = { id: db.id(), nit, dv: i.dv, name, email, terms_days: terms, active: true }
    db.suppliers.push(s)
    c.record('purchasing.supplier_create', 'supplier', s.id)
    return { status: 201, body: s }
  }
  if (is('GET', '/v1/purchase-orders')) {
    c.need('purchasing.manage')
    return { status: 200, body: db.purchaseOrders.filter((o) => o.site_id === c.site).sort((a, b) => b.created_at.localeCompare(a.created_at)).map((o) => orderOut(o, false)) }
  }
  if (is('POST', '/v1/purchase-orders')) {
    c.need('purchasing.manage')
    const i = await c.body<{ supplier_id: string; notes?: string | null; lines: { item_id: string; quantity: number; unit_price: number; tax_rate: number }[] }>()
    const s = db.suppliers.find((x) => x.id === i.supplier_id && x.active)
    if (!s) throw bad('Proveedor inválido o inactivo')
    if (!i.lines?.length || i.lines.length > 100) throw bad('La orden lleva de 1 a 100 líneas')
    if (new Set(i.lines.map((l) => l.item_id)).size !== i.lines.length) throw bad('Producto inválido o repetido')
    for (const l of i.lines) {
      if (!db.items.some((x) => x.id === l.item_id && x.active)) throw bad('Producto inválido o inactivo')
      if (!(l.quantity > 0)) throw bad('Cantidad inválida')
      if (!(l.unit_price >= 0)) throw bad('Precio unitario inválido')
      if (![0, 5, 19].includes(l.tax_rate)) throw bad('IVA inválido', '0, 5 o 19 %')
    }
    const year = bogotaToday().slice(0, 4)
    const n = db.purchaseOrders.filter((o) => o.number.startsWith(`OC-${year}-`)).length + 1
    const o: DemoPO = { id: db.id(), site_id: c.site, number: `OC-${year}-${String(n).padStart(5, '0')}`, supplier_id: s.id, status: 'draft',
      notes: text(i.notes) || null, created_by: c.me, created_at: new Date().toISOString(), approved_by: null, approved_at: null, cancel_reason: null,
      lines: i.lines.map((l, k) => ({ line: k + 1, item_id: l.item_id, quantity: l.quantity, unit_price: l.unit_price, tax_rate: l.tax_rate })) }
    db.purchaseOrders.push(o)
    c.record('purchasing.order_create', 'purchase_order', o.id)
    return { status: 201, body: orderOut(o, true) }
  }
  if (is('GET', '/v1/purchase-orders/:id')) {
    c.need('purchasing.manage')
    return { status: 200, body: orderOut(order(at(2)), true) }
  }
  if (is('POST', '/v1/purchase-orders/:id/approve')) {
    c.need('purchasing.manage')
    const o = order(at(2))
    if (o.status !== 'draft') throw conflict('La orden no está en borrador')
    if (o.created_by === c.me) throw new StockError(403, 'No apruebas una orden que elaboraste', 'La aprueba otra persona de compras')
    Object.assign(o, { status: 'approved', approved_by: c.me, approved_at: new Date().toISOString() })
    c.record('purchasing.order_approve', 'purchase_order', o.id)
    return { status: 200, body: orderOut(o, true) }
  }
  if (is('POST', '/v1/purchase-orders/:id/cancel')) {
    c.need('purchasing.manage')
    const reason = text((await c.body<{ reason: string }>()).reason)
    if (reason.length < 10 || reason.length > 500) throw bad('Escribe por qué se anula', 'De 10 a 500 caracteres')
    const o = order(at(2))
    if (o.status !== 'draft' && o.status !== 'approved') throw conflict('La orden ya tiene recepciones o está anulada')
    Object.assign(o, { status: 'cancelled', cancel_reason: reason })
    c.record('purchasing.order_cancel', 'purchase_order', o.id)
    return { status: 200, body: orderOut(o, true) }
  }
  if (is('POST', '/v1/purchase-orders/:id/receipts')) {
    c.need('purchasing.manage')
    const i = await c.body<{ warehouse_id: string; document: string; lines: { line: number; quantity: number; lot_number: string; expires_on: string }[] }>()
    const doc = text(i.document)
    if (doc.length < 3 || doc.length > 60) throw bad('Escribe la remisión o factura que llega con la mercancía', 'De 3 a 60 caracteres')
    if (!i.lines?.length) throw bad('Registra de 1 a 100 líneas')
    const o = order(at(2))
    if (o.status !== 'approved' && o.status !== 'partial') throw conflict('La orden no está aprobada o ya se recibió completa')
    const w = db.warehouses.find((x) => x.id === i.warehouse_id && x.site_id === c.site && x.active)
    if (!w) throw bad('Bodega inválida')
    const today = bogotaToday()
    const taken = new Map<number, number>()
    for (const l of i.lines) {
      l.lot_number = text(l.lot_number).toUpperCase()
      const ol = o.lines.find((x) => x.line === l.line)
      if (!ol) throw bad('Línea inválida', `La orden no tiene línea ${l.line}`)
      if (!/^[A-Z0-9/.-]{1,30}$/.test(l.lot_number)) throw bad('Lote inválido')
      if (!(l.quantity > 0)) throw bad('Cantidad inválida')
      if (!/^\d{4}-\d{2}-\d{2}$/.test(l.expires_on ?? '') || l.expires_on <= today) throw bad(`Ese lote ya está vencido o la fecha es inválida: ${l.lot_number}`)
      taken.set(l.line, (taken.get(l.line) ?? 0) + l.quantity)
      const pending = ol.quantity - received(o, l.line)
      if (taken.get(l.line)! > pending + 1e-9) throw conflict('Es más de lo pendiente', `Quedan ${pending}`)
    }
    for (const l of i.lines) {
      const ol = o.lines.find((x) => x.line === l.line)!
      const lot = lotFor(db, ol.item_id, l.lot_number, l.expires_on)
      move(db, c.me, w.id, lot, 'receipt', l.quantity, Math.round(ol.unit_price * (1 + ol.tax_rate / 100) * 10000) / 10000, 'purchase', o.id, `Entrada ${doc}`)
    }
    db.poReceipts.push({ id: db.id(), order_id: o.id, warehouse_id: w.id, document: doc, received_by: c.me, received_at: new Date().toISOString(),
      invoice_id: null, lines: i.lines.map((l) => ({ line: l.line, lot_number: l.lot_number, expires_on: l.expires_on, quantity: l.quantity })) })
    o.status = o.lines.every((l) => received(o, l.line) >= l.quantity - 1e-9) ? 'received' : 'partial'
    c.record('purchasing.receive', 'purchase_order', o.id)
    return { status: 201, body: orderOut(o, true) }
  }
  if (is('GET', '/v1/supplier-invoices')) {
    c.need('purchasing.manage')
    return { status: 200, body: db.supplierInvoices.filter((x) => x.site_id === c.site).sort((a, b) => a.due_on.localeCompare(b.due_on)).map(invoiceOut) }
  }
  if (is('POST', '/v1/supplier-invoices')) {
    c.need('purchasing.manage')
    const i = await c.body<{ supplier_id: string; receipt_ids: string[]; number: string; cufe?: string | null; issued_on: string; total: number }>()
    const number = text(i.number).toUpperCase()
    if (!/^[A-Z0-9-]{1,30}$/.test(number)) throw bad('Número de factura inválido', 'Letras, números y guiones, hasta 30')
    if (!i.receipt_ids?.length) throw bad('Elige las recepciones que legaliza', 'De 1 a 50')
    if (!(i.total > 0)) throw bad('Total inválido')
    const cufe = text(i.cufe).toLowerCase() || null
    if (cufe && !/^[0-9a-f]{96}$/.test(cufe)) throw bad('CUFE inválido', '96 caracteres hexadecimales')
    if (!/^\d{4}-\d{2}-\d{2}$/.test(i.issued_on ?? '')) throw bad('Fecha de la factura inválida', 'AAAA-MM-DD')
    if (i.issued_on > bogotaToday()) throw bad('La fecha de la factura es futura')
    const s = db.suppliers.find((x) => x.id === i.supplier_id)
    if (!s) throw bad('Proveedor inválido')
    const rs = i.receipt_ids.map((id) => db.poReceipts.find((r) => r.id === id))
    if (rs.some((r) => !r || db.purchaseOrders.find((o) => o.id === r.order_id)?.supplier_id !== s.id
      || db.purchaseOrders.find((o) => o.id === r.order_id)?.site_id !== c.site)) throw bad('Recepción inválida', 'Las recepciones son de este proveedor y de esta sede')
    if (rs.some((r) => r!.invoice_id)) throw conflict('Alguna recepción ya está legalizada')
    const totals = rs.map((r) => receiptTotals(r!))
    const subtotal = r2(totals.reduce((a, t) => a + t.subtotal, 0)), tax = r2(totals.reduce((a, t) => a + t.tax, 0))
    if (Math.abs(r2(subtotal + tax) - i.total) > 0.005) throw conflict('La factura no cuadra con lo recibido',
      `Lo recibido a los precios de la orden suma ${r2(subtotal + tax).toFixed(2)}; la factura dice ${i.total.toFixed(2)}. Pide la nota crédito o débito al proveedor`)
    if (db.supplierInvoices.some((x) => x.supplier_id === s.id && x.number === number)) throw conflict('Esa factura de ese proveedor ya está registrada')
    const x: DemoSupplierInvoice = { id: db.id(), supplier_id: s.id, site_id: c.site, number, cufe, issued_on: i.issued_on, due_on: addDays(i.issued_on, s.terms_days),
      subtotal, tax, recorded_at: new Date().toISOString(), payments: [] }
    db.supplierInvoices.push(x)
    for (const r of rs) r!.invoice_id = x.id
    c.record('purchasing.invoice', 'supplier_invoice', x.id)
    return { status: 201, body: invoiceOut(x) }
  }
  if (is('POST', '/v1/supplier-invoices/:id/payments')) {
    c.need('purchasing.manage')
    const i = await c.body<{ amount: number; paid_on: string; reference: string }>()
    const ref = text(i.reference)
    if (!(i.amount > 0) || Math.abs(i.amount * 100 - Math.round(i.amount * 100)) > 1e-6) throw bad('Valor inválido', 'Mayor que cero, con centavos a lo sumo')
    if (ref.length < 3 || ref.length > 60) throw bad('Escribe la referencia del pago', 'Transferencia, cheque o comprobante de egreso')
    if (!/^\d{4}-\d{2}-\d{2}$/.test(i.paid_on ?? '') || i.paid_on > bogotaToday()) throw bad('Fecha de pago inválida', 'AAAA-MM-DD, no futura')
    const x = db.supplierInvoices.find((y) => y.id === at(2) && y.site_id === c.site)
    if (!x) throw notFound()
    if (i.paid_on < x.issued_on) throw bad('El pago es anterior a la factura')
    const balance = invoiceOut(x).balance
    if (i.amount > balance + 0.005) throw conflict('Es más que el saldo', `El saldo es ${balance.toFixed(2)}`)
    x.payments.push({ id: db.id(), amount: i.amount, paid_on: i.paid_on, reference: ref })
    c.record('purchasing.payment', 'supplier_invoice', x.id)
    return { status: 201, body: invoiceOut(x) }
  }
  if (is('GET', '/v1/payables')) {
    c.need('purchasing.manage')
    const by = new Map<string, { supplier: DemoSupplier; current: number; days_1_30: number; days_31_60: number; days_61_90: number; over_90: number; total: number }>()
    for (const x of db.supplierInvoices.filter((y) => y.site_id === c.site).map(invoiceOut).sort((a, b) => a.due_on.localeCompare(b.due_on))) {
      if (x.balance <= 0) continue
      const a = by.get(x.supplier.id) ?? { supplier: x.supplier, current: 0, days_1_30: 0, days_31_60: 0, days_61_90: 0, over_90: 0, total: 0 }
      const d = x.days_late
      if (d === 0) a.current += x.balance; else if (d <= 30) a.days_1_30 += x.balance; else if (d <= 60) a.days_31_60 += x.balance
      else if (d <= 90) a.days_61_90 += x.balance; else a.over_90 += x.balance
      a.total += x.balance
      by.set(x.supplier.id, a)
    }
    return { status: 200, body: [...by.values()].map((a) => ({ ...a, current: r2(a.current), days_1_30: r2(a.days_1_30), days_31_60: r2(a.days_31_60),
      days_61_90: r2(a.days_61_90), over_90: r2(a.over_90), total: r2(a.total) })) }
  }
  return null
}
