// Triage de urgencias en la demo, con las reglas del servidor
// (internal/modules/encounters/triage.go): cinco categorías (Res. 5596 de
// 2015), la II hasta 30 minutos, tiempos de la sede para III a V, quien
// clasifica entra al equipo y una clasificación no se cambia: se reclasifica.

export interface DemoVitals {
  heart_rate?: number | null
  resp_rate?: number | null
  systolic_mmhg?: number | null
  diastolic_mmhg?: number | null
  temperature_c?: number | null
  spo2?: number | null
  pain?: number | null
  glasgow?: number | null
}
export interface DemoTriage {
  id: string
  encounter_id: string
  level: number
  reason: string
  vitals: DemoVitals
  classified_by: string
  classified_at: string
  supersedes: string | null
}

export interface DemoTargets {
  level3_minutes: number
  level4_minutes: number
  level5_minutes: number
  updated_at: string
}

interface EncounterLike {
  id: string
  admission_number: string
  patient_id: string
  site_id: string
  scope: string
  status: string
  opened_at: string
  attended_at?: string | null
  team: { user_id: string; role: string }[]
}

export interface EmergencyCtx {
  db: { triage: DemoTriage[]; triageTargets: Map<string, DemoTargets>; encounters: EncounterLike[] }
  site: string
  me: string
  is: (method: string, pattern: string) => boolean
  at: (i: number) => string
  q: (name: string) => string
  body: <T>() => Promise<T>
  need: (permission: string) => void
  can: (permission: string) => boolean
  /** Atención de la sede, o 404. */
  encounter: (id: string) => EncounterLike
  /** Relación de cuidado: 404 si no hay (como el servidor, la atención "no existe"). */
  care: (patientId: string) => boolean
  record: (action: string, type: string, id: string | null, patient: string | null) => void
  encounterOut: (e: EncounterLike) => unknown
  name: (userId: string) => string
  siteExists: (id: string) => boolean
  patient: (id: string) => unknown
  error: (status: number, title: string, detail?: string) => Error
}

type Out = { status: number; body?: unknown } | null

const VITALS: [keyof DemoVitals, string, number, number][] = [
  ['heart_rate', 'Frecuencia cardiaca', 20, 250], ['resp_rate', 'Frecuencia respiratoria', 4, 80],
  ['systolic_mmhg', 'Presión sistólica', 40, 300], ['diastolic_mmhg', 'Presión diastólica', 20, 200],
  ['spo2', 'Saturación de oxígeno', 50, 100], ['pain', 'Dolor', 0, 10], ['glasgow', 'Glasgow', 3, 15],
]

/** Minutos permitidos por categoría: I inmediata, II 30 (art. 5); III a V los de la sede. */
export function targetFor(level: number, t: DemoTargets | undefined): number | null {
  if (level === 1) return 0
  if (level === 2) return 30
  if (!t) return null
  return ({ 3: t.level3_minutes, 4: t.level4_minutes, 5: t.level5_minutes } as Record<number, number>)[level] ?? null
}

export async function emergency(c: EmergencyCtx): Promise<Out> {
  const { db, is, at } = c
  const bad = (title: string, detail = '') => c.error(400, title, detail)
  const now = () => new Date().toISOString()
  const out = (t: DemoTriage) => ({ ...t, classified_by_name: c.name(t.classified_by) })
  // Se guardan en orden: la última agregada es la vigente.
  const current = (encounterId: string) => db.triage.filter((t) => t.encounter_id === encounterId).reverse()

  if (is('POST', '/v1/encounters/:id/triage')) {
    c.need('emergency.triage')
    const e = c.encounter(at(2))
    const { level, reason = '', vitals = {} } = await c.body<{ level: number; reason: string; vitals?: DemoVitals }>()
    if (!Number.isInteger(level) || level < 1 || level > 5) throw bad('Categoría de triage inválida', 'De I a V (Resolución 5596 de 2015)')
    const r = reason.trim()
    if (r.length < 3 || r.length > 500) throw bad('Escribe el motivo de consulta', 'Entre 3 y 500 caracteres')
    for (const [k, name, min, max] of VITALS) {
      const v = vitals[k]
      if (v != null && (v < min || v > max)) throw bad(`${name} fuera de rango`)
    }
    const temp = vitals.temperature_c
    if (temp != null && (temp < 30 || temp > 45)) throw bad('Temperatura fuera de rango', 'Entre 30 y 45 °C')
    if (vitals.systolic_mmhg != null && vitals.diastolic_mmhg != null && vitals.diastolic_mmhg >= vitals.systolic_mmhg)
      throw bad('La presión diastólica debe ser menor que la sistólica')
    if (e.scope !== 'emergency') throw c.error(409, 'El triage es solo para urgencias')
    if (e.status !== 'open') throw c.error(409, 'La atención no está abierta')
    if (e.attended_at) throw c.error(409, 'El paciente ya está en consulta médica', 'El triage se reclasifica mientras espera')
    const previous = current(e.id)[0] ?? null
    const t: DemoTriage = {
      id: crypto.randomUUID(), encounter_id: e.id, level, reason: r,
      vitals: { ...Object.fromEntries(VITALS.map(([k]) => [k, vitals[k] ?? null])), temperature_c: temp == null ? null : Math.round(temp * 10) / 10 },
      classified_by: c.me, classified_at: now(), supersedes: previous?.id ?? null,
    }
    db.triage.push(t)
    if (!e.team.some((m) => m.user_id === c.me)) e.team.push({ user_id: c.me, role: 'triage' })
    c.record(previous ? 'encounters.retriage' : 'encounters.triage', 'triage', t.id, e.patient_id)
    return { status: 201, body: out(t) }
  }
  if (is('GET', '/v1/encounters/:id/triage')) {
    c.need('clinical.read')
    const e = c.encounter(at(2))
    if (!c.care(e.patient_id)) throw c.error(404, 'No encontrado')
    c.record('encounters.triage_read', 'encounter', e.id, e.patient_id)
    return { status: 200, body: current(e.id).map(out) }
  }
  if (is('POST', '/v1/encounters/:id/attend')) {
    c.need('clinical.write')
    const e = c.encounter(at(2))
    if (e.scope !== 'emergency' || e.status !== 'open') throw c.error(409, 'Solo una atención de urgencias abierta')
    if (current(e.id).length === 0) throw c.error(409, 'Primero se clasifica en triage')
    if (e.attended_at) throw c.error(409, 'La consulta ya comenzó')
    e.attended_at = now()
    if (!e.team.some((m) => m.user_id === c.me)) e.team.push({ user_id: c.me, role: 'consultant' })
    c.record('encounters.attend', 'encounter', e.id, e.patient_id)
    return { status: 200, body: c.encounterOut(e) }
  }
  if (is('GET', '/v1/emergency/queue')) {
    c.need('emergency.triage')
    const targets = db.triageTargets.get(c.site)
    const t = Date.now()
    const rows = db.encounters
      .filter((e) => e.site_id === c.site && e.scope === 'emergency' && e.status === 'open' && !e.attended_at)
      .map((e) => {
        const last = current(e.id)[0]
        const since = last?.classified_at ?? e.opened_at
        const waiting = Math.floor((t - new Date(since).getTime()) / 60000)
        const target = last ? targetFor(last.level, targets) : null
        return {
          encounter_id: e.id, admission_number: e.admission_number, patient: c.patient(e.patient_id), arrived_at: e.opened_at,
          level: last?.level ?? null, classified_at: last?.classified_at ?? null, waiting_minutes: waiting, target_minutes: target,
          overdue: target !== null && t - new Date(since).getTime() > target * 60000,
        }
      })
      .sort((a, b) => (a.level ?? 0) - (b.level ?? 0) || b.waiting_minutes - a.waiting_minutes)
    c.record('encounters.emergency_queue', 'site', c.site, null)
    return { status: 200, body: rows }
  }
  if (is('GET', '/v1/emergency/targets')) {
    c.need('patients.read')
    const x = db.triageTargets.get(c.site)
    return { status: 200, body: { site_id: c.site, level3_minutes: x?.level3_minutes ?? null, level4_minutes: x?.level4_minutes ?? null,
      level5_minutes: x?.level5_minutes ?? null, updated_at: x?.updated_at ?? null } }
  }
  if (is('GET', '/v1/sites/:id/triage-targets')) {
    c.need('sites.manage')
    if (!c.siteExists(at(2))) throw c.error(404, 'No encontrado')
    const x = db.triageTargets.get(at(2))
    return { status: 200, body: { site_id: at(2), level3_minutes: x?.level3_minutes ?? null, level4_minutes: x?.level4_minutes ?? null,
      level5_minutes: x?.level5_minutes ?? null, updated_at: x?.updated_at ?? null } }
  }
  if (is('PUT', '/v1/sites/:id/triage-targets')) {
    c.need('sites.manage')
    const site_id = at(2)
    if (!c.siteExists(site_id)) throw c.error(404, 'No encontrado')
    const { level3_minutes: l3, level4_minutes: l4, level5_minutes: l5 } =
      await c.body<{ level3_minutes: number; level4_minutes: number; level5_minutes: number }>()
    if ([l3, l4, l5].some((m) => !Number.isInteger(m) || m < 1 || m > 1440)) throw bad('Tiempo fuera de rango', 'Entre 1 y 1440 minutos')
    if (l3 > l4 || l4 > l5) throw bad('Los tiempos van de menor a mayor', 'III ≤ IV ≤ V: a menor riesgo, más espera')
    const x = { level3_minutes: l3, level4_minutes: l4, level5_minutes: l5, updated_at: now() }
    db.triageTargets.set(site_id, x)
    c.record('encounters.triage_targets', 'site', site_id, null)
    return { status: 200, body: { site_id, ...x } }
  }
  if (is('GET', '/v1/emergency/times')) {
    c.need('reports.aggregate')
    const site = c.q('site_id')
    const from = new Date(`${c.q('from')}T05:00:00Z`).getTime()
    const to = new Date(`${c.q('to')}T05:00:00Z`).getTime() + 86400000
    if (!site || Number.isNaN(from) || Number.isNaN(to) || to <= from) throw bad('Periodo inválido', 'from y to en AAAA-MM-DD')
    const targets = db.triageTargets.get(site)
    const out = [1, 2, 3, 4, 5].map((level) => {
      const rows = db.encounters.filter((e) => {
        const opened = new Date(e.opened_at).getTime()
        return e.site_id === site && e.scope === 'emergency' && opened >= from && opened < to && current(e.id)[0]?.level === level
      })
      if (rows.length === 0) return { level, count: 0, arrival_to_triage_minutes: null, triage_to_attention_minutes: null, within_target: null }
      const min = (a: string, b: string) => (new Date(b).getTime() - new Date(a).getTime()) / 60000
      const r1 = (x: number) => Math.round(x * 10) / 10
      const first = (e: EncounterLike) => current(e.id).at(-1)!.classified_at
      const attended = rows.filter((e) => e.attended_at)
      const target = targetFor(level, targets)
      const waits = attended.map((e) => min(current(e.id)[0]!.classified_at, e.attended_at!))
      return {
        level, count: rows.length,
        arrival_to_triage_minutes: r1(rows.reduce((s, e) => s + min(e.opened_at, first(e)), 0) / rows.length),
        triage_to_attention_minutes: attended.length ? r1(waits.reduce((s, w) => s + w, 0) / attended.length) : null,
        within_target: target !== null && attended.length ? Math.round((waits.filter((w) => w <= target).length / attended.length) * 100) / 100 : null,
      }
    })
    return { status: 200, body: out }
  }
  return null
}
