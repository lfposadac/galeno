// Cirugía en la demo, con las reglas del servidor (internal/modules/surgery).

export interface DemoRoom { id: string; site_id: string; code: string; name: string; hours_per_day: number; active: boolean }
export interface DemoSurgery {
  id: string; encounter_id: string; patient_id: string; site_id: string; room_id: string; priority: 'elective' | 'urgent' | 'emergency'
  scheduled_start: string; scheduled_end: string; pre_diagnosis: string; status: 'scheduled' | 'in_progress' | 'completed' | 'cancelled'
  started_at: string | null; ended_at: string | null; cancelled_at: string | null; cancel_reason: string | null
  procedures: string[]; team: { user_id: string; role: string }[]
}
export interface DemoDescription {
  id: string; surgery_id: string; started_at: string; ended_at: string; description: string; findings: string; complications: string | null
  devices: string | null; medications: string | null; specimens: number; specimens_note: string | null; post_diagnosis: string
  note: string | null; condition: 'alive' | 'dead'; recorded_by: string; recorded_at: string; supersedes: string | null; correction_reason: string | null
}
export interface DemoAnesthesia {
  id: string; surgery_id: string; technique: 'local' | 'regional' | 'general'; asa_class: number | null; started_at: string; ended_at: string
  medications: string; complications: string | null; condition: 'alive' | 'dead'; recorded_by: string; recorded_at: string
  supersedes: string | null; correction_reason: string | null
}

interface Enc { id: string; patient_id: string; site_id: string; scope: string; status: string; team: { user_id: string; role: string }[] }
interface Pt { id: string; birth_date: string; sex: string; document_type: string; document_number: string }

export interface SurgeryCtx {
  db: {
    orRooms: DemoRoom[]; surgeries: DemoSurgery[]; descriptions: DemoDescription[]; anesthesia: DemoAnesthesia[]
    encounters: Enc[]; patients: Pt[]; rethus: Map<string, string>; id: () => string
  }
  site: string
  me: string
  is: (method: string, pattern: string) => boolean
  at: (i: number) => string
  q: (name: string) => string
  body: <T>() => Promise<T>
  need: (permission: string) => void
  can: (permission: string) => boolean
  readable: (patientId: string, resourceId: string) => void
  record: (action: string, type: string, id: string | null, patient: string | null) => void
  name: (userId: string) => string
  fullName: (patientId: string) => string
  cups: (code: string) => { description: string; version: string } | undefined
  icd10: (code: string) => boolean
  error: (status: number, title: string, detail?: string) => Error
}

const CARE_ROLE: Record<string, string> = { surgeon: 'consultant', assistant: 'consultant', anesthesiologist: 'consultant', instrument: 'support', circulating: 'nursing' }
const ORDER = ['surgeon', 'assistant', 'anesthesiologist', 'instrument', 'circulating']
const overlaps = (a0: string, a1: string, b0: string, b1: string) => a0 < b1 && b0 < a1
const len = (v: unknown, lo: number, hi: number) => typeof v === 'string' && v.trim().length >= lo && v.trim().length <= hi
const opt = (v: unknown) => (typeof v === 'string' && v.trim() ? v.trim() : null)
const bogotaDay = (iso: string) => new Date(iso).toLocaleDateString('en-CA', { timeZone: 'America/Bogota' })

export async function surgery(c: SurgeryCtx): Promise<{ status: number; body?: unknown } | null> {
  const { db, is, at } = c
  const bad = (title: string, detail = '') => c.error(400, title, detail)
  const conflict = (title: string, detail = '') => c.error(409, title, detail)
  const out = (g: DemoSurgery) => {
    const pt = db.patients.find((p) => p.id === g.patient_id)!
    return {
      ...g, patient_name: c.fullName(g.patient_id), patient_document: `${pt.document_type} ${pt.document_number}`,
      room_code: db.orRooms.find((r) => r.id === g.room_id)?.code ?? '',
      procedures: g.procedures.map((code, i) => ({ line: i + 1, code, description: c.cups(code)?.description ?? code, version: c.cups(code)?.version ?? '' })),
      team: [...g.team].sort((a, b) => ORDER.indexOf(a.role) - ORDER.indexOf(b.role)).map((m) => ({
        ...m, full_name: c.name(m.user_id), rethus: db.rethus.get(m.user_id) ?? null, document: null })),
    }
  }
  const current = <T extends { id: string; surgery_id: string }>(list: T[], id: string) =>
    list.find((x) => x.surgery_id === id && !list.some((n) => (n as unknown as { supersedes: string | null }).supersedes === x.id)) ?? null
  const withName = <T extends { recorded_by: string }>(x: T | null) => (x ? { ...x, recorded_by_name: c.name(x.recorded_by) } : null)
  const surgeryOf = (id: string) => {
    const g = db.surgeries.find((x) => x.id === id && x.site_id === c.site)
    if (!g) throw c.error(404, 'No encontrado')
    return g
  }
  const roleOf = (g: DemoSurgery) => g.team.find((m) => m.user_id === c.me)?.role ?? ''

  if (is('GET', '/v1/surgery-rooms')) {
    c.need('patients.read')
    return { status: 200, body: db.orRooms.filter((r) => r.site_id === c.site) }
  }
  if (is('POST', '/v1/surgery-rooms')) {
    c.need('admissions.manage')
    const i = await c.body<{ code: string; name: string; hours_per_day?: number }>()
    const code = (i.code ?? '').trim().toUpperCase()
    if (!/^[A-Z0-9-]{1,20}$/.test(code)) throw bad('Código inválido')
    if (!len(i.name, 2, 120)) throw bad('Escribe el nombre de la sala')
    const hours = i.hours_per_day || 12
    if (hours < 1 || hours > 24) throw bad('Horas de funcionamiento inválidas')
    if (db.orRooms.some((r) => r.site_id === c.site && r.code === code)) throw conflict('Ya hay una sala con ese código')
    const r: DemoRoom = { id: db.id(), site_id: c.site, code, name: i.name.trim(), hours_per_day: hours, active: true }
    db.orRooms.push(r)
    c.record('surgery.room_create', 'surgery_room', r.id, null)
    return { status: 201, body: r }
  }
  if (is('GET', '/v1/surgeries')) {
    c.need('patients.read')
    const day = c.q('date')
    if (!/^\d{4}-\d{2}-\d{2}$/.test(day)) throw bad('Fecha inválida', 'AAAA-MM-DD')
    c.record('surgery.board', 'surgery', null, null)
    return { status: 200, body: db.surgeries.filter((g) => g.site_id === c.site && bogotaDay(g.scheduled_start) === day)
      .sort((a, b) => a.scheduled_start.localeCompare(b.scheduled_start)).map(out) }
  }
  if (is('POST', '/v1/surgeries')) {
    c.need('admissions.manage')
    const i = await c.body<{ encounter_id: string; room_id: string; priority: DemoSurgery['priority']; scheduled_start: string; duration_minutes: number
      pre_diagnosis: string; procedures: string[]; team: { user_id: string; role: string }[] }>()
    const e = db.encounters.find((x) => x.id === i.encounter_id && x.site_id === c.site)
    if (!e) throw bad('Atención inválida')
    if (e.status !== 'open') throw conflict('La atención no está abierta')
    if (!['elective', 'urgent', 'emergency'].includes(i.priority)) throw bad('Prioridad inválida')
    const start = new Date(i.scheduled_start ?? '')
    if (Number.isNaN(start.getTime())) throw bad('Falta la hora de inicio')
    if (start.getTime() < Date.now() - 24 * 3600_000) throw bad('La hora de inicio es de hace más de un día')
    if (!(i.duration_minutes >= 15 && i.duration_minutes <= 1440)) throw bad('Duración inválida', 'Entre 15 minutos y 24 horas')
    const procedures = (i.procedures ?? []).map((x) => x.trim().toUpperCase())
    if (procedures.length < 1 || procedures.length > 10) throw bad('Escribe los procedimientos')
    if (new Set(procedures).size !== procedures.length) throw bad('Procedimiento repetido')
    const team = i.team ?? []
    if (team.some((m) => !CARE_ROLE[m.role])) throw bad('Equipo inválido')
    if (new Set(team.map((m) => m.user_id)).size !== team.length) throw bad('Una persona tiene un solo rol en la cirugía')
    if (team.filter((m) => m.role === 'surgeon').length !== 1) throw bad('La cirugía lleva un cirujano principal')
    if (team.filter((m) => m.role === 'anesthesiologist').length > 1) throw bad('La cirugía lleva a lo sumo un anestesiólogo')
    const room = db.orRooms.find((r) => r.id === i.room_id && r.site_id === c.site)
    if (!room) throw bad('Sala inválida')
    if (!room.active) throw conflict('La sala está inactiva')
    const pre = (i.pre_diagnosis ?? '').trim().toUpperCase().replace('.', '')
    if (!c.icd10(pre)) throw bad(`Diagnóstico CIE-10 desconocido: ${pre}`)
    for (const p of procedures) if (!c.cups(p)) throw bad(`Código CUPS desconocido: ${p}`)
    const s0 = start.toISOString(), s1 = new Date(start.getTime() + i.duration_minutes * 60_000).toISOString()
    const live = db.surgeries.filter((g) => g.status !== 'cancelled' && overlaps(g.scheduled_start, g.scheduled_end, s0, s1))
    if (live.some((g) => g.room_id === room.id)) throw conflict('La sala ya está ocupada a esa hora')
    const key = team.filter((m) => m.role === 'surgeon' || m.role === 'anesthesiologist').map((m) => m.user_id)
    const busy = live.flatMap((g) => g.team).find((m) => key.includes(m.user_id) && (m.role === 'surgeon' || m.role === 'anesthesiologist'))
    if (busy) throw conflict(`Esa persona ya tiene otra cirugía a esa hora: ${c.name(busy.user_id)}`)
    for (const m of team) if (!e.team.some((x) => x.user_id === m.user_id)) e.team.push({ user_id: m.user_id, role: CARE_ROLE[m.role]! })
    const g: DemoSurgery = { id: db.id(), encounter_id: e.id, patient_id: e.patient_id, site_id: c.site, room_id: room.id, priority: i.priority,
      scheduled_start: s0, scheduled_end: s1, pre_diagnosis: pre, status: 'scheduled', started_at: null, ended_at: null, cancelled_at: null,
      cancel_reason: null, procedures, team }
    db.surgeries.push(g)
    c.record('surgery.schedule', 'surgery', g.id, e.patient_id)
    return { status: 201, body: out(g) }
  }
  if (is('GET', '/v1/surgeries/:id')) {
    c.need('patients.read')
    const g = surgeryOf(at(2))
    c.readable(g.patient_id, g.id)
    const pt = db.patients.find((p) => p.id === g.patient_id)!
    return { status: 200, body: { ...out(g), patient_birth_date: pt.birth_date, patient_sex: pt.sex,
      description: withName(current(db.descriptions, g.id)), anesthesia: withName(current(db.anesthesia, g.id)) } }
  }
  if (is('GET', '/v1/encounters/:id/surgeries')) {
    c.need('patients.read')
    const e = db.encounters.find((x) => x.id === at(2) && x.site_id === c.site)
    if (!e) throw c.error(404, 'No encontrado')
    c.readable(e.patient_id, e.id)
    return { status: 200, body: db.surgeries.filter((g) => g.encounter_id === e.id).sort((a, b) => a.scheduled_start.localeCompare(b.scheduled_start)).map(out) }
  }
  if (is('POST', '/v1/surgeries/:id/start')) {
    c.need('clinical.write')
    const g = surgeryOf(at(2))
    if (!roleOf(g)) throw c.error(403, 'No estás en el equipo de esta cirugía')
    if (g.status !== 'scheduled') throw conflict('La cirugía no está programada')
    Object.assign(g, { status: 'in_progress', started_at: new Date().toISOString() })
    c.record('surgery.start', 'surgery', g.id, g.patient_id)
    return { status: 200, body: out(g) }
  }
  if (is('POST', '/v1/surgeries/:id/cancel')) {
    c.need('patients.read')
    const g = surgeryOf(at(2))
    const { reason = '' } = await c.body<{ reason?: string }>()
    if (!len(reason, 10, 500)) throw bad('Escribe el motivo de la cancelación', 'Entre 10 y 500 caracteres')
    if (!c.can('admissions.manage') && roleOf(g) !== 'surgeon') throw c.error(403, 'Cancela admisiones o el cirujano de la cirugía')
    if (g.status !== 'scheduled') throw conflict('Solo se cancela una cirugía programada')
    Object.assign(g, { status: 'cancelled', cancelled_at: new Date().toISOString(), cancel_reason: reason.trim() })
    c.record('surgery.cancel', 'surgery', g.id, g.patient_id)
    return { status: 200, body: out(g) }
  }
  const description = (g: DemoSurgery, i: Record<string, unknown>) => {
    const ended = new Date(String(i.ended_at ?? ''))
    if (Number.isNaN(ended.getTime()) || ended.toISOString() <= g.started_at!) throw bad('La hora de fin debe ser posterior al inicio')
    if (ended.getTime() > Date.now() + 60_000) throw bad('La hora de fin no puede ser futura')
    if (!len(i.description, 20, 10000)) throw bad('Describe el procedimiento', 'Entre 20 y 10.000 caracteres')
    if (!len(i.findings, 3, 5000)) throw bad('Escribe los hallazgos')
    const specimens = Number(i.specimens ?? 0)
    if (!Number.isInteger(specimens) || specimens < 0 || specimens > 50) throw bad('Número de muestras inválido')
    if ((specimens === 0) !== !opt(i.specimens_note)) throw bad('Las muestras de patología van con su descripción')
    if (i.condition !== 'alive' && i.condition !== 'dead') throw bad('Condición al salir inválida')
    const post = String(i.post_diagnosis ?? '').trim().toUpperCase().replace('.', '')
    if (!c.icd10(post)) throw bad(`Diagnóstico CIE-10 desconocido: ${post}`)
    const d: DemoDescription = { id: db.id(), surgery_id: g.id, started_at: g.started_at!, ended_at: ended.toISOString(),
      description: String(i.description).trim(), findings: String(i.findings).trim(), complications: opt(i.complications), devices: opt(i.devices),
      medications: opt(i.medications), specimens, specimens_note: opt(i.specimens_note), post_diagnosis: post, note: opt(i.note),
      condition: i.condition, recorded_by: c.me, recorded_at: new Date().toISOString(), supersedes: opt(i.supersedes), correction_reason: opt(i.correction_reason) }
    return d
  }
  if (is('POST', '/v1/surgeries/:id/complete')) {
    c.need('clinical.write')
    const g = surgeryOf(at(2))
    if (roleOf(g) !== 'surgeon') throw c.error(403, 'La descripción la escribe el cirujano')
    if (g.status !== 'in_progress') throw conflict('La cirugía no está en sala', 'Marca la entrada a sala antes de terminarla')
    const d = description(g, await c.body<Record<string, unknown>>())
    Object.assign(g, { status: 'completed', ended_at: d.ended_at })
    db.descriptions.push(d)
    c.record('surgery.complete', 'surgery', g.id, g.patient_id)
    return { status: 200, body: out(g) }
  }
  if (is('POST', '/v1/surgeries/:id/description')) {
    c.need('clinical.write')
    const g = surgeryOf(at(2))
    if (roleOf(g) !== 'surgeon') throw c.error(403, 'La descripción la corrige el cirujano')
    if (g.status !== 'completed') throw conflict('La cirugía no está cumplida')
    const i = await c.body<Record<string, unknown>>()
    const cur = current(db.descriptions, g.id)
    if (!cur || i.supersedes !== cur.id) throw conflict('Esa descripción ya fue corregida o no es de esta cirugía')
    if (!len(i.correction_reason, 10, 500)) throw bad('Explica la corrección')
    const d = description(g, i)
    g.ended_at = d.ended_at
    db.descriptions.push(d)
    c.record('surgery.description_correct', 'surgery', g.id, g.patient_id)
    return { status: 201, body: withName(d) }
  }
  if (is('POST', '/v1/surgeries/:id/anesthesia')) {
    c.need('clinical.write')
    const g = surgeryOf(at(2))
    if (roleOf(g) !== 'anesthesiologist') throw c.error(403, 'El registro de anestesia lo escribe el anestesiólogo de la cirugía')
    if (g.status !== 'in_progress' && g.status !== 'completed') throw conflict('La cirugía no ha entrado a sala')
    const i = await c.body<Record<string, unknown>>()
    if (!['local', 'regional', 'general'].includes(String(i.technique))) throw bad('Técnica de anestesia inválida')
    const a0 = new Date(String(i.started_at ?? '')), a1 = new Date(String(i.ended_at ?? ''))
    if (Number.isNaN(a0.getTime()) || !(a1 > a0)) throw bad('La hora de fin debe ser posterior al inicio')
    if (a1.getTime() > Date.now() + 60_000) throw bad('La hora de fin no puede ser futura')
    if (!len(i.medications, 3, 5000)) throw bad('Registra los medicamentos con su denominación común')
    if (i.condition !== 'alive' && i.condition !== 'dead') throw bad('Condición al salir inválida')
    const cur = current(db.anesthesia, g.id)
    if (!i.supersedes && cur) throw conflict('Ya hay registro de anestesia', 'Para cambiarlo, corrígelo con el motivo')
    if (i.supersedes && (!cur || cur.id !== i.supersedes)) throw conflict('Ese registro ya fue corregido')
    if (i.supersedes && !len(i.correction_reason, 10, 500)) throw bad('Explica la corrección')
    const a: DemoAnesthesia = { id: db.id(), surgery_id: g.id, technique: i.technique as 'general', asa_class: (i.asa_class as number) ?? null,
      started_at: a0.toISOString(), ended_at: a1.toISOString(), medications: String(i.medications).trim(), complications: opt(i.complications),
      condition: i.condition, recorded_by: c.me, recorded_at: new Date().toISOString(), supersedes: opt(i.supersedes), correction_reason: opt(i.correction_reason) }
    db.anesthesia.push(a)
    c.record(a.supersedes ? 'surgery.anesthesia_correct' : 'surgery.anesthesia', 'surgery', g.id, g.patient_id)
    return { status: 201, body: withName(a) }
  }
  if (is('GET', '/v1/reports/surgery')) {
    c.need('reports.aggregate')
    const site = c.q('site_id'), from = c.q('from'), to = c.q('to')
    if (!site) throw bad('Falta la sede')
    if (!/^\d{4}-\d{2}-\d{2}$/.test(from) || !/^\d{4}-\d{2}-\d{2}$/.test(to) || to < from) throw bad('Periodo inválido')
    const today = bogotaDay(new Date().toISOString())
    const last = to < today ? to : today
    const days = last < from ? 0 : Math.round((Date.parse(`${last}T00:00:00Z`) - Date.parse(`${from}T00:00:00Z`)) / 86400_000) + 1
    const inPeriod = db.surgeries.filter((g) => g.site_id === site && bogotaDay(g.scheduled_start) >= from && bogotaDay(g.scheduled_start) <= to)
    const mins = (g: DemoSurgery) => (g.status === 'completed' ? Math.round((Date.parse(g.ended_at!) - Date.parse(g.started_at!)) / 60_000) : 0)
    const round = (x: number) => Math.round(x * 1000) / 1000
    const rooms = db.orRooms.filter((r) => r.site_id === site).sort((a, b) => a.code.localeCompare(b.code)).map((r) => {
      const gs = inPeriod.filter((g) => g.room_id === r.id)
      const used = gs.reduce((s, g) => s + mins(g), 0)
      const started = gs.filter((g) => g.started_at)
      const available = r.hours_per_day * 60 * days
      return { room_id: r.id, code: r.code, name: r.name, scheduled: gs.length, completed: gs.filter((g) => g.status === 'completed').length,
        cancelled: gs.filter((g) => g.status === 'cancelled').length, used_minutes: used, available_minutes: available,
        occupancy: available ? round(used / available) : 0,
        on_time_starts: started.length ? round(started.filter((g) => Date.parse(g.started_at!) <= Date.parse(g.scheduled_start) + 15 * 60_000).length / started.length) : null }
    })
    const surgeons = new Map<string, { completed: number; cancelled: number; minutes: number }>()
    for (const g of inPeriod) {
      const s = g.team.find((m) => m.role === 'surgeon')!
      const x = surgeons.get(s.user_id) ?? { completed: 0, cancelled: 0, minutes: 0 }
      if (g.status === 'completed') { x.completed++; x.minutes += mins(g) }
      if (g.status === 'cancelled') x.cancelled++
      surgeons.set(s.user_id, x)
    }
    c.record('surgery.report', 'surgery', null, null)
    return { status: 200, body: { site_id: site, from, to, rooms,
      surgeons: [...surgeons].map(([user_id, x]) => ({ user_id, full_name: c.name(user_id), ...x })).sort((a, b) => b.completed - a.completed),
      cancellation_rate: inPeriod.length ? round(inPeriod.filter((g) => g.status === 'cancelled').length / inPeriod.length) : null } }
  }
  return null
}
