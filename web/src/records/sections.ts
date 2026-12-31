import { t } from '../i18n'

export type Kind = 'consultation' | 'evolution' | 'nursing'
export type Section =
  | 'reason' | 'current_illness' | 'history' | 'review_of_systems' | 'vital_signs'
  | 'physical_exam' | 'analysis' | 'plan' | 'nursing_note'

/** Secciones de cada tipo de nota, en el orden en que se escriben. */
export const sectionsOf: Record<Kind, Section[]> = {
  consultation: ['reason', 'current_illness', 'history', 'review_of_systems', 'vital_signs', 'physical_exam', 'analysis', 'plan'],
  evolution: ['vital_signs', 'physical_exam', 'analysis', 'plan'],
  nursing: ['vital_signs', 'nursing_note'],
}

/** Permiso que exige escribir cada tipo (records/service.go). */
export const permissionOf: Record<Kind, string> = {
  consultation: 'clinical.write',
  evolution: 'clinical.write',
  nursing: 'nursing.write',
}

export const kindLabel = (k: Kind) =>
  ({ consultation: t('Consulta'), evolution: t('Evolución'), nursing: t('Nota de enfermería') })[k]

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
  })[s] ?? s

export const diagnosisType = (d: string) =>
  ({ presumptive: t('Impresión diagnóstica'), confirmed_new: t('Confirmado nuevo'), confirmed_repeat: t('Confirmado repetido') })[d] ?? d

export const scopeLabel = (s: string) =>
  ({ outpatient: t('Consulta externa'), emergency: t('Urgencias'), inpatient: t('Hospitalización') })[s] ?? s

export const teamRoleLabel = (r: string) =>
  ({ attending: t('Tratante'), consultant: t('Interconsultante'), nursing: t('Enfermería'), support: t('Apoyo'), triage: t('Triage') })[r] ?? r
