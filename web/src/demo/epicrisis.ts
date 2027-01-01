// Epicrisis en la demo, con las reglas del servidor (internal/modules/records/epicrisis.go).
import type { Note } from './server'

export const EPICRISIS_SECTIONS = new Set(['reason', 'current_illness', 'history', 'review_of_systems', 'physical_exam', 'vital_signs',
  'conduct', 'course', 'results', 'therapy_justification', 'discharge_plan'])

const REQUIRED: [string, string][] = [
  ['reason', 'el motivo de consulta'], ['current_illness', 'la enfermedad actual'], ['history', 'los antecedentes'],
  ['review_of_systems', 'la revisión por sistemas'], ['physical_exam', 'el examen físico'], ['vital_signs', 'los signos vitales'],
  ['conduct', 'la conducta'], ['discharge_plan', 'el plan de manejo ambulatorio'],
]

type Discharge = NonNullable<Note['discharge']>

export function checkDischarge(d: Note['discharge'], bad: (title: string, detail?: string) => Error): Discharge | null {
  if (!d) return null
  if (d.condition !== 'alive' && d.condition !== 'dead') throw bad('Condición al egreso inválida', 'alive o dead')
  const days = d.incapacity_days ?? null
  if (days !== null && (!Number.isInteger(days) || days < 1 || days > 180)) throw bad('Días de incapacidad inválidos', 'Entre 1 y 180')
  if (d.condition === 'dead' && days !== null) throw bad('Un egreso por fallecimiento no lleva incapacidad')
  return { condition: d.condition, incapacity_days: days }
}

export function epicrisisMissing(n: Note): string[] {
  const missing = REQUIRED.filter(([k]) => !n.content[k]?.trim()).map(([, label]) => label)
  if (!n.diagnoses.some((d) => d.role === 'principal')) missing.push('el diagnóstico principal de egreso')
  if (!n.discharge) missing.push('la condición al egreso')
  return missing
}

/** Por qué no se puede cerrar la atención, o null si se puede. */
export function closeBlocked(notes: Note[], encounterId: string, scope: string): [string, string] | null {
  const mine = notes.filter((n) => n.encounter_id === encounterId && n.kind === 'epicrisis')
  if (mine.some((n) => n.status === 'draft')) return ['La epicrisis no está firmada', 'Fírmala antes de cerrar la atención']
  if (scope === 'inpatient' && !mine.some((n) => n.status === 'signed')) return ['Falta la epicrisis', 'Una hospitalización se cierra con la epicrisis firmada']
  return null
}

/** Años cumplidos en una fecha, en la fecha civil de Colombia. */
export function ageAt(birth: string, at: string): number {
  const day = new Date(at).toLocaleDateString('en-CA', { timeZone: 'America/Bogota' })
  const [y, m, d] = day.split('-').map(Number) as [number, number, number]
  const [by, bm, bd] = birth.split('-').map(Number) as [number, number, number]
  return y - by - (m < bm || (m === bm && d < bd) ? 1 : 0)
}
