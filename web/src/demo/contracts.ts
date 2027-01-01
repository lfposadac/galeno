// Contratos con pagadores en la demo, con las reglas del servidor
// (internal/modules/contracts): modalidad, vigencia, tope, manual con ajuste,
// servicios incluidos, precios propios y precio de un CUPS en una fecha.
export const TARIFF_MANUALS = [
  { code: 'ISS-MUESTRA', name: 'Manual tarifario ISS 2001 (valores de muestra)', version: 'muestra' },
  { code: 'SOAT-MUESTRA', name: 'Manual tarifario SOAT (valores de muestra)', version: 'muestra' },
]
// Igual a la migración 0030: SOAT de muestra e ISS al 78 %, al centenar.
const BASE: Record<string, number> = { '890201': 48000, '890301': 62000, '902210': 21000, '903841': 9500, '903895': 10500, '907106': 12800,
  '906249': 38000, '901235': 46000, '898101': 135000, '871121': 52000, '879111': 310000, '881302': 128000, '895100': 41000 }
export const tariff = (manual: string | null, cups: string) => {
  const b = BASE[cups]
  if (!manual || b === undefined) return null
  return manual === 'SOAT-MUESTRA' ? b : Math.round((b * 0.78) / 100) * 100
}

export interface DemoContract {
  id: string; payer_id: string; number: string; modality: 'event' | 'capitation' | 'global_prospective' | 'package'; manual: string | null
  adjustment_pct: number; valid_from: string; valid_to: string; cap_amount: number | null; alert_pct: number; members: number | null
  monthly_rate: number | null; global_amount: number | null; status: 'active' | 'terminated'; terminated_reason: string | null; terminated_at: string | null
  created_by: string; created_at: string; services: { cups_code: string; price: number | null }[]
}
export interface ContractsStore { contracts: DemoContract[]; payers: { id: string; name: string; active: boolean }[]; id: () => string }

export interface ContractsCtx {
  db: ContractsStore; me: string
  is: (method: string, pattern: string) => boolean
  at: (i: number) => string
  q: (name: string) => string
  body: <T>() => Promise<T>
  need: (permission: string) => void
  record: (action: string, type: string, id: string | null) => void
  name: (userId: string) => string
  cups: (code: string) => { description: string } | undefined
  error: (status: number, title: string, detail?: string) => Error
}

const today = () => new Date().toLocaleDateString('en-CA', { timeZone: 'America/Bogota' })
const days = (a: string, b: string) => Math.round((Date.parse(`${a}T00:00:00Z`) - Date.parse(`${b}T00:00:00Z`)) / 86400_000)
const prospective = (m: string) => m === 'capitation' || m === 'global_prospective'
const priceOf = (c: DemoContract, own: number | null, manual: number | null) =>
  prospective(c.modality) ? null : own ?? (manual === null ? null : Math.round(manual * (1 + c.adjustment_pct / 100)))

export async function contracts(c: ContractsCtx): Promise<{ status: number; body?: unknown } | null> {
  const { db, is, at } = c
  const bad = (title: string, detail = '') => c.error(400, title, detail)
  const conflict = (title: string, detail = '') => c.error(409, title, detail)
  const out = (x: DemoContract) => {
    const t = today(), current = x.status === 'active' && t >= x.valid_from && t <= x.valid_to, left = days(x.valid_to, t)
    const rest: Omit<DemoContract, 'services'> & { services?: unknown } = { ...x }
    delete rest.services
    return { ...rest, payer_name: db.payers.find((p) => p.id === x.payer_id)?.name ?? '', created_by: c.name(x.created_by), current,
      expires_in_days: left, expiring: current && left <= 30 }
  }
  const detail = (x: DemoContract) => ({ ...out(x), services: x.services.map((s) => {
    const manual = tariff(x.manual, s.cups_code)
    return { cups_code: s.cups_code, description: c.cups(s.cups_code)?.description ?? '', own_price: s.price, manual_value: manual, price: priceOf(x, s.price, manual) }
  }).sort((a, b) => a.description.localeCompare(b.description, 'es')) })
  const find = (id: string) => {
    const x = db.contracts.find((y) => y.id === id)
    if (!x) throw c.error(404, 'No encontrado')
    return x
  }

  if (is('GET', '/v1/tariff-manuals')) {
    c.need('billing.manage')
    return { status: 200, body: TARIFF_MANUALS }
  }
  if (is('GET', '/v1/contracts')) {
    c.need('billing.manage')
    const payer = c.q('payer_id')
    const list = db.contracts.filter((x) => !payer || x.payer_id === payer).map(out)
      .sort((a, b) => a.status.localeCompare(b.status) || b.valid_to.localeCompare(a.valid_to))
    return { status: 200, body: list }
  }
  if (is('POST', '/v1/contracts')) {
    c.need('billing.manage')
    const i = await c.body<Partial<DemoContract> & { alert_pct?: number | null }>()
    const number = (i.number ?? '').trim().toUpperCase()
    if (!/^[A-Z0-9/.-]{3,30}$/.test(number)) throw bad('Número de contrato inválido', 'Letras, números, / . - (3 a 30)')
    const modality = i.modality
    if (!modality || !['event', 'capitation', 'global_prospective', 'package'].includes(modality)) throw bad('Modalidad de pago inválida')
    const from = i.valid_from ?? '', to = i.valid_to ?? ''
    if (!/^\d{4}-\d{2}-\d{2}$/.test(from) || !/^\d{4}-\d{2}-\d{2}$/.test(to) || to < from) throw bad('Vigencia inválida', 'La fecha final no puede ser anterior a la inicial')
    const adj = i.adjustment_pct ?? 0
    if (adj < -90 || adj > 200) throw bad('Ajuste inválido', 'Entre -90 % y 200 %')
    const manual = i.manual?.trim() || null
    if (manual && !TARIFF_MANUALS.some((m) => m.code === manual)) throw bad('Manual tarifario desconocido', manual)
    const x: DemoContract = { id: db.id(), payer_id: i.payer_id ?? '', number, modality, manual, adjustment_pct: Math.round(adj * 100) / 100,
      valid_from: from, valid_to: to, cap_amount: i.cap_amount ?? null, alert_pct: i.alert_pct ?? 80, members: i.members ?? null,
      monthly_rate: i.monthly_rate ?? null, global_amount: i.global_amount ?? null, status: 'active', terminated_reason: null, terminated_at: null,
      created_by: c.me, created_at: new Date().toISOString(), services: [] }
    if (modality === 'capitation') {
      if (!x.members || !x.monthly_rate) throw bad('La capitación lleva la población y el valor por persona al mes')
      x.global_amount = null
    } else if (modality === 'global_prospective') {
      if (!x.global_amount) throw bad('El pago global prospectivo lleva el valor del periodo')
      x.members = x.monthly_rate = null
    } else {
      if (!manual && adj !== 0) throw bad('El ajuste es sobre un manual tarifario', 'Elige el manual o deja el ajuste en cero y pacta precios propios')
      x.members = x.monthly_rate = x.global_amount = null
    }
    if (!db.payers.some((p) => p.id === x.payer_id && p.active)) throw bad('El pagador no existe o está inactivo')
    if (db.contracts.some((y) => y.payer_id === x.payer_id && y.number === number)) throw conflict('Ya hay un contrato con ese número para el pagador', number)
    db.contracts.push(x)
    c.record('contracts.create', 'contract', x.id)
    return { status: 201, body: out(x) }
  }
  if (is('GET', '/v1/contracts/:id')) {
    c.need('billing.manage')
    return { status: 200, body: detail(find(at(2))) }
  }
  if (is('PUT', '/v1/contracts/:id/services')) {
    c.need('billing.manage')
    const x = find(at(2))
    const i = await c.body<{ services?: { cups_code?: string; price?: number | null }[] }>()
    if (x.status !== 'active') throw conflict('El contrato está terminado')
    const seen = new Set<string>()
    const list = (i.services ?? []).map((s) => {
      const code = (s.cups_code ?? '').trim()
      if (seen.has(code)) throw bad('Servicio repetido', code)
      seen.add(code)
      if (s.price != null && prospective(x.modality)) throw bad('En capitación y pago global los servicios no llevan precio', code)
      if (s.price != null && !(s.price >= 0)) throw bad('Precio inválido', code)
      if (!c.cups(code)) throw bad('Hay códigos CUPS que no existen')
      return { cups_code: code, price: s.price ?? null }
    })
    x.services = list
    c.record('contracts.services', 'contract', x.id)
    return { status: 200, body: detail(x) }
  }
  if (is('POST', '/v1/contracts/:id/terminate')) {
    c.need('billing.manage')
    const x = find(at(2))
    const reason = ((await c.body<{ reason?: string }>()).reason ?? '').trim()
    if (reason.length < 10 || reason.length > 500) throw bad('Escribe por qué se termina (10 a 500 caracteres)')
    if (x.status !== 'active') throw conflict('El contrato ya estaba terminado')
    Object.assign(x, { status: 'terminated', terminated_reason: reason, terminated_at: new Date().toISOString() })
    c.record('contracts.terminate', 'contract', x.id)
    return { status: 200, body: detail(x) }
  }
  if (is('GET', '/v1/contracts/:id/price')) {
    c.need('billing.manage')
    const x = find(at(2))
    const on = c.q('on') || today(), cups = c.q('cups').trim()
    if (x.status !== 'active' || on < x.valid_from || on > x.valid_to) throw conflict('El contrato no está vigente en esa fecha', on)
    const desc = c.cups(cups)
    if (!desc) throw bad('Código CUPS desconocido', cups)
    const svc = x.services.find((s) => s.cups_code === cups)
    if (x.services.length && !svc) throw conflict('El servicio no está incluido en el contrato', cups)
    const manual = tariff(x.manual, cups), price = priceOf(x, svc?.price ?? null, manual)
    const source = prospective(x.modality) ? 'included' : svc?.price != null ? 'own' : price !== null ? 'manual' : null
    if (!source) throw conflict('El servicio no tiene precio en el contrato ni valor en el manual', cups)
    return { status: 200, body: { contract_id: x.id, cups_code: cups, description: desc.description, on, source, manual_value: manual, adjustment_pct: x.adjustment_pct, price } }
  }
  return null
}
