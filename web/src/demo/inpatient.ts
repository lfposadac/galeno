// Camas y censo en la demo, con las reglas del servidor
// (internal/modules/inpatient): una cama, un paciente; un traslado pide motivo
// y deja la cama anterior en desinfección; cerrar la atención es el egreso.

export interface DemoWard {
  id: string
  site_id: string
  code: string
  name: string
  care_type: string
  complexity: 'low' | 'medium' | 'high'
  active: boolean
}
export interface DemoBed {
  id: string
  site_id: string
  ward_id: string
  code: string
  room: string | null
  state: 'available' | 'cleaning' | 'maintenance'
  state_changed_at: string
  active: boolean
}
export interface DemoStay {
  id: string
  encounter_id: string
  patient_id: string
  site_id: string
  bed_id: string
  started_at: string
  started_by: string
  transfer_reason: string | null
  ended_at: string | null
  ended_by: string | null
  end_reason: 'transfer' | 'discharge' | null
}

interface EncounterLike {
  id: string
  admission_number: string
  patient_id: string
  site_id: string
  scope: string
  status: string
}

export interface InpatientCtx {
  db: { wards: DemoWard[]; beds: DemoBed[]; stays: DemoStay[]; encounters: EncounterLike[] }
  site: string
  me: string
  is: (method: string, pattern: string) => boolean
  at: (i: number) => string
  q: (name: string) => string
  body: <T>() => Promise<T>
  need: (permission: string) => void
  /** Atención que el usuario puede ver (equipo o admisiones), o 404. */
  view: (id: string) => EncounterLike
  record: (action: string, type: string, id: string | null, patient: string | null) => void
  name: (userId: string) => string
  patient: (id: string) => { full_name: string; document_type: string; document_number: string }
  error: (status: number, title: string, detail?: string) => Error
}

type Out = { status: number; body?: unknown } | null

const CARE_TYPES = ['adult', 'pediatric', 'obstetric', 'neonatal_basic', 'intermediate_adult', 'intensive_adult', 'intermediate_pediatric',
  'intensive_pediatric', 'intermediate_neonatal', 'intensive_neonatal', 'mental_health', 'emergency_observation']
const CODE = /^[A-Z0-9-]{1,20}$/

/** Egreso: cierra la estancia abierta de la atención y deja la cama en desinfección (el trigger del servidor). */
export function discharge(db: InpatientCtx['db'], encounterId: string, at: string, by: string) {
  const st = db.stays.find((s) => s.encounter_id === encounterId && s.ended_at === null)
  if (!st) return
  Object.assign(st, { ended_at: at, ended_by: by, end_reason: 'discharge' })
  const bed = db.beds.find((b) => b.id === st.bed_id)!
  Object.assign(bed, { state: 'cleaning', state_changed_at: at })
}

/** Día de Colombia (medianoche en UTC−5). */
const bogotaStart = (day: string) => new Date(`${day}T05:00:00Z`).getTime()

export async function inpatient(c: InpatientCtx): Promise<Out> {
  const { db, is, at } = c
  const bad = (title: string, detail = '') => c.error(400, title, detail)
  const conflict = (title: string, detail = '') => c.error(409, title, detail)
  const now = () => new Date().toISOString()
  const open = (bedId: string) => db.stays.find((s) => s.bed_id === bedId && s.ended_at === null)
  const bedOut = (b: DemoBed) => {
    const st = open(b.id)
    if (!st) return { ...b, occupant: null, site_id: undefined }
    const e = db.encounters.find((x) => x.id === st.encounter_id)!
    const p = c.patient(st.patient_id)
    return {
      ...b, site_id: undefined, state: 'occupied',
      occupant: { encounter_id: e.id, admission_number: e.admission_number, patient_id: st.patient_id, ...p, since: st.started_at },
    }
  }
  const staysOut = (encounterId: string) =>
    db.stays.filter((s) => s.encounter_id === encounterId).reverse().map((s) => {
      const b = db.beds.find((x) => x.id === s.bed_id)!
      return {
        id: s.id, bed_id: s.bed_id, bed_code: b.code, room: b.room, ward_name: db.wards.find((w) => w.id === b.ward_id)!.name,
        started_at: s.started_at, started_by_name: c.name(s.started_by), transfer_reason: s.transfer_reason, ended_at: s.ended_at,
        end_reason: s.end_reason,
      }
    })

  if (is('GET', '/v1/wards')) {
    c.need('patients.read')
    return { status: 200, body: db.wards.filter((w) => w.site_id === c.site).map(({ site_id: _s, ...w }) => (void _s, w)) }
  }
  if (is('POST', '/v1/wards')) {
    c.need('admissions.manage')
    const { code = '', name = '', care_type = '', complexity = '' } = await c.body<Record<string, string>>()
    const k = code.trim().toUpperCase()
    if (!CODE.test(k)) throw bad('Código inválido', 'Mayúsculas, números y guiones, hasta 20')
    if (name.trim().length < 2 || name.trim().length > 120) throw bad('Escribe el nombre de la unidad', 'Entre 2 y 120 caracteres')
    if (!CARE_TYPES.includes(care_type)) throw bad('Tipo de cuidado inválido')
    if (!['low', 'medium', 'high'].includes(complexity)) throw bad('Complejidad inválida', 'low, medium o high')
    if (db.wards.some((w) => w.site_id === c.site && w.code === k)) throw conflict('Ya existe una unidad con ese código en la sede')
    const w: DemoWard = { id: crypto.randomUUID(), site_id: c.site, code: k, name: name.trim(), care_type, complexity: complexity as DemoWard['complexity'], active: true }
    db.wards.push(w)
    c.record('inpatient.ward_create', 'ward', w.id, null)
    const { site_id: _s, ...out } = w
    void _s
    return { status: 201, body: out }
  }
  if (is('GET', '/v1/beds')) {
    c.need('patients.read')
    const wardCode = (id: string) => db.wards.find((w) => w.id === id)!.code
    const rows = db.beds.filter((b) => b.site_id === c.site)
      .sort((a, b) => wardCode(a.ward_id).localeCompare(wardCode(b.ward_id)) || a.code.localeCompare(b.code))
    c.record('inpatient.bed_map', 'site', c.site, null)
    return { status: 200, body: rows.map(bedOut) }
  }
  if (is('POST', '/v1/beds')) {
    c.need('admissions.manage')
    const { ward_id = '', code = '', room = null } = await c.body<{ ward_id: string; code: string; room: string | null }>()
    const k = code.trim().toUpperCase()
    if (!CODE.test(k)) throw bad('Código inválido', 'Mayúsculas, números y guiones, hasta 20')
    if (!db.wards.some((w) => w.id === ward_id && w.site_id === c.site && w.active)) throw bad('Esa unidad no existe en la sede')
    if (db.beds.some((b) => b.site_id === c.site && b.code === k)) throw conflict('Ya existe una cama con ese código en la sede')
    const b: DemoBed = { id: crypto.randomUUID(), site_id: c.site, ward_id, code: k, room: room?.trim() || null, state: 'available', state_changed_at: now(), active: true }
    db.beds.push(b)
    c.record('inpatient.bed_create', 'bed', b.id, null)
    return { status: 201, body: bedOut(b) }
  }
  if (is('POST', '/v1/beds/:id/state')) {
    c.need('admissions.manage')
    const { state = '' } = await c.body<{ state: DemoBed['state']; note?: string }>()
    if (!['available', 'cleaning', 'maintenance'].includes(state)) throw bad('Estado inválido', 'available, cleaning o maintenance')
    const b = db.beds.find((x) => x.id === at(2) && x.site_id === c.site)
    if (!b) throw c.error(404, 'No encontrado')
    if (open(b.id)) throw conflict('La cama está ocupada', 'Primero se traslada o egresa al paciente')
    if (b.state === state) throw conflict('La cama ya está en ese estado')
    Object.assign(b, { state, state_changed_at: now() })
    c.record('inpatient.bed_state', 'bed', b.id, null)
    return { status: 200, body: bedOut(b) }
  }
  if (is('PUT', '/v1/encounters/:id/bed')) {
    c.need('admissions.manage')
    const { bed_id = '', reason = null } = await c.body<{ bed_id: string; reason?: string | null }>()
    let why = reason?.trim() || null
    if (why !== null && (why.length < 3 || why.length > 300)) throw bad('Motivo del traslado inválido', 'Entre 3 y 300 caracteres')
    const e = db.encounters.find((x) => x.id === at(2) && x.site_id === c.site)
    if (!e) throw c.error(404, 'No encontrado')
    if (e.status !== 'open') throw conflict('La atención no está abierta')
    if (e.scope !== 'inpatient' && e.scope !== 'emergency') throw conflict('Solo hospitalización y urgencias usan cama')
    const b = db.beds.find((x) => x.id === bed_id && x.site_id === c.site)
    if (!b) throw bad('Esa cama no existe en la sede')
    if (!b.active) throw conflict('La cama está inactiva')
    const current = db.stays.find((s) => s.encounter_id === e.id && s.ended_at === null)
    if (current?.bed_id === b.id) throw conflict('El paciente ya está en esa cama')
    if (b.state !== 'available') throw conflict('La cama no está disponible', 'Está en desinfección o en mantenimiento')
    if (open(b.id)) throw conflict('La cama está ocupada')
    const t = now()
    if (current) {
      if (why === null) throw bad('Escribe el motivo del traslado', 'El paciente ya tiene cama')
      Object.assign(current, { ended_at: t, ended_by: c.me, end_reason: 'transfer' })
      Object.assign(db.beds.find((x) => x.id === current.bed_id)!, { state: 'cleaning', state_changed_at: t })
    } else why = null
    const st: DemoStay = { id: crypto.randomUUID(), encounter_id: e.id, patient_id: e.patient_id, site_id: c.site, bed_id: b.id, started_at: t,
      started_by: c.me, transfer_reason: why, ended_at: null, ended_by: null, end_reason: null }
    db.stays.push(st)
    c.record(current ? 'inpatient.transfer' : 'inpatient.bed_assign', 'stay', st.id, e.patient_id)
    return { status: 200, body: staysOut(e.id) }
  }
  if (is('GET', '/v1/encounters/:id/stays')) {
    c.need('patients.read')
    const e = c.view(at(2))
    c.record('inpatient.stays_read', 'encounter', e.id, e.patient_id)
    return { status: 200, body: staysOut(e.id) }
  }
  if (is('GET', '/v1/reports/census')) {
    c.need('admissions.manage')
    const day = c.q('date')
    if (!/^\d{4}-\d{2}-\d{2}$/.test(day)) throw bad('Fecha inválida', 'AAAA-MM-DD')
    const from = bogotaStart(day)
    const to = from + 86_400_000
    if (from > Date.now()) throw bad('Fecha futura', 'El censo es de hoy o de días pasados')
    const cut = Math.min(to, Date.now())
    const time = (x: string | null) => (x === null ? null : new Date(x).getTime())
    const rows = db.wards.filter((w) => w.site_id === c.site && w.active).sort((a, b) => a.code.localeCompare(b.code)).map((w) => {
      const bedIds = new Set(db.beds.filter((b) => b.ward_id === w.id).map((b) => b.id))
      const stays = db.stays.filter((s) => bedIds.has(s.bed_id))
      const inDay = (x: number | null) => x !== null && x >= from && x < to
      const beds = db.beds.filter((b) => b.ward_id === w.id && b.active).length
      const census = stays.filter((s) => time(s.started_at)! < cut && (s.ended_at === null || time(s.ended_at)! >= cut)).length
      return {
        ward_id: w.id, ward_code: w.code, ward_name: w.name, care_type: w.care_type, beds,
        admissions: stays.filter((s) => inDay(time(s.started_at)) && s.transfer_reason === null).length,
        transfers_in: stays.filter((s) => inDay(time(s.started_at)) && s.transfer_reason !== null).length,
        transfers_out: stays.filter((s) => inDay(time(s.ended_at)) && s.end_reason === 'transfer').length,
        discharges: stays.filter((s) => inDay(time(s.ended_at)) && s.end_reason === 'discharge').length,
        census,
        occupancy: beds > 0 ? Math.round((census / beds) * 100) / 100 : null,
      }
    })
    return { status: 200, body: rows }
  }
  if (is('GET', '/v1/reports/bed-indicators')) {
    c.need('reports.aggregate')
    const site = c.q('site_id')
    const fromDay = c.q('from')
    const toDay = c.q('to')
    const from = bogotaStart(fromDay)
    const to = bogotaStart(toDay)
    if (!/^[0-9a-f-]{36}$/.test(site)) throw bad('Falta la sede', 'site_id')
    if (Number.isNaN(from) || Number.isNaN(to) || to < from || to - from > 366 * 86_400_000) throw bad('Periodo inválido', 'from y to en AAAA-MM-DD, hasta un año')
    const end = Math.min(to + 86_400_000, Date.now())
    if (end <= from) throw bad('Periodo futuro', 'El periodo empieza después de hoy')
    const days = (end - from) / 86_400_000
    const ms = (x: string) => new Date(x).getTime()
    const r = (x: number, d: number) => Math.round(x * 10 ** d) / 10 ** d
    const ratio = (a: number, b: number, d: number) => (b > 0 ? r(a / b, d) : null)
    let totalStay = 0
    const rows = db.wards.filter((w) => w.site_id === site && w.active).sort((a, b) => a.code.localeCompare(b.code)).map((w) => {
      const bedIds = new Set(db.beds.filter((b) => b.ward_id === w.id).map((b) => b.id))
      const stays = db.stays.filter((s) => bedIds.has(s.bed_id))
      const patientDays = stays.reduce((n, s) => {
        const a = Math.max(ms(s.started_at), from)
        const b = Math.min(s.ended_at === null ? end : ms(s.ended_at), end)
        return b > a ? n + (b - a) / 86_400_000 : n
      }, 0)
      const out = stays.filter((s) => s.end_reason === 'discharge' && ms(s.ended_at!) >= from && ms(s.ended_at!) < end)
      const stay = out.reduce((n, s) => {
        const first = Math.min(...db.stays.filter((x) => x.encounter_id === s.encounter_id).map((x) => ms(x.started_at)))
        return n + (ms(s.ended_at!) - first) / 86_400_000
      }, 0)
      totalStay += stay
      const beds = db.beds.filter((b) => b.ward_id === w.id && b.active).length
      return {
        ward_id: w.id, ward_code: w.code, ward_name: w.name, care_type: w.care_type, beds,
        bed_days: beds * days, patient_days: patientDays, discharges: out.length,
        occupancy: ratio(patientDays, beds * days, 3), bed_turnover: ratio(out.length, beds, 2), average_stay_days: ratio(stay, out.length, 1),
      }
    })
    const sum = (k: 'beds' | 'bed_days' | 'patient_days' | 'discharges') => rows.reduce((n, x) => n + x[k], 0)
    const site_ = {
      ward_id: '', ward_code: '', ward_name: '', care_type: '', beds: sum('beds'), bed_days: r(sum('bed_days'), 1), patient_days: r(sum('patient_days'), 1),
      discharges: sum('discharges'), occupancy: ratio(sum('patient_days'), sum('bed_days'), 3), bed_turnover: ratio(sum('discharges'), sum('beds'), 2),
      average_stay_days: ratio(totalStay, sum('discharges'), 1),
    }
    return { status: 200, body: { from: fromDay, to: toDay, wards: rows.map((x) => ({ ...x, bed_days: r(x.bed_days, 1), patient_days: r(x.patient_days, 1) })), site: site_ } }
  }
  return null
}
