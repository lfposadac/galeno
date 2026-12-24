import { useQuery, useQueryClient } from '@tanstack/react-query'
import { createContext, use, useMemo, useState, useSyncExternalStore, type ReactNode } from 'react'
import { api, setSite, unwrap, type Schemas } from '../api/client'
import { end, isSignedIn, onChange } from '../api/session'

// Permisos que no dependen de la sede (access/roles.go, Scope Anywhere).
const ANYWHERE = new Set([
  'claims.review', 'receivables.manage', 'accounting.manage', 'staff.manage', 'legal.manage',
  'reports.aggregate', 'audit.read', 'users.manage', 'sites.manage',
])

export interface SiteOption {
  id: string
  name: string
}

interface Auth {
  user: Schemas['User']
  sites: SiteOption[]
  site: string
  chooseSite: (id: string) => void
  /** Solo para mostrar u ocultar acciones: el servidor decide. */
  can: (permission: string) => boolean
  signOut: () => Promise<void>
}

const Ctx = createContext<Auth | null>(null)

export function useAuth(): Auth {
  const a = use(Ctx)
  if (!a) throw new Error('useAuth fuera de AuthProvider')
  return a
}

export function useSignedIn(): boolean {
  return useSyncExternalStore(onChange, isSignedIn)
}

export function AuthProvider({ children, loading }: { children: ReactNode; loading: ReactNode }) {
  const client = useQueryClient()
  const me = useQuery({ queryKey: ['me'], queryFn: async () => unwrap(await api.GET('/v1/me')) })
  const roles = useQuery({ queryKey: ['me', 'roles'], queryFn: async () => unwrap(await api.GET('/v1/me/roles')) })
  const catalog = useQuery({ queryKey: ['roles'], queryFn: async () => unwrap(await api.GET('/v1/roles')), staleTime: Infinity })
  const [chosen, setChosen] = useState('')

  const sites = useMemo(() => {
    const seen = new Map<string, string>()
    for (const a of roles.data ?? []) if (a.active) seen.set(a.site_id, a.site_name)
    return [...seen].map(([id, name]) => ({ id, name }))
  }, [roles.data])

  // La sede elegida, o la primera con roles vigentes. Se fija en el cliente de
  // la API durante el render (es una asignación idempotente) para que ninguna
  // consulta hija salga sin X-Site-ID.
  const site = sites.some((s) => s.id === chosen) ? chosen : (sites[0]?.id ?? '')
  setSite(site)

  const value = useMemo<Auth | null>(() => {
    if (!me.data || !roles.data || !catalog.data) return null
    const perms = new Map(catalog.data.map((r) => [r.role, new Set(r.permissions)]))
    const active = roles.data.filter((a) => a.active)
    const atSite = new Set(active.filter((a) => a.site_id === site).flatMap((a) => [...(perms.get(a.role) ?? [])]))
    const anywhere = new Set(active.flatMap((a) => [...(perms.get(a.role) ?? [])]).filter((p) => ANYWHERE.has(p)))
    return {
      user: me.data,
      sites,
      site,
      chooseSite: (id) => {
        setSite(id)
        setChosen(id)
        // Lo que se ve depende de la sede: se vuelve a pedir todo.
        void client.invalidateQueries({ predicate: (q) => q.queryKey[0] !== 'me' && q.queryKey[0] !== 'roles' })
      },
      can: (p) => atSite.has(p) || anywhere.has(p),
      signOut: async () => {
        await end()
        client.clear()
      },
    }
  }, [me.data, roles.data, catalog.data, site, sites, client])

  if (!value) return <>{loading}</>
  return <Ctx value={value}>{children}</Ctx>
}
