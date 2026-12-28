import { useQuery } from '@tanstack/react-query'
import { api, siteHeader, unwrap, type Schemas } from '../api/client'
import { useAuth } from '../auth/AuthContext'
import { t } from '../i18n'

export type Appointment = Schemas['Appointment']

export function useServices() {
  const { site } = useAuth()
  return useQuery({
    queryKey: ['services', site],
    queryFn: async () => unwrap(await api.GET('/v1/services', { params: { header: siteHeader() } })),
  })
}

export function useRooms() {
  const { site } = useAuth()
  return useQuery({
    queryKey: ['rooms', site],
    queryFn: async () => unwrap(await api.GET('/v1/rooms', { params: { header: siteHeader() } })),
  })
}

export const statusLabel = (s: Appointment['status']) =>
  ({ booked: t('Asignada'), attended: t('Asistió'), no_show: t('No asistió'), cancelled: t('Cancelada') })[s]

export const channelLabel = (c: Schemas['AppointmentChannel']) =>
  ({ in_person: t('Presencial'), phone: t('Teléfono'), web: t('Web') })[c]

export const partyLabel = (p: Schemas['CancelParty']) => ({ patient: t('el paciente'), institution: t('la institución') })[p]

export const weekdayLabels = () => [t('Lun'), t('Mar'), t('Mié'), t('Jue'), t('Vie'), t('Sáb'), t('Dom')]

/** Suma días a una fecha civil AAAA-MM-DD. */
export function addDays(date: string, n: number): string {
  const d = new Date(`${date}T12:00:00Z`)
  d.setUTCDate(d.getUTCDate() + n)
  return d.toISOString().slice(0, 10)
}
