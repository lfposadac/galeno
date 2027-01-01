import { useQuery } from '@tanstack/react-query'
import { api, siteHeader, unwrap, type Schemas } from '../api/client'
import { useAuth } from '../auth/AuthContext'

export type Accident = Schemas['AccidentEvent']
export type AccidentInput = Schemas['AccidentInput']
export type Person = Schemas['AccidentPerson']

/** Listas del Formulario Único de Reclamación, por nombre de lista. */
export function useFurCodes() {
  const { site } = useAuth()
  return useQuery({
    queryKey: ['fur-codes', site],
    staleTime: 60 * 60_000,
    queryFn: async () => {
      const list = unwrap(await api.GET('/v1/reference/fur-codes', { params: { header: siteHeader() } }))
      const out: Record<string, { code: string; name: string }[]> = {}
      for (const c of list) (out[c.list] ??= []).push({ code: c.code, name: c.name })
      return out
    },
  })
}
