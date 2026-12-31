import { t } from '../i18n'

export const careTypeLabel = (c: string) =>
  ({
    adult: t('Hospitalización adultos'),
    pediatric: t('Hospitalización pediátrica'),
    obstetric: t('Obstetricia'),
    neonatal_basic: t('Cuidado básico neonatal'),
    intermediate_adult: t('Cuidado intermedio adultos'),
    intensive_adult: t('Cuidado intensivo adultos'),
    intermediate_pediatric: t('Cuidado intermedio pediátrico'),
    intensive_pediatric: t('Cuidado intensivo pediátrico'),
    intermediate_neonatal: t('Cuidado intermedio neonatal'),
    intensive_neonatal: t('Cuidado intensivo neonatal'),
    mental_health: t('Salud mental'),
    emergency_observation: t('Observación de urgencias'),
  })[c] ?? c

export const CARE_TYPES = ['adult', 'pediatric', 'obstetric', 'neonatal_basic', 'intermediate_adult', 'intensive_adult', 'intermediate_pediatric',
  'intensive_pediatric', 'intermediate_neonatal', 'intensive_neonatal', 'mental_health', 'emergency_observation'] as const

export const complexityLabel = (c: string) => ({ low: t('Baja complejidad'), medium: t('Mediana complejidad'), high: t('Alta complejidad') })[c] ?? c

export const bedStateLabel = (s: string) =>
  ({ available: t('Disponible'), occupied: t('Ocupada'), cleaning: t('En desinfección'), maintenance: t('En mantenimiento') })[s] ?? s
