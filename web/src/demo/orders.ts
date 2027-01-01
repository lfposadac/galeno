// Órdenes CUPS y fórmula médica en la demo, con las reglas del servidor
// (internal/modules/records/orders.go): firmadas al crearse, inmutables,
// anulables con motivo solo por quien firmó, y la fórmula con todo lo que pide
// el Decreto 780 de 2016. Los catálogos son muestras, como en la migración.

export const CUPS: [string, string][] = [
  ['890201', 'Consulta de primera vez por medicina general'],
  ['890301', 'Consulta de control o de seguimiento por medicina general'],
  ['902210', 'Hemograma IV automatizado'],
  ['903841', 'Glucosa en suero u otro fluido diferente a orina'],
  ['903895', 'Creatinina en suero u otros fluidos'],
  ['907106', 'Uroanálisis'],
  ['871121', 'Radiografía de tórax (PA o AP y lateral, decúbito lateral, oblicuas o lateral)'],
  ['895100', 'Electrocardiograma de ritmo o de superficie'],
  // De las migraciones 0025 y 0026 (laboratorio e imágenes).
  ['906249', 'Virus de inmunodeficiencia humana 1 y 2, anticuerpos'],
  ['901235', 'Urocultivo con recuento de colonias y antibiograma'],
  ['898101', 'Estudio de patología quirúrgica en biopsia'],
  ['879111', 'Tomografía computada de cráneo simple'],
  ['881302', 'Ecografía de abdomen total'],
  // Procedimientos quirúrgicos de muestra (migración 0021).
  ['470101', 'Apendicectomía por laparotomía'],
  ['472101', 'Apendicectomía por laparoscopia'],
  ['512301', 'Colecistectomía por laparoscopia'],
  ['530101', 'Herniorrafia inguinal unilateral'],
  ['740101', 'Cesárea segmentaria transperitoneal'],
  ['793501', 'Reducción abierta de fractura de fémur con fijación interna'],
]

export const MEDICATIONS: { code: string; dci: string; concentration: string; form: string; upc_funded?: boolean }[] = [
  { code: 'MUESTRA-001', dci: 'Acetaminofén', concentration: '500 mg', form: 'Tableta' },
  { code: 'MUESTRA-002', dci: 'Ibuprofeno', concentration: '400 mg', form: 'Tableta' },
  { code: 'MUESTRA-003', dci: 'Losartán potásico', concentration: '50 mg', form: 'Tableta' },
  { code: 'MUESTRA-004', dci: 'Metformina clorhidrato', concentration: '850 mg', form: 'Tableta' },
  { code: 'MUESTRA-005', dci: 'Amoxicilina', concentration: '500 mg', form: 'Cápsula' },
  { code: 'MUESTRA-006', dci: 'Sales de rehidratación oral', concentration: '27,9 g', form: 'Polvo para solución oral' },
  { code: 'MUESTRA-007', dci: 'Clonazepam', concentration: '2 mg', form: 'Tableta' },
  { code: 'MUESTRA-008', dci: 'Medicamento de muestra no financiado con la UPC', concentration: '100 mg', form: 'Tableta', upc_funded: false },
]

const ROUTES = ['oral', 'sublingual', 'topical', 'inhaled', 'intravenous', 'intramuscular', 'subcutaneous', 'rectal', 'vaginal', 'ophthalmic', 'otic', 'nasal']

export interface Cancellation {
  reason: string
  cancelled_by: string
  cancelled_at: string
}
export interface DemoOrder {
  id: string
  encounter_id: string
  patient_id: string
  author_id: string
  cups_code: string
  quantity: number
  priority: 'routine' | 'urgent'
  diagnosis_code: string
  indication: string
  created_at: string
  cancellation: Cancellation | null
}
export interface DemoItem {
  line: number
  medication_code: string
  medication_version: string
  dci: string
  concentration: string
  form: string
  route: string
  dose: string
  frequency_hours: number
  duration_days: number
  total_units: number
  total_units_words: string
  indications: string | null
  mipres_number?: string | null
  mipres_justification?: string | null
}
export interface DemoPrescription {
  id: string
  encounter_id: string
  patient_id: string
  site_id: string
  author_id: string
  prescriber_name: string
  prescriber_rethus: string
  user_type: string | null
  diagnosis_code: string
  valid_until: string
  notes: string | null
  created_at: string
  items: DemoItem[]
  cancellation: Cancellation | null
}

/** Total de unidades en letras (como unitsInWords en Go). */
export function unitsInWords(n: number): string {
  if (!Number.isInteger(n) || n <= 0 || n > 9999) return ''
  const units = ['', 'uno', 'dos', 'tres', 'cuatro', 'cinco', 'seis', 'siete', 'ocho', 'nueve', 'diez', 'once', 'doce', 'trece', 'catorce',
    'quince', 'dieciséis', 'diecisiete', 'dieciocho', 'diecinueve', 'veinte', 'veintiuno', 'veintidós', 'veintitrés', 'veinticuatro',
    'veinticinco', 'veintiséis', 'veintisiete', 'veintiocho', 'veintinueve']
  const tens = ['', '', '', 'treinta', 'cuarenta', 'cincuenta', 'sesenta', 'setenta', 'ochenta', 'noventa']
  const hundreds = ['', 'ciento', 'doscientos', 'trescientos', 'cuatrocientos', 'quinientos', 'seiscientos', 'setecientos', 'ochocientos', 'novecientos']
  const below100 = (x: number, last: boolean) => {
    let w = x < 30 ? units[x]! : x % 10 === 0 ? tens[x / 10]! : `${tens[Math.floor(x / 10)]} y ${units[x % 10]}`
    if (!last) w = w.endsWith('veintiuno') ? w.replace(/veintiuno$/, 'veintiún') : w.replace(/uno$/, 'un')
    return w
  }
  const below1000 = (x: number) => {
    if (x === 100) return 'cien'
    const h = Math.floor(x / 100), r = x % 100
    if (h === 0) return below100(r, true)
    return r === 0 ? hundreds[h]! : `${hundreds[h]} ${below100(r, true)}`
  }
  const parts: string[] = []
  const th = Math.floor(n / 1000)
  if (th > 0) parts.push(th === 1 ? 'mil' : `${below100(th, false)} mil`)
  if (n % 1000) parts.push(below1000(n % 1000))
  return parts.join(' ')
}

type Out = { status: number; body?: unknown } | undefined

export interface OrdersCtx {
  db: { orders: DemoOrder[]; prescriptions: DemoPrescription[]; rethus: Map<string, string> }
  site: string
  siteName: string
  me: string
  is: (method: string, pattern: string) => boolean
  at: (i: number) => string
  q: (name: string) => string
  body: <T>() => Promise<T>
  need: (permission: string) => void
  /** Atención de la sede, o 404. */
  encounter: (id: string) => { id: string; patient_id: string; status: string; team: { user_id: string }[] }
  /** Relación de cuidado; lanza 403 y registra la negación si no hay. */
  readable: (patientId: string) => void
  record: (action: string, type: string, id: string | null, patient: string | null) => void
  name: (userId: string) => string
  patient: (id: string) => { full_name: string; document_type: string; document_number: string } | undefined
  userType: (patientId: string, day: string) => string | null
  icd10: (code: string) => boolean
  error: (status: number, title: string, detail?: string) => Error
}

const trim = (s: unknown) => (typeof s === 'string' ? s.trim() : '')
const between = (s: string, lo: number, hi: number) => [...s].length >= lo && [...s].length <= hi

export async function orders(c: OrdersCtx): Promise<Out> {
  const { db, is, at, q } = c
  const bad = (title: string, detail = '') => c.error(400, title, detail)
  const now = () => new Date().toISOString()

  const orderOut = (o: DemoOrder) => {
    const [code, description] = CUPS.find(([k]) => k === o.cups_code)!
    const { cups_code: _code, ...rest } = o
    void _code
    return { ...rest, author_name: c.name(o.author_id), procedure: { code, description, version: 'muestra' } }
  }
  const prescriptionOut = (p: DemoPrescription) => {
    const pt = c.patient(p.patient_id)
    return { ...p, items: p.items.map((it) => ({ ...it, mipres_number: it.mipres_number ?? null, mipres_justification: it.mipres_justification ?? null })), patient_name: pt?.full_name ?? '', patient_document: pt ? `${pt.document_type} ${pt.document_number}` : '', site_name: c.siteName }
  }
  const writable = (encounterId: string) => {
    const e = c.encounter(encounterId)
    if (!e.team.some((m) => m.user_id === c.me)) throw c.error(403, 'No estás en el equipo de esta atención', 'Pide a admisiones que te sume al equipo')
    if (e.status !== 'open') throw c.error(409, 'La atención está cerrada')
    return e
  }

  if (is('GET', '/v1/reference/cups')) {
    c.need('clinical.read')
    const term = q('q').toLowerCase()
    if (term.length < 2) return { status: 200, body: [] }
    return { status: 200, body: CUPS.filter(([k, d]) => k.startsWith(term) || d.toLowerCase().includes(term)).map(([code, description]) => ({ code, description, version: 'muestra' })) }
  }
  if (is('GET', '/v1/reference/medications')) {
    c.need('clinical.read')
    const term = q('q').toLowerCase()
    if (term.length === 1) return { status: 200, body: [] }
    return { status: 200, body: MEDICATIONS.filter((m) => m.dci.toLowerCase().normalize('NFD').replace(/\p{M}/gu, '').startsWith(term.normalize('NFD').replace(/\p{M}/gu, '')))
      .map((m) => ({ ...m, upc_funded: m.upc_funded ?? true, version: 'muestra' })) }
  }
  if (is('POST', '/v1/encounters/:id/orders')) {
    c.need('clinical.order')
    const e = writable(at(2))
    const input = await c.body<Record<string, unknown>>()
    const cups = trim(input.cups_code).toUpperCase(), dx = trim(input.diagnosis_code).toUpperCase(), indication = trim(input.indication)
    const quantity = Number(input.quantity), priority = input.priority
    if (!Number.isInteger(quantity) || quantity < 1 || quantity > 99) throw bad('Cantidad inválida', 'Entre 1 y 99')
    if (priority !== 'routine' && priority !== 'urgent') throw bad('Prioridad inválida')
    if (!between(indication, 3, 1000)) throw bad('Escribe la indicación clínica', 'Entre 3 y 1 000 caracteres')
    if (!CUPS.some(([k]) => k === cups)) throw bad('Procedimiento no encontrado', 'Usa un código de la CUPS vigente')
    if (!c.icd10(dx)) throw bad('Diagnóstico no encontrado', 'Usa un código CIE-10')
    const o: DemoOrder = { id: crypto.randomUUID(), encounter_id: e.id, patient_id: e.patient_id, author_id: c.me, cups_code: cups, quantity,
      priority, diagnosis_code: dx, indication, created_at: now(), cancellation: null }
    db.orders.push(o)
    c.record('records.order', 'order', o.id, o.patient_id)
    return { status: 201, body: orderOut(o) }
  }
  if (is('POST', '/v1/encounters/:id/prescriptions')) {
    c.need('clinical.prescribe')
    const e = writable(at(2))
    const input = await c.body<{ diagnosis_code?: string; valid_days?: number; notes?: string | null; items?: Record<string, unknown>[] }>()
    const dx = trim(input.diagnosis_code).toUpperCase(), days = Number(input.valid_days), notes = trim(input.notes) || null
    const items = Array.isArray(input.items) ? input.items : []
    if (!c.icd10(dx)) throw bad('Diagnóstico no encontrado', 'Usa un código CIE-10')
    if (!Number.isInteger(days) || days < 1 || days > 90) throw bad('Vigencia inválida', 'Entre 1 y 90 días')
    if (items.length < 1 || items.length > 20) throw bad('La fórmula lleva entre 1 y 20 medicamentos')
    const rethus = db.rethus.get(c.me)
    if (!rethus) throw c.error(409, 'Falta tu registro profesional (ReTHUS)', 'La fórmula lleva el número de registro de quien la firma; talento humano lo registra')
    const lines = items.map((it, i): DemoItem => {
      const med = MEDICATIONS.find((m) => m.code === trim(it.medication_code).toUpperCase())
      if (!med) throw bad('Medicamento no encontrado', 'Usa un medicamento del listado vigente')
      const route = trim(it.route), dose = trim(it.dose), freq = Number(it.frequency_hours), dur = Number(it.duration_days), total = Number(it.total_units)
      if (!ROUTES.includes(route)) throw bad('Vía de administración inválida')
      if (!between(dose, 1, 60)) throw bad('Escribe la dosis', 'Por ejemplo: 1 tableta')
      if (!Number.isInteger(freq) || freq < 1 || freq > 168) throw bad('Frecuencia inválida', 'Cada 1 a 168 horas')
      if (!Number.isInteger(dur) || dur < 1 || dur > 365) throw bad('Duración inválida', 'Entre 1 y 365 días')
      if (!Number.isInteger(total) || total < 1 || total > 9999) throw bad('Total de unidades inválido', 'Entre 1 y 9 999')
      const mipres = trim(it.mipres_number) || null, why = trim(it.mipres_justification) || null
      if (mipres && !/^[0-9]{20}$/.test(mipres)) throw bad('Número MIPRES inválido', 'Son 20 dígitos')
      if (why && !between(why, 10, 1000)) throw bad('Justificación MIPRES inválida', 'Entre 10 y 1 000 caracteres')
      if (!mipres !== !why) throw bad('MIPRES incompleto', 'Lleva el número de prescripción y la justificación')
      const funded = med.upc_funded ?? true
      if (!funded && !mipres) throw bad('Este medicamento se prescribe en MIPRES', 'No se financia con la UPC: escribe el número de prescripción MIPRES y la justificación')
      if (funded && mipres) throw bad('Este medicamento no va por MIPRES', 'Se financia con la UPC')
      return { line: i + 1, medication_code: med.code, medication_version: 'muestra', dci: med.dci, concentration: med.concentration, form: med.form,
        route, dose, frequency_hours: freq, duration_days: dur, total_units: total, total_units_words: unitsInWords(total), indications: trim(it.indications) || null,
        mipres_number: mipres, mipres_justification: why }
    })
    const today = new Intl.DateTimeFormat('en-CA', { timeZone: 'America/Bogota' }).format(new Date())
    const until = new Date(`${today}T12:00:00Z`)
    until.setUTCDate(until.getUTCDate() + days)
    const p: DemoPrescription = { id: crypto.randomUUID(), encounter_id: e.id, patient_id: e.patient_id, site_id: c.site, author_id: c.me,
      prescriber_name: c.name(c.me), prescriber_rethus: rethus, user_type: c.userType(e.patient_id, today), diagnosis_code: dx,
      valid_until: until.toISOString().slice(0, 10), notes, created_at: now(), items: lines, cancellation: null }
    db.prescriptions.push(p)
    c.record('records.prescription', 'prescription', p.id, p.patient_id)
    return { status: 201, body: prescriptionOut(p) }
  }
  if (is('GET', '/v1/patients/:id/orders')) {
    c.need('clinical.read')
    c.readable(at(2))
    return { status: 200, body: db.orders.filter((o) => o.patient_id === at(2)).sort((a, b) => b.created_at.localeCompare(a.created_at)).map(orderOut) }
  }
  if (is('GET', '/v1/patients/:id/prescriptions')) {
    c.need('clinical.read')
    c.readable(at(2))
    return { status: 200, body: db.prescriptions.filter((p) => p.patient_id === at(2)).sort((a, b) => b.created_at.localeCompare(a.created_at)).map(prescriptionOut) }
  }
  for (const [kind, list, perm] of [['order', db.orders, 'clinical.order'], ['prescription', db.prescriptions, 'clinical.prescribe']] as const) {
    if (is('POST', `/v1/${kind}s/:id/cancel`)) {
      c.need(perm)
      const target = (list as (DemoOrder | DemoPrescription)[]).find((x) => x.id === at(2))
      if (!target) throw c.error(404, 'No encontrado')
      c.encounter(target.encounter_id)
      const reason = trim((await c.body<{ reason?: string }>()).reason)
      if (!between(reason, 10, 500)) throw bad('Escribe el motivo de la anulación', 'Entre 10 y 500 caracteres')
      if (target.author_id !== c.me) throw c.error(403, 'Solo quien la firmó la anula')
      if (target.cancellation) throw c.error(409, 'Ya estaba anulada')
      target.cancellation = { reason, cancelled_by: c.me, cancelled_at: now() }
      c.record(`records.${kind}_cancel`, kind, target.id, target.patient_id)
      return { status: 204 }
    }
  }
  return undefined
}
