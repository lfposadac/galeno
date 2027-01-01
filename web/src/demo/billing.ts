// Cuenta del paciente en la demo, con las reglas del servidor
// (internal/modules/billing): precio del contrato vigente o manual pleno para
// particulares, insumos al costo, anulación con motivo y facturas con la
// cuota moderadora o el copago de la Circular Externa 48 de 2025.
import { tariff, type DemoContract } from './contracts'

export const COST_SHARING = [
  { year: 2026, regime: 'contributory', income_band: 1, moderating_fee: 5000, copay_pct: 11.5, cap_event: 373715, cap_year: 748882, source: 'Circular Externa 48 de 2025' },
  { year: 2026, regime: 'contributory', income_band: 2, moderating_fee: 20100, copay_pct: 17.3, cap_event: 1497644, cap_year: 2995409, source: 'Circular Externa 48 de 2025' },
  { year: 2026, regime: 'contributory', income_band: 3, moderating_fee: 52800, copay_pct: 23, cap_event: 2995409, cap_year: 5990696, source: 'Circular Externa 48 de 2025' },
  { year: 2026, regime: 'subsidized', income_band: 0, moderating_fee: 0, copay_pct: 10, cap_event: 651155, cap_year: 1302309, source: 'Circular Externa 48 de 2025' },
]
export const regimeOf = (userType: string) => (['01', '02', '03'].includes(userType) ? 'contributory' : userType === '04' ? 'subsidized' : null)
export const share = (kind: string, subtotal: number, fee: number, pct: number, capEvent: number, capYearLeft: number) =>
  Math.min(kind === 'moderating_fee' ? fee : kind === 'copay' ? Math.min(Math.round((subtotal * pct) / 100), Math.min(capEvent, Math.max(capYearLeft, 0))) : 0, subtotal)

export interface DemoCharge {
  id: string; seq: number; account_id: string; source: 'service' | 'supply'; cups_code: string | null; item_id: string | null; description: string
  quantity: number; unit_price: number; price_source: string; created_by: string; created_at: string; invoice_id: string | null
  void_reason: string | null; voided_at: string | null
}
export interface DemoInvoice {
  id: string; account_id: string; number: string; kind: 'partial' | 'final'; cost_sharing: string; exemption: string | null
  subtotal: number; patient_share: number; issued_by: string; issued_at: string
}
export interface DemoAccount {
  id: string; encounter_id: string; admission_number: string; patient_id: string; site_id: string; payer_id: string | null; contract_id: string | null
  user_type: string | null; regime: 'contributory' | 'subsidized' | null; income_band: number | null; status: 'open' | 'closed'
  opened_by: string; opened_at: string
}
export interface DemoFiling { invoice_id: string; filing_number: string; filed_on: string; filed_by: string; filed_at: string }
export interface DemoCollection { id: string; invoice_id: string; amount: number; paid_on: string; reference: string; recorded_by: string; recorded_at: string }
export interface BillingStore {
  accounts: DemoAccount[]; charges: DemoCharge[]; invoices: DemoInvoice[]; contracts: DemoContract[]; filings: DemoFiling[]; collections: DemoCollection[]
  encounters: { id: string; admission_number: string; patient_id: string; site_id: string }[]
  affiliations: { patient_id: string; payer_id: string | null; user_type: string; valid_from: string; valid_to: string | null }[]
  payers: { id: string; name: string }[]
  id: () => string
}
export interface BillingCtx {
  db: BillingStore; site: string; me: string
  is: (method: string, pattern: string) => boolean
  at: (i: number) => string
  q: (name: string) => string
  body: <T>() => Promise<T>
  need: (permission: string) => void
  record: (action: string, type: string, id: string | null, patient: string | null) => void
  name: (userId: string) => string
  patientName: (id: string) => string
  cups: (code: string) => { description: string } | undefined
  supplies: (encounterId: string) => { item_id: string; name: string; unit: string; quantity: number; total_cost: number }[]
  error: (status: number, title: string, detail?: string) => Error
}

const today = () => new Date().toLocaleDateString('en-CA', { timeZone: 'America/Bogota' })
const r2 = (x: number) => Math.round(x * 100) / 100

export async function billing(c: BillingCtx): Promise<{ status: number; body?: unknown } | null> {
  const { db, is, at } = c
  const bad = (title: string, detail = '') => c.error(400, title, detail)
  const conflict = (title: string, detail = '') => c.error(409, title, detail)
  const out = (a: DemoAccount) => {
    const ch = db.charges.filter((x) => x.account_id === a.id).sort((x, y) => x.seq - y.seq)
    return {
      ...a, patient_name: c.patientName(a.patient_id), payer_name: a.payer_id ? db.payers.find((p) => p.id === a.payer_id)?.name ?? '' : null,
      contract_number: a.contract_id ? db.contracts.find((x) => x.id === a.contract_id)?.number ?? '' : null, opened_by: c.name(a.opened_by),
      pending: r2(ch.filter((x) => !x.invoice_id && !x.voided_at).reduce((s, x) => s + r2(x.quantity * x.unit_price), 0)),
      charges: ch.map((x) => ({ id: x.id, source: x.source, cups_code: x.cups_code, item_id: x.item_id, description: x.description, quantity: x.quantity,
        unit_price: x.unit_price, total: r2(x.quantity * x.unit_price), price_source: x.price_source, created_by: c.name(x.created_by), created_at: x.created_at,
        invoice_id: x.invoice_id, void_reason: x.void_reason, voided_at: x.voided_at })),
      invoices: db.invoices.filter((i) => i.account_id === a.id).sort((x, y) => x.number.localeCompare(y.number))
        .map((i) => ({ ...i, payer_total: r2(i.subtotal - i.patient_share), issued_by: c.name(i.issued_by) })),
    }
  }
  const find = (id: string) => {
    const a = db.accounts.find((x) => x.id === id && x.site_id === c.site)
    if (!a) throw c.error(404, 'No encontrado')
    return a
  }
  const open = (id: string) => {
    const a = find(id)
    if (a.status !== 'open') throw conflict('La cuenta está cerrada', 'Ya tiene factura final')
    return a
  }
  const addCharge = (a: DemoAccount, x: Omit<DemoCharge, 'id' | 'seq' | 'account_id' | 'created_by' | 'created_at' | 'invoice_id' | 'void_reason' | 'voided_at'>) =>
    db.charges.push({ ...x, id: db.id(), seq: db.charges.length + 1, account_id: a.id, created_by: c.me, created_at: new Date().toISOString(),
      invoice_id: null, void_reason: null, voided_at: null })

  const days = (a: string, b: string) => Math.round((Date.parse(`${a}T00:00:00Z`) - Date.parse(`${b}T00:00:00Z`)) / 86400_000)
  const receivable = (i: DemoInvoice) => {
    const a = db.accounts.find((x) => x.id === i.account_id)!
    const f = db.filings.find((x) => x.invoice_id === i.id)
    const cs = db.collections.filter((x) => x.invoice_id === i.id)
    const payerTotal = r2(i.subtotal - i.patient_share), collected = r2(cs.reduce((t, x) => t + x.amount, 0))
    return { invoice_id: i.id, number: i.number, site_id: a.site_id, payer_id: a.payer_id!, payer_name: db.payers.find((p) => p.id === a.payer_id)?.name ?? '',
      issued_at: i.issued_at, payer_total: payerTotal, collected, balance: r2(payerTotal - collected), filing_number: f?.filing_number ?? null,
      filed_on: f?.filed_on ?? null, age_days: f ? days(today(), f.filed_on) : null, last_paid_on: cs.map((x) => x.paid_on).sort().at(-1) ?? null }
  }
  const receivables = () => db.invoices.filter((i) => db.accounts.find((a) => a.id === i.account_id)?.payer_id && i.subtotal - i.patient_share > 0)
    .sort((x, y) => x.issued_at.localeCompare(y.issued_at)).map(receivable)
  const invoiceOf = (id: string) => {
    const i = db.invoices.find((x) => x.id === id && db.accounts.find((a) => a.id === x.account_id)?.payer_id)
    if (!i || i.subtotal - i.patient_share <= 0) throw c.error(404, 'No encontrado')
    return i
  }
  const dateOk = (d: string | undefined, title: string) => {
    const t = today()
    if (!d || !/^\d{4}-\d{2}-\d{2}$/.test(d) || d > t || days(t, d) > 5 * 366) throw bad(title, 'No puede ser futura ni de hace más de cinco años')
    return d
  }
  if (is('GET', '/v1/receivables')) {
    c.need('receivables.manage')
    const payer = c.q('payer_id'), all = c.q('all') === 'true'
    return { status: 200, body: receivables().filter((x) => (!payer || x.payer_id === payer) && (all || x.balance > 0)) }
  }
  if (is('GET', '/v1/receivables/aging')) {
    c.need('receivables.manage')
    const by = new Map<string, Record<string, number | string>>()
    for (const x of receivables().filter((r) => r.balance > 0)) {
      const a = by.get(x.payer_id) ?? { payer_id: x.payer_id, payer_name: x.payer_name, unfiled: 0, days_0_30: 0, days_31_60: 0, days_61_90: 0, days_91_180: 0, days_181_360: 0, over_360: 0, total: 0 }
      const d = x.age_days
      const k = d === null ? 'unfiled' : d <= 30 ? 'days_0_30' : d <= 60 ? 'days_31_60' : d <= 90 ? 'days_61_90' : d <= 180 ? 'days_91_180' : d <= 360 ? 'days_181_360' : 'over_360'
      a[k] = r2((a[k] as number) + x.balance)
      a.total = r2((a.total as number) + x.balance)
      by.set(x.payer_id, a)
    }
    return { status: 200, body: [...by.values()] }
  }
  if (is('POST', '/v1/receivables/:id/filing')) {
    c.need('receivables.manage')
    const i = invoiceOf(at(2))
    const b = await c.body<{ filing_number?: string; filed_on?: string }>()
    const n = (b.filing_number ?? '').trim()
    if (n.length < 3 || n.length > 40) throw bad('Número de radicado inválido', '3 a 40 caracteres')
    const d = dateOk(b.filed_on, 'Fecha de radicación inválida')
    if (d < new Date(i.issued_at).toLocaleDateString('en-CA', { timeZone: 'America/Bogota' })) throw bad('Fecha de radicación inválida', 'No puede ser anterior a la factura')
    if (db.filings.some((x) => x.invoice_id === i.id)) throw conflict('La factura ya está radicada')
    db.filings.push({ invoice_id: i.id, filing_number: n, filed_on: d, filed_by: c.me, filed_at: new Date().toISOString() })
    c.record('receivables.file', 'invoice', i.id, null)
    return { status: 201, body: receivable(i) }
  }
  if (is('POST', '/v1/receivables/:id/collections')) {
    c.need('receivables.manage')
    const i = invoiceOf(at(2))
    const b = await c.body<{ amount?: number; paid_on?: string; reference?: string }>()
    const amount = r2(b.amount ?? 0), ref = (b.reference ?? '').trim()
    if (!(amount > 0)) throw bad('Valor inválido')
    if (ref.length < 3 || ref.length > 60) throw bad('Referencia del pago inválida', '3 a 60 caracteres')
    const d = dateOk(b.paid_on, 'Fecha de pago inválida')
    const f = db.filings.find((x) => x.invoice_id === i.id)
    if (!f) throw conflict('Radica la factura antes de registrar pagos')
    if (d < f.filed_on) throw bad('Fecha de pago inválida', 'No puede ser anterior a la radicación')
    if (amount > receivable(i).balance) throw conflict('El pago supera el saldo de la factura')
    db.collections.push({ id: db.id(), invoice_id: i.id, amount, paid_on: d, reference: ref, recorded_by: c.me, recorded_at: new Date().toISOString() })
    c.record('receivables.collect', 'invoice', i.id, null)
    return { status: 201, body: receivable(i) }
  }
  if (is('GET', '/v1/cost-sharing')) {
    c.need('billing.manage')
    return { status: 200, body: COST_SHARING }
  }
  if (is('GET', '/v1/accounts')) {
    c.need('billing.manage')
    const all = c.q('all') === 'true'
    return { status: 200, body: db.accounts.filter((a) => a.site_id === c.site && (all || a.status === 'open'))
      .sort((x, y) => y.opened_at.localeCompare(x.opened_at)).map(out) }
  }
  if (is('POST', '/v1/accounts')) {
    c.need('billing.manage')
    const i = await c.body<{ admission_number?: string; income_band?: number | null }>()
    const e = db.encounters.find((x) => x.admission_number === (i.admission_number ?? '').trim() && x.site_id === c.site)
    if (!e) throw c.error(404, 'No encontrado')
    const t = today()
    const aff = db.affiliations.find((x) => x.patient_id === e.patient_id && x.valid_from <= t && (!x.valid_to || x.valid_to >= t))
    const regime = aff ? regimeOf(aff.user_type) : null
    let band = i.income_band ?? null
    if (regime === 'contributory') {
      if (!band || band < 1 || band > 3) throw bad('Indica la banda de ingreso del cotizante', '1: menos de 2 SMLMV, 2: de 2 a 5, 3: más de 5')
    } else band = null
    let contract: string | null = null
    if (aff?.payer_id) {
      const k = db.contracts.filter((x) => x.payer_id === aff.payer_id && x.status === 'active' && x.valid_from <= t && x.valid_to >= t)
        .sort((x, y) => y.valid_from.localeCompare(x.valid_from))[0]
      if (!k) throw conflict('El pagador no tiene un contrato vigente', 'Registra el contrato antes de abrir la cuenta')
      contract = k.id
    }
    if (db.accounts.some((x) => x.encounter_id === e.id)) throw conflict('La atención ya tiene cuenta', e.admission_number)
    const a: DemoAccount = { id: db.id(), encounter_id: e.id, admission_number: e.admission_number, patient_id: e.patient_id, site_id: c.site,
      payer_id: aff?.payer_id ?? null, contract_id: contract, user_type: aff?.user_type ?? null, regime, income_band: band, status: 'open',
      opened_by: c.me, opened_at: new Date().toISOString() }
    db.accounts.push(a)
    c.record('billing.open', 'account', a.id, a.patient_id)
    return { status: 201, body: out(a) }
  }
  if (is('GET', '/v1/accounts/:id')) {
    c.need('billing.manage')
    const a = find(at(2))
    c.record('billing.read', 'account', a.id, a.patient_id)
    return { status: 200, body: out(a) }
  }
  if (is('POST', '/v1/accounts/:id/charges')) {
    c.need('billing.manage')
    const a = open(at(2))
    const i = await c.body<{ cups_code?: string; quantity?: number }>()
    const qty = i.quantity ?? 0, cups = (i.cups_code ?? '').trim()
    if (!Number.isInteger(qty) || qty < 1 || qty > 1000) throw bad('Cantidad inválida', 'Entera, de 1 a 1.000')
    const desc = c.cups(cups)
    if (!desc) throw bad('Código CUPS desconocido', cups)
    const t = today()
    if (!a.contract_id) {
      const v = tariff('SOAT-MUESTRA', cups)
      if (v === null) throw conflict('El servicio no tiene valor en el manual para particulares', cups)
      addCharge(a, { source: 'service', cups_code: cups, item_id: null, description: desc.description, quantity: qty, unit_price: v, price_source: 'private' })
    } else {
      const k = db.contracts.find((x) => x.id === a.contract_id)!
      if (k.status !== 'active' || t < k.valid_from || t > k.valid_to) throw conflict('El contrato no está vigente en esa fecha', t)
      const svc = k.services.find((s) => s.cups_code === cups)
      if (k.services.length && !svc) throw conflict('El servicio no está incluido en el contrato', cups)
      const prosp = k.modality === 'capitation' || k.modality === 'global_prospective'
      const manual = tariff(k.manual, cups)
      const price = prosp ? 0 : svc?.price ?? (manual === null ? null : Math.round(manual * (1 + k.adjustment_pct / 100)))
      if (price === null) throw conflict('El servicio no tiene precio en el contrato ni valor en el manual', cups)
      addCharge(a, { source: 'service', cups_code: cups, item_id: null, description: desc.description, quantity: qty, unit_price: price,
        price_source: prosp ? 'included' : svc?.price != null ? 'own' : 'manual' })
    }
    c.record('billing.charge', 'account', a.id, a.patient_id)
    return { status: 201, body: out(a) }
  }
  if (is('POST', '/v1/accounts/:id/supplies')) {
    c.need('billing.manage')
    const a = open(at(2))
    let added = 0
    for (const s of c.supplies(a.encounter_id)) {
      const already = db.charges.filter((x) => x.account_id === a.id && x.item_id === s.item_id && !x.voided_at).reduce((t, x) => t + x.quantity, 0)
      const qty = s.quantity - already
      if (qty <= 0) continue
      addCharge(a, { source: 'supply', cups_code: null, item_id: s.item_id, description: `${s.name} (${s.unit})`, quantity: qty,
        unit_price: r2(s.total_cost / s.quantity), price_source: 'cost' })
      added++
    }
    if (!added) throw conflict('No hay insumos quirúrgicos nuevos para cargar')
    c.record('billing.charge', 'account', a.id, a.patient_id)
    return { status: 201, body: out(a) }
  }
  if (is('POST', '/v1/charges/:id/void')) {
    c.need('billing.manage')
    const reason = ((await c.body<{ reason?: string }>()).reason ?? '').trim()
    if (reason.length < 10 || reason.length > 500) throw bad('Escribe por qué se anula el cargo (10 a 500 caracteres)')
    const ch = db.charges.find((x) => x.id === at(2))
    if (!ch) throw c.error(404, 'No encontrado')
    const a = open(ch.account_id)
    if (ch.invoice_id || ch.voided_at) throw conflict('El cargo ya está facturado o anulado', 'Lo facturado se corrige con nota crédito')
    Object.assign(ch, { void_reason: reason, voided_at: new Date().toISOString() })
    c.record('billing.void', 'account', a.id, a.patient_id)
    return { status: 200, body: out(a) }
  }
  if (is('POST', '/v1/accounts/:id/invoices')) {
    c.need('billing.manage')
    const a = open(at(2))
    const i = await c.body<{ kind?: string; cost_sharing?: string; exemption?: string | null }>()
    if (i.kind !== 'partial' && i.kind !== 'final') throw bad('Tipo de factura inválido', 'partial o final')
    const pending = db.charges.filter((x) => x.account_id === a.id && !x.invoice_id && !x.voided_at)
    if (!pending.length && i.kind === 'partial') throw conflict('No hay cargos pendientes por facturar')
    const subtotal = r2(pending.reduce((s, x) => s + r2(x.quantity * x.unit_price), 0))
    let kind = i.cost_sharing ?? '', amount = 0, exemption: string | null = null
    if (!a.payer_id) { kind = 'private'; amount = subtotal }
    else if (!a.regime) { kind = 'none'; exemption = 'El tipo de usuario no paga cuota moderadora ni copago' }
    else if (kind === 'none') {
      exemption = (i.exemption ?? '').trim()
      if (exemption.length < 10 || exemption.length > 500) throw bad('Escribe por qué no se cobra (10 a 500 caracteres)', 'Urgencia, evento de interés en salud pública, población exenta…')
    } else if (kind === 'moderating_fee' || kind === 'copay') {
      if (kind === 'moderating_fee' && a.regime === 'subsidized') throw bad('En el régimen subsidiado no se cobra cuota moderadora')
      const year = Number(today().slice(0, 4))
      const row = COST_SHARING.find((r) => r.year === year && r.regime === a.regime && r.income_band === (a.income_band ?? 0))
      if (!row) throw conflict('No están cargados los montos de cuota moderadora y copago del año', String(year))
      const used = db.invoices.filter((x) => x.cost_sharing === 'copay' && x.issued_at.slice(0, 4) === String(year) &&
        db.accounts.find((y) => y.id === x.account_id)?.patient_id === a.patient_id).reduce((s, x) => s + x.patient_share, 0)
      amount = share(kind, subtotal, row.moderating_fee, row.copay_pct, row.cap_event, row.cap_year - used)
    } else throw bad('Indica si se cobra cuota moderadora, copago o nada', 'moderating_fee, copay o none')
    const y = today().slice(0, 4)
    const n = db.invoices.filter((x) => x.number.startsWith(`PF-${y}-`)).length + 1
    const inv: DemoInvoice = { id: db.id(), account_id: a.id, number: `PF-${y}-${String(n).padStart(5, '0')}`, kind: i.kind, cost_sharing: kind,
      exemption, subtotal, patient_share: amount, issued_by: c.me, issued_at: new Date().toISOString() }
    db.invoices.push(inv)
    for (const x of pending) x.invoice_id = inv.id
    if (i.kind === 'final') a.status = 'closed'
    c.record('billing.invoice', 'account', a.id, a.patient_id)
    return { status: 201, body: out(a) }
  }
  return null
}
