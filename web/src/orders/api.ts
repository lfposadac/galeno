import { useQuery } from '@tanstack/react-query'
import { api, siteHeader, unwrap, type Schemas } from '../api/client'
import { useAuth } from '../auth/AuthContext'
import { t } from '../i18n'

export type Order = Schemas['Order']
export type Prescription = Schemas['Prescription']

export function usePatientOrders(patientId: string, enabled = true) {
  const { site } = useAuth()
  return useQuery({
    queryKey: ['orders', site, patientId],
    enabled,
    queryFn: async () => unwrap(await api.GET('/v1/patients/{id}/orders', { params: { header: siteHeader(), path: { id: patientId } } })),
  })
}

export function usePatientPrescriptions(patientId: string, enabled = true) {
  const { site } = useAuth()
  return useQuery({
    queryKey: ['prescriptions', site, patientId],
    enabled,
    queryFn: async () => unwrap(await api.GET('/v1/patients/{id}/prescriptions', { params: { header: siteHeader(), path: { id: patientId } } })),
  })
}

export const routes = ['oral', 'sublingual', 'topical', 'inhaled', 'intravenous', 'intramuscular', 'subcutaneous', 'rectal', 'vaginal', 'ophthalmic', 'otic', 'nasal'] as const

export const routeLabel = (r: string) =>
  ({
    oral: t('Oral'), sublingual: t('Sublingual'), topical: t('Tópica'), inhaled: t('Inhalada'), intravenous: t('Intravenosa'),
    intramuscular: t('Intramuscular'), subcutaneous: t('Subcutánea'), rectal: t('Rectal'), vaginal: t('Vaginal'),
    ophthalmic: t('Oftálmica'), otic: t('Ótica'), nasal: t('Nasal'),
  })[r] ?? r

export const priorityLabel = (p: string) => (p === 'urgent' ? t('Urgente') : t('Rutinaria'))
