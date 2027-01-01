// Kárdex en la demo, con las reglas del servidor (internal/modules/records/mar.go):
// la dosis k se programa a la hora de la fórmula más k veces la frecuencia;
// un registro no cambia y una corrección apunta al anterior.
import type { DemoPrescription } from './orders'

export interface DemoAdministration {
  id: string
  prescription_id: string
  line: number
  dose_number: number
  encounter_id: string
  status: 'given' | 'not_given'
  given_at: string | null
  dose_given: string | null
  reason: string | null
  notes: string | null
  recorded_by: string
  recorded_at: string
  supersedes: string | null
  correction_reason: string | null
}

interface EncounterLike {
  id: string
  patient_id: string
  site_id: string
  scope: string
  status: string
  team: { user_id: string }[]
}

export interface KardexCtx {
  db: { prescriptions: DemoPrescription[]; administrations: DemoAdministration[]; encounters: EncounterLike[] }
  site: string
  me: string
  is: (method: string, pattern: string) => boolean
  at: (i: number) => string
  q: (name: string) => string
  body: <T>() => Promise<T>
  need: (permission: string) => void
  /** Relación de cuidado; lanza 403 si no hay (como la historia). */
  readable: (patientId: string) => void
  record: (action: string, type: string, id: string | null, patient: string | null) => void
  name: (userId: string) => string
  error: (status: number, title: string, detail?: string) => Error
}

const HOUR = 3_600_000
const REASONS = ['refused', 'npo', 'unavailable', 'held', 'absent', 'other']
export const totalDoses = (freq: number, days: number) => Math.ceil((days * 24) / freq)

export async function kardex(c: KardexCtx): Promise<{ status: number; body?: unknown } | null> {
  const { db, is, at } = c
  const bad = (title: string, detail = '') => c.error(400, title, detail)
  const current = (pid: string, line: number, n: number) =>
    db.administrations.find((a) => a.prescription_id === pid && a.line === line && a.dose_number === n && !db.administrations.some((x) => x.supersedes === a.id))
  const out = (a: DemoAdministration) => ({
    id: a.id, status: a.status, given_at: a.given_at, dose_given: a.dose_given, reason: a.reason, notes: a.notes, recorded_by: a.recorded_by,
    recorded_by_name: c.name(a.recorded_by), recorded_at: a.recorded_at, supersedes: a.supersedes, correction_reason: a.correction_reason,
  })

  if (is('POST', '/v1/prescriptions/:id/items/:line/administrations')) {
    c.need('nursing.write')
    const rx = db.prescriptions.find((p) => p.id === at(2) && p.site_id === c.site)
    const line = Number(at(4))
    const item = rx?.items.find((i) => i.line === line)
    if (!rx || !item) throw c.error(404, 'No encontrado')
    const e = db.encounters.find((x) => x.id === rx.encounter_id)!
    if (!e.team.some((m) => m.user_id === c.me)) throw c.error(403, 'No estás en el equipo de esta atención', 'Pide a admisiones que te sume al equipo')
    if (e.status !== 'open') throw c.error(409, 'La atención está cerrada')
    if (e.scope !== 'inpatient' && e.scope !== 'emergency') throw c.error(409, 'El kárdex es de hospitalización y urgencias')
    if (rx.cancellation) throw c.error(409, 'La fórmula está anulada')
    const inp = await c.body<{ dose_number: number; status: string; given_at?: string | null; dose_given?: string | null; reason?: string | null; notes?: string | null; correction_reason?: string | null }>()
    const n = inp.dose_number
    if (!Number.isInteger(n) || n < 0 || n >= totalDoses(item.frequency_hours, item.duration_days)) throw bad('Esa dosis no está en el tratamiento')
    const scheduled = new Date(rx.created_at).getTime() + n * item.frequency_hours * HOUR
    const now = Date.now()
    const clean = (x?: string | null) => (x && x.trim() ? x.trim() : null)
    const dose = clean(inp.dose_given)
    const reason = clean(inp.reason)
    const notes = clean(inp.notes)
    const correction = clean(inp.correction_reason)
    if (inp.status === 'given') {
      const g = inp.given_at ? new Date(inp.given_at).getTime() : NaN
      if (Number.isNaN(g)) throw bad('Falta la hora en que se administró', 'given_at')
      if (g > now + 60_000) throw bad('La hora de administración no puede ser futura')
      if (g < scheduled - 2 * HOUR) throw bad('Esa hora es muy anterior a la dosis programada', 'Hasta dos horas antes')
      if (!dose || dose.length > 60) throw bad('Escribe la dosis administrada', 'Hasta 60 caracteres')
      if (reason) throw bad('Una dosis dada no lleva motivo de omisión')
    } else if (inp.status === 'not_given') {
      if (inp.given_at || dose) throw bad('Una dosis no dada no lleva hora ni dosis')
      if (!reason || !REASONS.includes(reason)) throw bad('Elige por qué no se administró', 'refused, npo, unavailable, held, absent u other')
      if (reason === 'other' && !notes) throw bad('Describe el motivo en la nota')
      if (scheduled > now + HOUR && reason !== 'held') throw bad('Esa dosis todavía no toca', 'Solo se puede suspender por orden médica antes de su hora')
    } else throw bad('Estado inválido', 'given o not_given')
    const prev = current(rx.id, line, n)
    if (!prev && correction) throw bad('No hay registro que corregir')
    if (prev && !correction) throw c.error(409, 'Esa dosis ya está registrada', 'Para cambiarla, corrígela con el motivo')
    if (correction && (correction.length < 10 || correction.length > 500)) throw bad('Escribe el motivo de la corrección', 'Entre 10 y 500 caracteres')
    const a: DemoAdministration = {
      id: crypto.randomUUID(), prescription_id: rx.id, line, dose_number: n, encounter_id: e.id, status: inp.status as 'given' | 'not_given',
      given_at: inp.status === 'given' ? new Date(inp.given_at!).toISOString() : null, dose_given: dose, reason, notes,
      recorded_by: c.me, recorded_at: new Date().toISOString(), supersedes: prev?.id ?? null, correction_reason: correction,
    }
    db.administrations.push(a)
    c.record(prev ? 'records.administration_correct' : 'records.administration', 'administration', a.id, e.patient_id)
    return { status: 201, body: out(a) }
  }

  if (is('GET', '/v1/encounters/:id/kardex')) {
    c.need('patients.read')
    const e = db.encounters.find((x) => x.id === at(2) && x.site_id === c.site)
    if (!e) throw c.error(404, 'No encontrado')
    c.readable(e.patient_id)
    const now = Date.now()
    const from = c.q('from') ? new Date(c.q('from')).getTime() : now - 12 * HOUR
    const to = c.q('to') ? new Date(c.q('to')).getTime() : now + 12 * HOUR
    if (Number.isNaN(from) || Number.isNaN(to) || to <= from || to - from > 7 * 24 * HOUR) throw bad('Ventana inválida', 'Hasta 7 días')
    const items = db.prescriptions.filter((p) => p.encounter_id === e.id && !p.cancellation).sort((a, b) => a.created_at.localeCompare(b.created_at))
      .flatMap((p) => p.items.map((i) => {
        const start = new Date(p.created_at).getTime()
        const total = totalDoses(i.frequency_hours, i.duration_days)
        const doses = []
        for (let n = 0; n < total; n++) {
          const s = start + n * i.frequency_hours * HOUR
          if (s < from || s >= to) continue
          const rec = current(p.id, i.line, n)
          const corrections = db.administrations.filter((a) => a.prescription_id === p.id && a.line === i.line && a.dose_number === n && a.supersedes).length
          let state: string
          if (rec) state = rec.status === 'not_given' ? 'not_given' : new Date(rec.given_at!).getTime() - s > HOUR ? 'late' : 'given'
          else state = now < s - HOUR ? 'pending' : now > s + HOUR ? 'overdue' : 'due'
          doses.push({ number: n, scheduled_at: new Date(s).toISOString(), state, record: rec ? out(rec) : null, corrections })
        }
        return {
          prescription_id: p.id, line: i.line, dci: i.dci, concentration: i.concentration, form: i.form, route: i.route, dose: i.dose,
          frequency_hours: i.frequency_hours, duration_days: i.duration_days, starts_at: p.created_at,
          ends_at: new Date(start + i.duration_days * 24 * HOUR).toISOString(), prescriber_name: p.prescriber_name, total_doses: total, doses,
        }
      }))
    return { status: 200, body: items }
  }
  return null
}
