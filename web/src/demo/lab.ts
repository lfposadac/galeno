// Laboratorio en la demo, con las reglas del servidor (internal/modules/lab):
// catálogo con rangos por sexo y edad, muestras con accesión, resultados por
// versión con su marca y validación, que exige decir a quién se avisó un crítico.
import type { DemoOrder } from './orders'

type Kind = 'numeric' | 'text'
interface Param { code: string; name: string; unit: string | null; kind: Kind; decimals: number; options: string[] }
interface Test {
  cups_code: string; description: string; area: string; specimen: string; container: string; conditions: string | null
  notifiable: boolean; consent_required: boolean; version: string; report_kind: 'values' | 'culture' | 'pathology'; parameters: Param[]
}
interface Rng { code: string; param: string; sex: 'M' | 'F' | null; min: number; max: number; low: number | null; high: number | null; cl: number | null; ch: number | null }

const P = (code: string, name: string, unit: string | null, kind: Kind, decimals = 0, options: string[] = []): Param => ({ code, name, unit, kind, decimals, options })
// Igual a la migración 0025 (versión «muestra»: no es referencia clínica).
export const LAB_TESTS: Test[] = [
  { cups_code: '902210', description: 'Hemograma IV automatizado', area: 'hematology', specimen: 'Sangre total', container: 'Tubo tapa lila (EDTA)',
    conditions: null, notifiable: false, consent_required: false, version: 'muestra', report_kind: 'values',
    parameters: [P('HGB', 'Hemoglobina', 'g/dL', 'numeric', 1), P('HCT', 'Hematocrito', '%', 'numeric', 1), P('WBC', 'Leucocitos', '10³/µL', 'numeric', 1), P('PLT', 'Plaquetas', '10³/µL', 'numeric')] },
  { cups_code: '903841', description: 'Glucosa en suero u otro fluido diferente a orina', area: 'chemistry', specimen: 'Suero', container: 'Tubo tapa roja o amarilla',
    conditions: 'Ayuno de 8 horas', notifiable: false, consent_required: false, version: 'muestra', report_kind: 'values', parameters: [P('GLU', 'Glucosa', 'mg/dL', 'numeric')] },
  { cups_code: '903895', description: 'Creatinina en suero u otros fluidos', area: 'chemistry', specimen: 'Suero', container: 'Tubo tapa roja o amarilla',
    conditions: null, notifiable: false, consent_required: false, version: 'muestra', report_kind: 'values', parameters: [P('CREA', 'Creatinina', 'mg/dL', 'numeric', 2)] },
  { cups_code: '907106', description: 'Uroanálisis', area: 'urinalysis', specimen: 'Orina', container: 'Frasco estéril', conditions: 'Primera orina de la mañana, chorro medio',
    notifiable: false, consent_required: false, version: 'muestra', report_kind: 'values',
    parameters: [P('COLOR', 'Color', null, 'text', 0, ['Amarillo', 'Ámbar', 'Rojizo', 'Otro']), P('PH', 'pH', null, 'numeric', 1), P('SG', 'Densidad', null, 'numeric', 3),
      P('PRO', 'Proteínas', null, 'text', 0, ['Negativo', 'Trazas', '+', '++', '+++']), P('NIT', 'Nitritos', null, 'text', 0, ['Negativo', 'Positivo'])] },
  { cups_code: '906249', description: 'Virus de inmunodeficiencia humana 1 y 2, anticuerpos', area: 'immunology', specimen: 'Suero', container: 'Tubo tapa roja o amarilla',
    conditions: 'Asesoría antes y después de la prueba', notifiable: true, consent_required: true, version: 'muestra', report_kind: 'values',
    parameters: [P('HIV', 'Anticuerpos VIH 1 y 2', null, 'text', 0, ['No reactivo', 'Reactivo', 'Indeterminado'])] },
  // Migración 0029: plantillas de cultivo y de patología.
  { cups_code: '901235', description: 'Urocultivo con recuento de colonias y antibiograma', area: 'microbiology', specimen: 'Orina', container: 'Frasco estéril',
    conditions: 'Chorro medio, antes de iniciar el antibiótico', notifiable: false, consent_required: false, version: 'muestra', report_kind: 'culture',
    parameters: [P('GROWTH', 'Crecimiento', null, 'text', 0, ['Sin crecimiento', 'Crecimiento'])] },
  { cups_code: '898101', description: 'Estudio de patología quirúrgica en biopsia', area: 'pathology', specimen: 'Tejido', container: 'Frasco con formol al 10 %',
    conditions: 'Rotulado con el sitio anatómico', notifiable: false, consent_required: false, version: 'muestra', report_kind: 'pathology', parameters: [] },
]
export const ANTIBIOTICS = [['AMP', 'Ampicilina'], ['AMC', 'Amoxicilina/ácido clavulánico'], ['CXM', 'Cefuroxima'], ['CRO', 'Ceftriaxona'], ['CIP', 'Ciprofloxacina'],
  ['GEN', 'Gentamicina'], ['NIT', 'Nitrofurantoína'], ['SXT', 'Trimetoprim/sulfametoxazol'], ['MEM', 'Meropenem']].map(([code, name]) => ({ code: code!, name: name!, version: 'muestra' }))
  .sort((a, b) => a.name.localeCompare(b.name, 'es'))

// HL7 v2 (como internal/platform/hl7): escape y lectura mínima.
const hl7Esc = (v: string) => v.replace(/\\/g, '\\E\\').replace(/\|/g, '\\F\\').replace(/\^/g, '\\S\\').replace(/&/g, '\\T\\').replace(/~/g, '\\R\\')
const hl7Unesc = (v: string) => v.replace(/\\F\\/g, '|').replace(/\\S\\/g, '^').replace(/\\T\\/g, '&').replace(/\\R\\/g, '~').replace(/\\E\\/g, '\\')
const hl7Seg = (name: string, ...fields: (string | string[])[]) =>
  [name, ...fields.map((f) => (Array.isArray(f) ? f.map(hl7Esc).join('^').replace(/\^+$/, '') : hl7Esc(f)))].join('|').replace(/\|+$/, '')
const hl7Msh = (...fields: (string | string[])[]) => 'MSH|^~\\&|' + hl7Seg('X', ...fields).slice(2)
const hl7Time = (iso: string) => {
  const d = new Date(new Date(iso).getTime() - 5 * 3600_000).toISOString()
  return `${d.slice(0, 4)}${d.slice(5, 7)}${d.slice(8, 10)}${d.slice(11, 13)}${d.slice(14, 16)}${d.slice(17, 19)}-0500`
}
const hl7Id = () => Array.from(crypto.getRandomValues(new Uint8Array(8)), (b) => b.toString(16).padStart(2, '0')).join('').toUpperCase()
function hl7Parse(raw: string) {
  const lines = raw.replace(/\r\n/g, '\r').replace(/\n/g, '\r').split('\r').map((l) => l.trimEnd()).filter(Boolean)
  if (!lines[0]?.startsWith('MSH|^~\\&|')) return null
  return lines.map((l) => {
    const f = l.split('|')
    if (f[0] === 'MSH') f.splice(1, 0, '|')
    return { name: f[0]!, comp: (n: number, c: number) => hl7Unesc(((f[n] ?? '').split('~')[0] ?? '').split('^')[c - 1] ?? '') }
  })
}
const ADULT = 6570, MAX = 54750
const RANGES: Rng[] = [
  { code: '902210', param: 'HGB', sex: 'M', min: ADULT, max: MAX, low: 13.5, high: 17.5, cl: 7, ch: 20 },
  { code: '902210', param: 'HGB', sex: 'F', min: ADULT, max: MAX, low: 12.0, high: 15.5, cl: 7, ch: 20 },
  { code: '902210', param: 'HGB', sex: null, min: 365, max: ADULT - 1, low: 11.5, high: 15.5, cl: 7, ch: 20 },
  { code: '902210', param: 'HCT', sex: 'M', min: ADULT, max: MAX, low: 41, high: 53, cl: null, ch: null },
  { code: '902210', param: 'HCT', sex: 'F', min: ADULT, max: MAX, low: 36, high: 46, cl: null, ch: null },
  { code: '902210', param: 'WBC', sex: null, min: ADULT, max: MAX, low: 4.5, high: 11.0, cl: 2, ch: 30 },
  { code: '902210', param: 'PLT', sex: null, min: 0, max: MAX, low: 150, high: 450, cl: 50, ch: 1000 },
  { code: '903841', param: 'GLU', sex: null, min: ADULT, max: MAX, low: 70, high: 99, cl: 50, ch: 400 },
  { code: '903895', param: 'CREA', sex: 'M', min: ADULT, max: MAX, low: 0.7, high: 1.3, cl: null, ch: 10 },
  { code: '903895', param: 'CREA', sex: 'F', min: ADULT, max: MAX, low: 0.6, high: 1.1, cl: null, ch: 10 },
  { code: '907106', param: 'PH', sex: null, min: 0, max: MAX, low: 5.0, high: 8.0, cl: null, ch: null },
  { code: '907106', param: 'SG', sex: null, min: 0, max: MAX, low: 1.005, high: 1.03, cl: null, ch: null },
]

export interface DemoSample {
  id: string; order_id: string; patient_id: string; encounter_id: string; site_id: string; cups_code: string; accession: string
  specimen: string; container: string; consent_by: string | null; collected_by: string; collected_at: string
  status: 'received' | 'rejected' | 'preliminary' | 'validated'; rejected_reason: string | null; rejected_at: string | null
}
export interface DemoValue {
  parameter: string; numeric_value: number | null; text_value: string | null; unit: string | null; low: number | null; high: number | null
  flag: 'LL' | 'L' | 'N' | 'H' | 'HH' | null; range_version: string | null
}
export interface DemoResult {
  id: string; sample_id: string; version: number; entered_by: string; entered_at: string; comment: string | null; correction_reason: string | null
  validated_by: string | null; validated_at: string | null; critical_notified_to: string | null; values: DemoValue[]
  isolates?: { position: number; organism: string; count: string; susceptibilities: { antibiotic: string; mic: number | null; interpretation: 'S' | 'I' | 'R' }[] }[]
  narrative?: { macroscopic: string; microscopic: string; diagnosis: string } | null
}
export interface LabStore {
  orders: DemoOrder[]; samples: DemoSample[]; labResults: DemoResult[]
  encounters: { id: string; site_id: string }[]; id: () => string
}

export interface LabCtx {
  db: LabStore; site: string; me: string
  is: (method: string, pattern: string) => boolean
  at: (i: number) => string
  q: (name: string) => string
  body: <T>() => Promise<T>
  need: (permission: string) => void
  care: (patientId: string) => 'care_team' | 'emergency_access' | null
  record: (action: string, type: string, id: string | null, patient: string | null) => void
  name: (userId: string) => string
  patient: (id: string) => { full_name: string; document_type: string; document_number: string; birth_date: string; sex: string }
  error: (status: number, title: string, detail?: string) => Error
}

const bogotaDay = (iso: string) => new Date(iso).toLocaleDateString('en-CA', { timeZone: 'America/Bogota' })
const ageDays = (birth: string, at: string) => Math.floor((Date.parse(`${bogotaDay(at)}T00:00:00Z`) - Date.parse(`${birth}T00:00:00Z`)) / 86400_000)

function rangesFor(code: string, sex: string, age: number) {
  const out = new Map<string, Rng>()
  for (const r of RANGES.filter((x) => x.code === code && (x.sex === null || x.sex === sex) && age >= x.min && age <= x.max)
    .sort((a, b) => (a.sex ? 0 : 1) - (b.sex ? 0 : 1))) if (!out.has(r.param)) out.set(r.param, r)
  return out
}

export function labFlag(v: number, r: Rng | undefined): DemoValue['flag'] {
  if (!r || (r.low === null && r.high === null)) return null
  if (r.cl !== null && v <= r.cl) return 'LL'
  if (r.ch !== null && v >= r.ch) return 'HH'
  if (r.low !== null && v < r.low) return 'L'
  if (r.high !== null && v > r.high) return 'H'
  return 'N'
}

/** Arma los valores de un resultado con sus marcas (como Enter en Go). */
export function buildValues(test: Test, sex: string, age: number, given: Record<string, string>, bad: (t: string, d?: string) => Error): DemoValue[] {
  const ranges = rangesFor(test.cups_code, sex, age)
  const keys = new Set(Object.keys(given))
  const values = test.parameters.map((p) => {
    const raw = (given[p.code] ?? '').trim()
    keys.delete(p.code)
    if (!raw) throw bad('Falta un valor', p.name)
    if (p.kind === 'numeric') {
      let v = Number(raw.replace(',', '.'))
      if (!Number.isFinite(v) || Math.abs(v) >= 1e10 || !/^-?[0-9]+([.,][0-9]+)?$/.test(raw)) throw bad('Valor inválido', p.name)
      const scale = 10 ** p.decimals
      v = Math.round(v * scale) / scale
      const r = ranges.get(p.code)
      return { parameter: p.code, numeric_value: v, text_value: null, unit: p.unit, low: r?.low ?? null, high: r?.high ?? null,
        flag: labFlag(v, r), range_version: r ? 'muestra' : null }
    }
    let text = raw
    if (p.options.length) {
      const m = p.options.find((o) => o.toLowerCase() === raw.toLowerCase())
      if (!m) throw bad('Valor inválido', `${p.name}: ${p.options.join(', ')}`)
      text = m
    }
    return { parameter: p.code, numeric_value: null, text_value: text, unit: p.unit, low: null, high: null, flag: null, range_version: null }
  })
  for (const k of keys) throw bad('Parámetro desconocido', k)
  return values
}

export async function lab(c: LabCtx): Promise<{ status: number; body?: unknown; text?: string } | null> {
  const { db, is, at } = c
  const bad = (title: string, detail = '') => c.error(400, title, detail)
  const conflict = (title: string, detail = '') => c.error(409, title, detail)
  const notFound = () => c.error(404, 'No encontrado')
  const test = (code: string) => LAB_TESTS.find((t) => t.cups_code === code)
  const siteOf = (o: DemoOrder) => db.encounters.find((e) => e.id === o.encounter_id)?.site_id
  const text = (v: unknown, lo: number, hi: number) => {
    const s = typeof v === 'string' ? v.split(/\s+/).filter(Boolean).join(' ') : ''
    if (!s) return null
    if (s.length < lo || s.length > hi) throw bad('Texto inválido', `De ${lo} a ${hi} caracteres`)
    return s
  }
  const resultsOut = (sampleId: string, t: Test) => db.labResults.filter((r) => r.sample_id === sampleId).sort((a, b) => b.version - a.version).map((r) => ({
    id: r.id, version: r.version, entered_by: c.name(r.entered_by), entered_at: r.entered_at, comment: r.comment, correction_reason: r.correction_reason,
    validated_by: r.validated_by ? c.name(r.validated_by) : null, validated_at: r.validated_at, critical_notified_to: r.critical_notified_to,
    critical: r.values.some((v) => v.flag === 'LL' || v.flag === 'HH'),
    values: r.values.map((v) => ({ ...v, name: t.parameters.find((p) => p.code === v.parameter)?.name ?? '' })),
    isolates: (r.isolates ?? []).map((i) => ({ ...i, susceptibilities: i.susceptibilities.map((x) => ({ ...x, name: ANTIBIOTICS.find((a) => a.code === x.antibiotic)!.name }))
      .sort((a, b) => a.name.localeCompare(b.name, 'es')) })),
    narrative: r.narrative ?? null,
  }))
  const sampleOut = (s: DemoSample) => {
    const o = db.orders.find((x) => x.id === s.order_id)!
    const pt = c.patient(s.patient_id)
    const t = test(s.cups_code)!
    const age = ageDays(pt.birth_date, s.collected_at)
    const ranges = rangesFor(t.cups_code, pt.sex, age)
    return {
      id: s.id, order_id: s.order_id, encounter_id: s.encounter_id, patient_id: s.patient_id, patient_name: pt.full_name,
      patient_document: `${pt.document_type} ${pt.document_number}`, patient_sex: pt.sex, patient_age_days: age, accession: s.accession,
      status: s.status, consent_by: s.consent_by, collected_by: c.name(s.collected_by), collected_at: s.collected_at,
      rejected_reason: s.rejected_reason, rejected_at: s.rejected_at, priority: o.priority, ordered_by: c.name(o.author_id), indication: o.indication,
      test: { ...t, parameters: t.parameters.map((p) => {
        const r = ranges.get(p.code)
        return { ...p, ...(r ? { range: { low: r.low, high: r.high, critical_low: r.cl, critical_high: r.ch, version: 'muestra' } } : {}) }
      }) },
      results: resultsOut(s.id, t),
    }
  }
  const sampleAt = (id: string) => {
    const s = db.samples.find((x) => x.id === id && x.site_id === c.site)
    if (!s) throw notFound()
    return s
  }

  if (is('GET', '/v1/lab/catalog')) {
    c.need('patients.read')
    return { status: 200, body: LAB_TESTS }
  }
  if (is('GET', '/v1/lab/worklist')) {
    c.need('lab.results')
    const since = new Date(Date.now() - 14 * 86400_000).toISOString()
    const pending = c.q('all') !== 'true'
    const rank = (w: { priority: string; sample: unknown }) => (w.priority === 'urgent' ? 0 : 2) + (w.sample ? 1 : 0)
    const rows = db.orders.filter((o) => siteOf(o) === c.site && !o.cancellation && o.created_at >= since && test(o.cups_code)).map((o) => {
      const t = test(o.cups_code)!
      const s = db.samples.find((x) => x.order_id === o.id && x.status !== 'rejected')
      const pt = c.patient(o.patient_id)
      return { order_id: o.id, patient_id: o.patient_id, patient_name: pt.full_name, patient_document: `${pt.document_type} ${pt.document_number}`,
        cups_code: t.cups_code, description: t.description, area: t.area, specimen: t.specimen, container: t.container,
        consent_required: t.consent_required, priority: o.priority, ordered_by: c.name(o.author_id), ordered_at: o.created_at,
        sample: s ? { id: s.id, accession: s.accession, status: s.status, collected_at: s.collected_at } : null }
    }).filter((w) => !pending || w.sample?.status !== 'validated')
      .sort((a, b) => rank(a) - rank(b) || a.ordered_at.localeCompare(b.ordered_at))
    c.record('lab.worklist', 'site', c.site, null)
    return { status: 200, body: rows }
  }
  if (is('POST', '/v1/orders/:id/samples')) {
    c.need('lab.results')
    const i = await c.body<{ consent_by?: string | null }>()
    let consent = text(i.consent_by, 3, 120)
    const o = db.orders.find((x) => x.id === at(2) && siteOf(x) === c.site)
    if (!o) throw notFound()
    if (o.cancellation) throw conflict('La orden está anulada', o.cancellation.reason)
    const t = test(o.cups_code)
    if (!t) throw bad('No es un examen de laboratorio', o.cups_code)
    if (t.consent_required && !consent) throw bad('Falta el consentimiento informado', 'Este examen exige asesoría y el consentimiento firmado de la persona')
    if (!t.consent_required) consent = null
    if (db.samples.some((x) => x.order_id === o.id && x.status !== 'rejected')) throw conflict('La orden ya tiene una muestra', 'Si la muestra no sirve, recházala con el motivo y toma otra')
    const now = new Date()
    const day = now.toLocaleDateString('en-CA', { timeZone: 'America/Bogota' }).slice(2).replaceAll('-', '')
    const n = db.samples.filter((x) => x.accession.startsWith(`L${day}-`)).length + 1
    const s: DemoSample = { id: db.id(), order_id: o.id, patient_id: o.patient_id, encounter_id: o.encounter_id, site_id: c.site, cups_code: t.cups_code,
      accession: `L${day}-${String(n).padStart(4, '0')}`, specimen: t.specimen, container: t.container, consent_by: consent, collected_by: c.me,
      collected_at: now.toISOString(), status: 'received', rejected_reason: null, rejected_at: null }
    db.samples.push(s)
    c.record('lab.collect', 'lab_sample', s.id, s.patient_id)
    return { status: 201, body: sampleOut(s) }
  }
  if (is('GET', '/v1/samples/:id')) {
    c.need('lab.results')
    const s = sampleAt(at(2))
    c.record('lab.read', 'lab_sample', s.id, s.patient_id)
    return { status: 200, body: sampleOut(s) }
  }
  if (is('POST', '/v1/samples/:id/reject')) {
    c.need('lab.results')
    const i = await c.body<{ reason: string }>()
    const reason = (i.reason ?? '').trim()
    if (reason.length < 10 || reason.length > 500) throw bad('Escribe por qué se rechaza', 'De 10 a 500 caracteres')
    const s = sampleAt(at(2))
    if (s.status !== 'received') throw conflict('La muestra ya tiene resultado', 'Un resultado se corrige con una versión nueva')
    Object.assign(s, { status: 'rejected', rejected_reason: reason, rejected_at: new Date().toISOString() })
    c.record('lab.reject', 'lab_sample', s.id, s.patient_id)
    return { status: 200, body: sampleOut(s) }
  }
  type EnterBody = { values: { parameter: string; value: string }[]; comment?: string | null; correction_reason?: string | null
    isolates?: { organism?: string; count?: string; susceptibilities?: { antibiotic?: string; mic?: number | null; interpretation?: string }[] }[]
    narrative?: { macroscopic?: string; microscopic?: string; diagnosis?: string } | null }
  const enter = (s: DemoSample, i: EnterBody) => {
    const comment = text(i.comment, 1, 1000)
    let reason = text(i.correction_reason, 10, 500)
    if (s.status === 'rejected') throw conflict('La muestra fue rechazada', 'Toma otra muestra')
    const version = db.labResults.filter((r) => r.sample_id === s.id).length + 1
    if (version > 1 && !reason) throw bad('Escribe por qué cambia el resultado', 'Ya hay un resultado: la versión nueva explica qué corrige')
    if (version === 1) reason = null
    const pt = c.patient(s.patient_id)
    const given: Record<string, string> = {}
    for (const v of i.values ?? []) given[(v.parameter ?? '').trim().toUpperCase()] = v.value ?? ''
    const tst = test(s.cups_code)!
    const values = buildValues(tst, pt.sex, ageDays(pt.birth_date, s.collected_at), given, bad)
    const isolates: NonNullable<DemoResult['isolates']> = []
    let narrative: DemoResult['narrative'] = null
    if (tst.report_kind === 'culture') {
      if (i.narrative) throw bad('Un cultivo no lleva descripción de patología')
      if (values[0]?.text_value === 'Sin crecimiento') {
        if ((i.isolates ?? []).length) throw bad('Sin crecimiento no lleva aislamientos')
      } else {
        if (!i.isolates?.length || i.isolates.length > 5) throw bad('Indica de uno a cinco microorganismos aislados')
        i.isolates.forEach((iso, n) => {
          const organism = (iso.organism ?? '').trim(), count = (iso.count ?? '').trim()
          if (organism.length < 3 || organism.length > 120 || !count || count.length > 40) throw bad('Cada aislamiento lleva el microorganismo y el recuento')
          const seen = new Set<string>()
          const sus = (iso.susceptibilities ?? []).map((x) => {
            const code = (x.antibiotic ?? '').trim().toUpperCase(), interp = (x.interpretation ?? '').trim().toUpperCase()
            if (seen.has(code)) throw bad('Antibiótico repetido en el antibiograma', code)
            seen.add(code)
            if (interp !== 'S' && interp !== 'I' && interp !== 'R') throw bad('La interpretación es S, I o R', code)
            if (x.mic != null && (!(x.mic > 0) || x.mic >= 1e6)) throw bad('CIM inválida', code)
            if (!ANTIBIOTICS.some((a) => a.code === code)) throw bad('Antibiótico desconocido', code)
            return { antibiotic: code, mic: x.mic ?? null, interpretation: interp as 'S' | 'I' | 'R' }
          })
          isolates.push({ position: n + 1, organism, count, susceptibilities: sus })
        })
      }
    } else if (tst.report_kind === 'pathology') {
      if ((i.isolates ?? []).length) throw bad('Una patología no lleva aislamientos')
      const n = i.narrative
      const sec = [n?.macroscopic, n?.microscopic, n?.diagnosis].map((x) => (x ?? '').trim())
      if (sec.some((x) => x.length < 3 || x.length > 4000)) throw bad('Escribe la descripción macroscópica, la microscópica y el diagnóstico')
      narrative = { macroscopic: sec[0]!, microscopic: sec[1]!, diagnosis: sec[2]! }
    } else if ((i.isolates ?? []).length || i.narrative) {
      throw bad('Este examen se reporta con sus parámetros')
    }
    db.labResults.push({ id: db.id(), sample_id: s.id, version, entered_by: c.me, entered_at: new Date().toISOString(), comment, correction_reason: reason,
      validated_by: null, validated_at: null, critical_notified_to: null, values, isolates, narrative })
    s.status = 'preliminary'
    c.record('lab.result', 'lab_sample', s.id, s.patient_id)
    return sampleOut(s)
  }
  if (is('POST', '/v1/samples/:id/results')) {
    c.need('lab.results')
    return { status: 201, body: enter(sampleAt(at(2)), await c.body<EnterBody>()) }
  }
  if (is('GET', '/v1/lab/antibiotics')) {
    c.need('lab.results')
    return { status: 200, body: ANTIBIOTICS }
  }
  if (is('GET', '/v1/samples/:id/hl7')) {
    c.need('lab.results')
    const s = sampleAt(at(2))
    if (s.status === 'rejected') throw conflict('La muestra fue rechazada')
    const o = db.orders.find((x) => x.id === s.order_id)!
    const pt = c.patient(s.patient_id), tst = test(s.cups_code)!
    const msg = [
      hl7Msh('GALENO', c.site, 'LIS', 'LAB', hl7Time(new Date().toISOString()), '', ['ORM', 'O01', 'ORM_O01'], hl7Id(), 'P', '2.5.1'),
      hl7Seg('PID', '1', '', [pt.document_number, '', '', '', pt.document_type], '', [pt.full_name], '', pt.birth_date.replace(/-/g, ''), pt.sex),
      hl7Seg('ORC', 'NW', s.order_id, s.accession),
      hl7Seg('OBR', '1', s.order_id, s.accession, [tst.cups_code, tst.description, 'CUPS'], o.priority === 'urgent' ? 'S' : 'R', '', hl7Time(s.collected_at)),
    ].join('\r') + '\r'
    c.record('lab.send_order', 'lab_sample', s.id, s.patient_id)
    return { status: 200, text: msg }
  }
  if (is('POST', '/v1/lab/hl7')) {
    c.need('lab.results')
    const b = await c.body<{ message?: string }>()
    const segs = hl7Parse(b.message ?? '')
    if (!segs) throw bad('Mensaje HL7 inválido')
    const msh = segs[0]!
    const type = `${msh.comp(9, 1)}^${msh.comp(9, 2)}`
    if (type !== 'ORU^R01') throw bad('Se espera un ORU^R01', type)
    const obr = segs.filter((x) => x.name === 'OBR')
    if (obr.length !== 1) throw bad('El mensaje debe traer un solo OBR')
    const s = db.samples.find((x) => x.accession === obr[0]!.comp(3, 1) && x.site_id === c.site)
    if (!s) throw c.error(404, 'No hay una muestra con esa accesión en la sede', obr[0]!.comp(3, 1))
    const tst = test(s.cups_code)!
    if (tst.report_kind !== 'values') throw bad('Este examen se reporta en la consola', 'Cultivos y patología no entran por HL7')
    const code = obr[0]!.comp(4, 1)
    if (code && code !== tst.cups_code) throw conflict('El examen del mensaje no es el de la muestra', code)
    let correction = false
    const values = segs.filter((x) => x.name === 'OBX').map((x) => {
      const st = x.comp(11, 1)
      if (st === 'C') correction = true
      else if (st !== 'F' && st !== '') throw bad('Solo se reciben resultados finales (F) o corregidos (C)', st)
      return { parameter: x.comp(3, 1), value: x.comp(5, 1) }
    })
    if (!values.length) throw bad('El mensaje no trae OBX')
    const body: EnterBody = { values }
    if (db.labResults.some((r) => r.sample_id === s.id)) {
      if (!correction) throw conflict('La muestra ya tiene resultado', 'El LIS debe enviar la corrección con OBX-11 = C')
      body.correction_reason = `Corrección enviada por el LIS (mensaje ${msh.comp(10, 1)})`
    }
    const nte = segs.find((x) => x.name === 'NTE')?.comp(3, 1).trim()
    if (nte) body.comment = nte
    const out = enter(s, body)
    const ack = [hl7Msh('GALENO', '', 'LIS', '', hl7Time(new Date().toISOString()), '', ['ACK', 'R01', 'ACK'], hl7Id(), 'P', '2.5.1'),
      hl7Seg('MSA', 'AA', msh.comp(10, 1))].join('\r') + '\r'
    return { status: 201, body: { ack, sample: out } }
  }
  if (is('POST', '/v1/samples/:id/validate')) {
    c.need('lab.results')
    const i = await c.body<{ critical_notified_to?: string | null }>()
    let notified = text(i.critical_notified_to, 3, 120)
    const s = sampleAt(at(2))
    const last = db.labResults.filter((r) => r.sample_id === s.id).sort((a, b) => b.version - a.version)[0]
    if (!last || last.validated_at) throw conflict('No hay un resultado por validar')
    const critical = last.values.some((v) => v.flag === 'LL' || v.flag === 'HH')
    if (critical && !notified) throw bad('Hay valores críticos', 'Avisa al médico tratante y escribe a quién avisaste')
    if (!critical) notified = null
    Object.assign(last, { validated_by: c.me, validated_at: new Date().toISOString(), critical_notified_to: notified })
    s.status = 'validated'
    if (critical) c.record('lab.critical', 'lab_sample', s.id, s.patient_id)
    c.record('lab.validate', 'lab_sample', s.id, s.patient_id)
    return { status: 200, body: sampleOut(s) }
  }
  if (is('GET', '/v1/patients/:id/lab-results')) {
    c.need('clinical.read')
    const pid = at(2)
    const care = c.care(pid)
    c.record(care === 'care_team' ? 'lab.read_results' : care === 'emergency_access' ? 'lab.read_results_emergency' : 'lab.read_denied', 'patient', pid, pid)
    if (!care) throw c.error(403, 'Sin relación de cuidado con este paciente', 'Debes estar en el equipo de una de sus atenciones en esta sede, o abrir un acceso de emergencia justificado')
    const out = db.samples.filter((s) => s.patient_id === pid && (s.status === 'preliminary' || s.status === 'validated'))
      .sort((a, b) => b.collected_at.localeCompare(a.collected_at)).flatMap((s) => {
        const t = test(s.cups_code)!
        const r = resultsOut(s.id, t).find((x) => x.validated_at)
        return r ? [{ sample_id: s.id, order_id: s.order_id, accession: s.accession, cups_code: t.cups_code, description: t.description,
          notifiable: t.notifiable, collected_at: s.collected_at, result: r }] : []
      })
    return { status: 200, body: out }
  }
  return null
}
