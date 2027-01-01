import { useQuery } from '@tanstack/react-query'
import { api, siteHeader, unwrap, type Schemas } from '../api/client'
import { useAuth } from '../auth/AuthContext'
import { t } from '../i18n'

export type Surgery = Schemas['Surgery']
export type SurgeryDetail = Schemas['SurgeryDetail']

export function useSurgeryRooms() {
  const { site } = useAuth()
  return useQuery({
    queryKey: ['surgery-rooms', site],
    queryFn: async () => unwrap(await api.GET('/v1/surgery-rooms', { params: { header: siteHeader() } })),
  })
}

export function useSurgeryBoard(date: string) {
  const { site } = useAuth()
  return useQuery({
    queryKey: ['surgeries', site, date],
    queryFn: async () => unwrap(await api.GET('/v1/surgeries', { params: { header: siteHeader(), query: { date } } })),
    refetchInterval: 60_000,
  })
}

export function useSurgery(id: string) {
  const { site } = useAuth()
  return useQuery({
    queryKey: ['surgery', site, id],
    queryFn: async () => unwrap(await api.GET('/v1/surgeries/{id}', { params: { header: siteHeader(), path: { id } } })),
  })
}

export function useEncounterSurgeries(encounterId: string) {
  const { site } = useAuth()
  return useQuery({
    queryKey: ['surgeries', site, 'encounter', encounterId],
    queryFn: async () => unwrap(await api.GET('/v1/encounters/{id}/surgeries', { params: { header: siteHeader(), path: { id: encounterId } } })),
  })
}

export const surgeryStatusLabel = (s: string) =>
  ({ scheduled: t('Programada'), in_progress: t('En sala'), completed: t('Cumplida'), cancelled: t('Cancelada') })[s] ?? s

export const surgeryRoleLabel = (r: string) =>
  ({ surgeon: t('Cirujano'), assistant: t('Ayudante'), anesthesiologist: t('Anestesiólogo'), instrument: t('Instrumentación'),
    circulating: t('Circulante') })[r] ?? r

export const priorityLabel = (p: string) => ({ elective: t('Programada'), urgent: t('Urgente'), emergency: t('Emergencia') })[p] ?? p

export const techniqueLabel = (x: string) => ({ local: t('Local'), regional: t('Regional'), general: t('General') })[x] ?? x
