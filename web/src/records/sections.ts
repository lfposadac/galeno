import { t } from '../i18n'

export type Kind = 'consultation' | 'evolution' | 'nursing' | 'epicrisis'
export type Section =
  | 'reason' | 'current_illness' | 'history' | 'review_of_systems' | 'vital_signs'
  | 'physical_exam' | 'analysis' | 'plan' | 'nursing_note'
  | 'conduct' | 'course' | 'results' | 'therapy_justification' | 'discharge_plan'

/** Secciones de cada tipo de nota, en el orden en que se escriben. */
export const sectionsOf: Record<Kind, Section[]> = {
  consultation: ['reason', 'current_illness', 'history', 'review_of_systems', 'vital_signs', 'physical_exam', 'analysis', 'plan'],
  evolution: ['vital_signs', 'physical_exam', 'analysis', 'plan'],
  nursing: ['vital_signs', 'nursing_note'],
  // Numeral 2.2 del anexo técnico 1 de la Res. 2284 de 2023 (sustituido por la Res. 1885 de 2024).
  epicrisis: ['reason', 'current_illness', 'history', 'review_of_systems', 'vital_signs', 'physical_exam', 'conduct', 'course', 'results',
    'therapy_justification', 'discharge_plan'],
}

/** Secciones de la epicrisis que pueden quedar vacías: el anexo las pide solo si aplican. */
export const optionalEpicrisis: Section[] = ['course', 'results', 'therapy_justification']

/** Permiso que exige escribir cada tipo (records/service.go). */
export const permissionOf: Record<Kind, string> = {
  consultation: 'clinical.write',
  evolution: 'clinical.write',
  nursing: 'nursing.write',
  epicrisis: 'clinical.write',
}

export const kindLabel = (k: Kind) =>
  ({ consultation: t('Consulta'), evolution: t('Evolución'), nursing: t('Nota de enfermería'), epicrisis: t('Epicrisis') })[k]

export const sectionLabel = (s: string) =>
  ({
    reason: t('Motivo de consulta'),
    current_illness: t('Enfermedad actual'),
    history: t('Antecedentes'),
    review_of_systems: t('Revisión por sistemas'),
    vital_signs: t('Signos vitales'),
    physical_exam: t('Examen físico'),
    analysis: t('Análisis'),
    plan: t('Plan'),
    nursing_note: t('Nota de enfermería'),
    conduct: t('Conducta'),
    course: t('Evolución y cambios en el estado de salud'),
    results: t('Interpretación de ayudas diagnósticas'),
    therapy_justification: t('Justificación de la terapéutica'),
    discharge_plan: t('Plan de manejo ambulatorio'),
  })[s] ?? s

export const conditionLabel = (c: string) => ({ alive: t('Vivo'), dead: t('Fallecido') })[c] ?? c

export const diagnosisType = (d: string) =>
  ({ presumptive: t('Impresión diagnóstica'), confirmed_new: t('Confirmado nuevo'), confirmed_repeat: t('Confirmado repetido') })[d] ?? d

export const scopeLabel = (s: string) =>
  ({ outpatient: t('Consulta externa'), emergency: t('Urgencias'), inpatient: t('Hospitalización') })[s] ?? s

export const teamRoleLabel = (r: string) =>
  ({ attending: t('Tratante'), consultant: t('Interconsultante'), nursing: t('Enfermería'), support: t('Apoyo'), triage: t('Triage') })[r] ?? r
