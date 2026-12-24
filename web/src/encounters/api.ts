import { useQuery } from '@tanstack/react-query'
import { api, siteHeader, unwrap } from '../api/client'
import { useAuth } from '../auth/AuthContext'

export function useEncounter(id: string) {
  const { site } = useAuth()
  return useQuery({
    queryKey: ['encounter', site, id],
    queryFn: async () => unwrap(await api.GET('/v1/encounters/{id}', { params: { header: siteHeader(), path: { id } } })),
  })
}

export function useClinicians(enabled: boolean) {
  const { site } = useAuth()
  return useQuery({
    queryKey: ['clinicians', site],
    enabled,
    queryFn: async () => unwrap(await api.GET('/v1/clinicians', { params: { header: siteHeader() } })),
  })
}

/** Notas visibles del paciente: firmadas y borradores propios. */
export function useRecord(patientId: string, enabled = true) {
  const { site } = useAuth()
  return useQuery({
    queryKey: ['record', site, patientId],
    enabled,
    queryFn: async () => unwrap(await api.GET('/v1/patients/{id}/record', { params: { header: siteHeader(), path: { id: patientId } } })),
  })
}
