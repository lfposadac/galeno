// Agendas y citas de la demo: las mismas reglas del módulo scheduling del
// servidor (cupos enteros, sin cruces, reprogramación y Res. 1552 de 2013).

export interface ClinicService {
  id: string
  site_id: string
  name: string
  reps_code: string | null
  active: boolean
}

export interface Room {
  id: string
  site_id: string
  code: string
  name: string
  active: boolean
}

export interface Block {
  id: string
  site_id: string
  service_id: string
  room_id: string
  practitioner_id: string
  starts_at: string
  ends_at: string
  slot_minutes: number
  cancelled: boolean
}

export interface Appointment {
  id: string
  block_id: string
  patient_id: string
  starts_at: string
  ends_at: string
  channel: 'in_person' | 'phone' | 'web'
  requested_at: string
  desired_date: string
  status: 'booked' | 'attended' | 'no_show' | 'cancelled'
  cancel_reason: string | null
  cancelled_by: 'patient' | 'institution' | null
  rescheduled_from: string | null
  booked_at: string
}

export interface Unmet {
  id: string
  site_id: string
  service_id: string
  patient_id: string
  channel: string
  desired_date: string
  recorded_at: string
}

export interface SchedulingStore {
  services: ClinicService[]
  rooms: Room[]
  blocks: Block[]
  appointments: Appointment[]
  unmet: Unmet[]
  id(): string
}

/** Instante de una fecha y hora de Colombia (UTC−5, sin horario de verano). */
export function bogota(date: string, time: string): Date {
  return new Date(`${date}T${time}:00-05:00`)
}

/** Fecha civil de Colombia de un instante. */
export function bogotaDay(d: Date | string): string {
  return new Date(d).toLocaleDateString('en-CA', { timeZone: 'America/Bogota' })
}

export function addDays(date: string, n: number): string {
  const d = new Date(`${date}T12:00:00Z`)
  d.setUTCDate(d.getUTCDate() + n)
  return d.toISOString().slice(0, 10)
}

const dayDiff = (a: string, b: string) => Math.round((Date.parse(`${a}T12:00:00Z`) - Date.parse(`${b}T12:00:00Z`)) / 864e5)
const overlaps = (a0: string, a1: string, b0: string, b1: string) => Date.parse(a0) < Date.parse(b1) && Date.parse(b0) < Date.parse(a1)
const DATE = /^\d{4}-\d{2}-\d{2}$/

/** Lo que sale por la API no lleva la sede: es la de la petición. */
function withoutSite<T extends { site_id: string }>(x: T): Omit<T, 'site_id'> {
  const out: Partial<T> = { ...x }
  delete out.site_id
  return out as Omit<T, 'site_id'>
}

export interface Ctx {
  db: SchedulingStore
  site: string
  is: (method: string, pattern: string) => boolean
  at: (i: number) => string
  q: (k: string) => string
  body: <T>() => Promise<T>
  need: (permission: string) => void
  record: (action: string, resourceType: string, resourceId: string | null, patientId: string | null) => void
  name: (userId: string) => string
  patient: (id: string) => { id: string; document_type: string; document_number: string; full_name: string } | undefined
  clinicians: () => string[]
  error: (status: number, title: string, detail?: string) => Error
}

/** Atiende las rutas de citas; devuelve undefined si la ruta no es suya. */
export async function scheduling(c: Ctx): Promise<{ status: number; body?: unknown } | undefined> {
  const { db, site, is, at, q } = c
  const bad = (title: string, detail = '') => c.error(400, title, detail)
  const notFound = () => c.error(404, 'No encontrado')

  const blockOut = (b: Block) => {
    const room = db.rooms.find((r) => r.id === b.room_id)!
    return {
      id: b.id, service_id: b.service_id, service_name: db.services.find((s) => s.id === b.service_id)!.name, room_code: room.code,
      practitioner: { id: b.practitioner_id, full_name: c.name(b.practitioner_id) }, starts_at: b.starts_at, ends_at: b.ends_at, slot_minutes: b.slot_minutes,
      booked: db.appointments.filter((a) => a.block_id === b.id && a.status !== 'cancelled').length,
      capacity: Math.round((Date.parse(b.ends_at) - Date.parse(b.starts_at)) / (b.slot_minutes * 60000)),
    }
  }
  const apptOut = (a: Appointment) => {
    const b = db.blocks.find((x) => x.id === a.block_id)!
    const out = blockOut(b)
    const rest: Partial<Appointment> = { ...a }
    delete rest.booked_at
    return { ...rest, patient: c.patient(a.patient_id), service_id: b.service_id, service_name: out.service_name, room_code: out.room_code, practitioner: out.practitioner }
  }
  const range = (from: string, to: string) => {
    if (!DATE.test(from)) throw bad('Dato inválido: desde', 'Formato AAAA-MM-DD')
    if (!DATE.test(to) || to < from || dayDiff(to, from) > 91) throw bad('Dato inválido: hasta', 'El rango va de 1 a 92 días')
    return [bogota(from, '00:00').getTime(), bogota(addDays(to, 1), '00:00').getTime()] as const
  }
  const siteBlocks = () => db.blocks.filter((b) => b.site_id === site && !b.cancelled)
  const lockBooked = (id: string) => {
    const a = db.appointments.find((x) => x.id === id)
    if (!a || db.blocks.find((b) => b.id === a.block_id)?.site_id !== site) throw notFound()
    if (a.status !== 'booked') throw c.error(409, 'La cita ya no está asignada', 'Estado: ' + a.status)
    return a
  }
  const book = (patientId: string, blockId: string, startsAt: string, channel: string, desired: string, requestedAt: string, from: string | null) => {
    if (!['in_person', 'phone', 'web'].includes(channel)) throw bad('Dato inválido: canal', 'in_person, phone o web')
    if (!DATE.test(desired)) throw bad('Dato inválido: fecha deseada', 'La fecha que el paciente pidió, AAAA-MM-DD')
    if (desired < bogotaDay(requestedAt)) throw bad('Dato inválido: fecha deseada', 'No puede ser anterior a la solicitud')
    if (!c.patient(patientId)) throw bad('Dato inválido: paciente', 'No existe')
    const b = siteBlocks().find((x) => x.id === blockId)
    if (!b) throw bad('Dato inválido: cupo', 'No existe en la sede')
    const t = Date.parse(startsAt)
    const step = b.slot_minutes * 60000
    if (Number.isNaN(t) || t < Date.parse(b.starts_at) || t >= Date.parse(b.ends_at) || (t - Date.parse(b.starts_at)) % step !== 0)
      throw bad('Dato inválido: cupo', 'La hora no coincide con un cupo de la franja')
    if (t <= Date.now()) throw bad('Dato inválido: cupo', 'Ese cupo ya pasó')
    const s = new Date(t).toISOString()
    const e = new Date(t + step).toISOString()
    const active = db.appointments.filter((a) => a.status !== 'cancelled')
    if (active.some((a) => a.block_id === blockId && overlaps(a.starts_at, a.ends_at, s, e))) throw c.error(409, 'Ese cupo ya está asignado', 'Elige otro')
    if (active.some((a) => a.patient_id === patientId && overlaps(a.starts_at, a.ends_at, s, e))) throw c.error(409, 'El paciente ya tiene una cita a esa hora')
    const a: Appointment = {
      id: db.id(), block_id: blockId, patient_id: patientId, starts_at: s, ends_at: e, channel: channel as Appointment['channel'], requested_at: requestedAt,
      desired_date: desired, status: 'booked', cancel_reason: null, cancelled_by: null, rescheduled_from: from, booked_at: new Date().toISOString(),
    }
    db.appointments.push(a)
    c.record('scheduling.book', 'appointment', a.id, patientId)
    return a
  }

  if (is('GET', '/v1/services')) {
    c.need('patients.read')
    return { status: 200, body: db.services.filter((s) => s.site_id === site).map(withoutSite) }
  }
  if (is('POST', '/v1/services')) {
    c.need('admissions.manage')
    const { name = '', reps_code = null } = await c.body<{ name?: string; reps_code?: string | null }>()
    if (name.trim().length < 2 || name.trim().length > 120) throw bad('Dato inválido: nombre', 'Entre 2 y 120 caracteres')
    if (reps_code && !/^\d{3,4}$/.test(reps_code)) throw bad('Dato inválido: código REPS', 'El código del servicio habilitado: 3 o 4 dígitos')
    if (db.services.some((s) => s.site_id === site && s.name === name.trim())) throw c.error(409, 'Ya existe un servicio con ese nombre en la sede')
    const s: ClinicService = { id: db.id(), site_id: site, name: name.trim(), reps_code: reps_code || null, active: true }
    db.services.push(s)
    c.record('scheduling.service_create', 'service', s.id, null)
    return { status: 201, body: withoutSite(s) }
  }
  if (is('GET', '/v1/rooms')) {
    c.need('patients.read')
    return { status: 200, body: db.rooms.filter((r) => r.site_id === site).map(withoutSite) }
  }
  if (is('POST', '/v1/rooms')) {
    c.need('admissions.manage')
    const { code = '', name = '' } = await c.body<{ code?: string; name?: string }>()
    const k = code.trim().toUpperCase()
    if (!/^[A-Z0-9-]{1,12}$/.test(k)) throw bad('Dato inválido: código', '1 a 12 letras, números o guiones')
    if (name.trim().length < 2 || name.trim().length > 80) throw bad('Dato inválido: nombre', 'Entre 2 y 80 caracteres')
    if (db.rooms.some((r) => r.site_id === site && r.code === k)) throw c.error(409, 'Ya existe un consultorio con ese código en la sede')
    const r: Room = { id: db.id(), site_id: site, code: k, name: name.trim(), active: true }
    db.rooms.push(r)
    c.record('scheduling.room_create', 'room', r.id, null)
    return { status: 201, body: withoutSite(r) }
  }
  if (is('GET', '/v1/schedule/blocks')) {
    c.need('patients.read')
    const [f, t] = range(q('from'), q('to'))
    const who = q('practitioner_id')
    const list = siteBlocks().filter((b) => Date.parse(b.starts_at) >= f && Date.parse(b.starts_at) < t && (!who || b.practitioner_id === who))
    return { status: 200, body: list.sort((a, b) => a.starts_at.localeCompare(b.starts_at)).map(blockOut) }
  }
  if (is('POST', '/v1/schedule/blocks')) {
    c.need('admissions.manage')
    const i = await c.body<{ service_id?: string; room_id?: string; practitioner_id?: string; from?: string; to?: string; weekdays?: number[]; start?: string; end?: string; slot_minutes?: number }>()
    const from = i.from ?? ''
    const to = i.to ?? ''
    range(from, to)
    const clock = /^([01]\d|2[0-3]):[0-5]\d$/
    if (!clock.test(i.start ?? '') || !clock.test(i.end ?? '') || (i.end ?? '') <= (i.start ?? '')) throw bad('Dato inválido: horario', 'Hora de inicio y de fin en formato HH:MM, el fin después del inicio')
    const slot = i.slot_minutes ?? 0
    if (slot < 5 || slot > 240) throw bad('Dato inválido: duración del cupo', 'Entre 5 y 240 minutos')
    const len = Date.parse(`2000-01-01T${i.end}:00Z`) - Date.parse(`2000-01-01T${i.start}:00Z`)
    if (len % (slot * 60000) !== 0) throw bad('Dato inválido: duración del cupo', 'La franja debe partirse en cupos enteros')
    const days = new Set(i.weekdays ?? [])
    if (days.size === 0 || [...days].some((d) => d < 1 || d > 7)) throw bad('Dato inválido: días', 'Elige al menos un día de la semana')
    const svc = db.services.find((s) => s.id === i.service_id && s.site_id === site)
    if (!svc) throw bad('Dato inválido: servicio', 'No existe en la sede')
    if (!svc.active) throw bad('Dato inválido: servicio', 'Está inactivo')
    const room = db.rooms.find((r) => r.id === i.room_id && r.site_id === site)
    if (!room) throw bad('Dato inválido: consultorio', 'No existe en la sede')
    if (!room.active) throw bad('Dato inválido: consultorio', 'Está inactivo')
    if (!c.clinicians().includes(i.practitioner_id ?? '')) throw bad('Dato inválido: profesional', 'No atiende en esta sede')
    const created: Block[] = []
    for (let d = from; d <= to; d = addDays(d, 1)) {
      const wd = new Date(`${d}T12:00:00Z`).getUTCDay() || 7
      if (!days.has(wd)) continue
      const s = bogota(d, i.start!).toISOString()
      const e = bogota(d, i.end!).toISOString()
      const live = [...db.blocks.filter((b) => !b.cancelled), ...created]
      if (live.some((b) => b.practitioner_id === i.practitioner_id && overlaps(b.starts_at, b.ends_at, s, e)))
        throw c.error(409, 'El profesional ya tiene agenda en ese horario', `Se cruza la franja del ${d} ${i.start}`)
      if (live.some((b) => b.room_id === i.room_id && overlaps(b.starts_at, b.ends_at, s, e)))
        throw c.error(409, 'El consultorio ya está ocupado en ese horario', `Se cruza la franja del ${d} ${i.start}`)
      created.push({ id: db.id(), site_id: site, service_id: svc.id, room_id: room.id, practitioner_id: i.practitioner_id!, starts_at: s, ends_at: e, slot_minutes: slot, cancelled: false })
    }
    if (created.length === 0) throw bad('Dato inválido: días', 'Ningún día del rango cae en los días elegidos')
    db.blocks.push(...created)
    c.record('scheduling.agenda_open', 'practitioner', i.practitioner_id!, null)
    return { status: 201, body: created.map(blockOut) }
  }
  if (is('POST', '/v1/schedule/blocks/:id/cancel')) {
    c.need('admissions.manage')
    const b = siteBlocks().find((x) => x.id === at(3))
    if (!b) throw notFound()
    if (db.appointments.some((a) => a.block_id === b.id && a.status === 'booked')) throw c.error(409, 'La franja tiene citas asignadas', 'Cancélalas o reprográmalas primero')
    b.cancelled = true
    c.record('scheduling.block_cancel', 'block', b.id, null)
    return { status: 204 }
  }
  if (is('GET', '/v1/schedule/slots')) {
    c.need('patients.read')
    const [f, t] = range(q('from'), q('to'))
    const now = Date.now()
    const out = []
    for (const b of siteBlocks().filter((x) => x.service_id === q('service_id'))) {
      const o = blockOut(b)
      const step = b.slot_minutes * 60000
      for (let s = Date.parse(b.starts_at); s < Date.parse(b.ends_at); s += step) {
        const iso = new Date(s).toISOString()
        if (s <= now || s < f || s >= t || db.appointments.some((a) => a.block_id === b.id && a.status !== 'cancelled' && a.starts_at === iso)) continue
        out.push({ block_id: b.id, starts_at: iso, ends_at: new Date(s + step).toISOString(), service_name: o.service_name, room_code: o.room_code, practitioner: o.practitioner })
      }
    }
    return { status: 200, body: out.sort((a, b) => a.starts_at.localeCompare(b.starts_at)) }
  }
  if (is('GET', '/v1/appointments')) {
    c.need('patients.read')
    const day = q('date')
    const [f, t] = range(day, day)
    const who = q('practitioner_id')
    const ids = new Set(siteBlocks().filter((b) => !who || b.practitioner_id === who).map((b) => b.id))
    const list = db.appointments.filter((a) => ids.has(a.block_id) && Date.parse(a.starts_at) >= f && Date.parse(a.starts_at) < t)
    c.record('scheduling.agenda_read', 'agenda', day, null)
    return { status: 200, body: list.sort((a, b) => a.starts_at.localeCompare(b.starts_at)).map(apptOut) }
  }
  if (is('POST', '/v1/appointments')) {
    c.need('admissions.manage')
    const i = await c.body<{ patient_id?: string; block_id?: string; starts_at?: string; channel?: string; desired_date?: string }>()
    const a = book(i.patient_id ?? '', i.block_id ?? '', i.starts_at ?? '', i.channel ?? '', i.desired_date ?? '', new Date().toISOString(), null)
    return { status: 201, body: apptOut(a) }
  }
  if (is('POST', '/v1/appointments/:id/cancel')) {
    c.need('admissions.manage')
    const a = lockBooked(at(2))
    const { reason = '', by = '' } = await c.body<{ reason?: string; by?: string }>()
    if (reason.trim().length < 3 || reason.trim().length > 300) throw bad('Dato inválido: motivo', 'Entre 3 y 300 caracteres')
    if (by !== 'patient' && by !== 'institution') throw bad('Dato inválido: quién cancela', 'patient o institution')
    Object.assign(a, { status: 'cancelled', cancel_reason: reason.trim(), cancelled_by: by })
    c.record('scheduling.cancel', 'appointment', a.id, a.patient_id)
    return { status: 200, body: apptOut(a) }
  }
  if (is('POST', '/v1/appointments/:id/reschedule')) {
    c.need('admissions.manage')
    const a = lockBooked(at(2))
    const { block_id = '', starts_at = '', by = '' } = await c.body<{ block_id?: string; starts_at?: string; by?: string }>()
    if (by !== 'patient' && by !== 'institution') throw bad('Dato inválido: quién reprograma', 'patient o institution')
    const before = { ...a }
    Object.assign(a, { status: 'cancelled', cancel_reason: 'Reprogramada', cancelled_by: by })
    try {
      const requested = by === 'patient' ? new Date().toISOString() : a.requested_at
      const today = bogotaDay(new Date())
      const desired = by === 'patient' && a.desired_date < today ? today : a.desired_date
      const n = book(a.patient_id, block_id, starts_at, a.channel, desired, requested, a.id)
      return { status: 201, body: apptOut(n) }
    } catch (e) {
      Object.assign(a, before)
      throw e
    }
  }
  if (is('POST', '/v1/appointments/:id/attendance')) {
    c.need('admissions.manage')
    const a = lockBooked(at(2))
    const { status = '' } = await c.body<{ status?: string }>()
    if (status !== 'attended' && status !== 'no_show') throw bad('Dato inválido: asistencia', 'attended o no_show')
    if (Date.now() < Date.parse(a.starts_at) - 30 * 60000) throw c.error(409, 'Todavía no es la hora de la cita', 'La asistencia se marca desde media hora antes')
    a.status = status
    c.record('scheduling.attendance', 'appointment', a.id, a.patient_id)
    return { status: 200, body: apptOut(a) }
  }
  if (is('GET', '/v1/patients/:id/appointments')) {
    c.need('patients.read')
    if (!c.patient(at(2))) throw notFound()
    const ids = new Set(siteBlocks().map((b) => b.id))
    c.record('scheduling.read', 'patient', at(2), at(2))
    const list = db.appointments.filter((a) => a.patient_id === at(2) && ids.has(a.block_id))
    return { status: 200, body: list.sort((a, b) => a.starts_at.localeCompare(b.starts_at)).map(apptOut) }
  }
  if (is('POST', '/v1/unmet-demand')) {
    c.need('admissions.manage')
    const i = await c.body<{ patient_id?: string; service_id?: string; channel?: string; desired_date?: string }>()
    if (!['in_person', 'phone', 'web'].includes(i.channel ?? '')) throw bad('Dato inválido: canal', 'in_person, phone o web')
    if (!DATE.test(i.desired_date ?? '')) throw bad('Dato inválido: fecha deseada', 'Formato AAAA-MM-DD')
    if (!c.patient(i.patient_id ?? '')) throw bad('Dato inválido: paciente', 'No existe')
    if (!db.services.some((s) => s.id === i.service_id && s.site_id === site)) throw bad('Dato inválido: servicio', 'No existe en la sede')
    const u: Unmet = { id: db.id(), site_id: site, service_id: i.service_id!, patient_id: i.patient_id!, channel: i.channel!, desired_date: i.desired_date!, recorded_at: new Date().toISOString() }
    db.unmet.push(u)
    c.record('scheduling.unmet', 'unmet_demand', u.id, u.patient_id)
    return { status: 204 }
  }
  if (is('GET', '/v1/reports/appointment-opportunity')) {
    c.need('admissions.manage')
    const month = q('month')
    if (!/^\d{4}-\d{2}$/.test(month)) throw bad('Dato inválido: mes', 'Formato AAAA-MM')
    const inMonth = (iso: string) => bogotaDay(iso).startsWith(month)
    return {
      status: 200,
      body: db.services
        .filter((s) => s.site_id === site)
        .sort((a, b) => a.name.localeCompare(b.name))
        .map((s) => {
          const blocks = db.blocks.filter((b) => b.service_id === s.id)
          const ids = new Set(blocks.map((b) => b.id))
          const appts = db.appointments.filter((a) => ids.has(a.block_id) && inMonth(a.booked_at))
          const fromReq = appts.map((a) => dayDiff(bogotaDay(a.starts_at), bogotaDay(a.requested_at)))
          const fromDes = appts.map((a) => dayDiff(bogotaDay(a.starts_at), a.desired_date))
          const sum = (x: number[]) => x.reduce((p, n) => p + n, 0)
          const n = appts.length
          return {
            service_id: s.id, service_name: s.name, assigned: n, days_from_request: sum(fromReq), days_from_desired: sum(fromDes),
            avg_days_from_request: n ? sum(fromReq) / n : null, avg_days_from_desired: n ? sum(fromDes) / n : null,
            min_days: n ? Math.min(...fromReq) : null, max_days: n ? Math.max(...fromReq) : null,
            hours_offered: sum(blocks.filter((b) => !b.cancelled && inMonth(b.starts_at)).map((b) => (Date.parse(b.ends_at) - Date.parse(b.starts_at)) / 36e5)),
            attended: appts.filter((a) => a.status === 'attended').length,
            no_show: appts.filter((a) => a.status === 'no_show').length,
            cancelled_by_patient: appts.filter((a) => a.status === 'cancelled' && a.cancelled_by === 'patient').length,
            cancelled_by_institution: appts.filter((a) => a.status === 'cancelled' && a.cancelled_by === 'institution').length,
            unmet: db.unmet.filter((u) => u.service_id === s.id && inMonth(u.recorded_at)).length,
          }
        }),
    }
  }
  return undefined
}
