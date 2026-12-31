import { useQuery } from '@tanstack/react-query'
import { api, siteHeader, unwrap } from '../api/client'
import { useAuth } from '../auth/AuthContext'

export function useDocumentTypes() {
  const { site } = useAuth()
  return useQuery({
    queryKey: ['document-types', site],
    queryFn: async () => unwrap(await api.GET('/v1/reference/document-types', { params: { header: siteHeader() } })),
    staleTime: Infinity,
  })
}

export const purposes = ['care', 'interoperability', 'contact', 'research', 'photo'] as const
