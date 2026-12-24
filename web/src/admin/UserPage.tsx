import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { useParams } from 'react-router'
import { api, ok, unwrap, type Schemas } from '../api/client'
import { formatDateTime, t } from '../i18n'
import { Empty, ErrorBox, Field, Loading, PageHead } from '../ui/ui'
import { roleLabel } from './roles'

type Role = Schemas['Role']

export function UserPage() {
  const { id = '' } = useParams()
  const client = useQueryClient()
  const user = useQuery({
    queryKey: ['user', id],
    queryFn: async () => unwrap(await api.GET('/v1/users/{id}', { params: { path: { id } } })),
  })
  const roles = useQuery({
    queryKey: ['user', id, 'roles'],
    queryFn: async () => unwrap(await api.GET('/v1/users/{id}/roles', { params: { path: { id } } })),
  })
  const refresh = () => client.invalidateQueries({ queryKey: ['user', id] })
  const toggle = useMutation({
    mutationFn: async (active: boolean) => ok(await api.PATCH('/v1/users/{id}', { params: { path: { id } }, body: { active } })),
    onSuccess: () => {
      void refresh()
      void client.invalidateQueries({ queryKey: ['users'] })
    },
  })
  const revoke = useMutation({
    mutationFn: async (assignment: string) =>
      ok(await api.DELETE('/v1/users/{id}/roles/{assignment}', { params: { path: { id, assignment } } })),
    onSuccess: refresh,
  })

  if (user.isPending) return <Loading />
  if (user.error) return <ErrorBox error={user.error} />
  const u = user.data

  return (
    <section>
      <PageHead title={u.full_name}
        actions={
          <button type="button" disabled={toggle.isPending} onClick={() => toggle.mutate(!u.active)}>
            {u.active ? t('Desactivar cuenta') : t('Activar cuenta')}
          </button>
        } />
      <ErrorBox error={toggle.error} />
      <dl className="facts">
        <dt>{t('Correo')}</dt>
        <dd>{u.email}</dd>
        <dt>{t('Estado')}</dt>
        <dd>{!u.active ? t('Inactiva') : u.locked ? t('Bloqueada por intentos') : t('Activa')}</dd>
        <dt>{t('Segundo factor')}</dt>
        <dd>{u.mfa_enrolled ? t('Configurado') : t('Pendiente')}</dd>
      </dl>

      <h2>{t('Roles por sede')}</h2>
      <ErrorBox error={roles.error ?? revoke.error} />
      {roles.data?.length === 0 && <Empty>{t('Sin roles: la cuenta no puede hacer nada todavía.')}</Empty>}
      {roles.data && roles.data.length > 0 && (
        <table>
          <thead>
            <tr>
              <th scope="col">{t('Sede')}</th>
              <th scope="col">{t('Rol')}</th>
              <th scope="col">{t('Vigencia')}</th>
              <th scope="col">{t('Estado')}</th>
              <th scope="col"><span className="sr-only">{t('Acción')}</span></th>
            </tr>
          </thead>
          <tbody>
            {roles.data.map((a) => (
              <tr key={a.id}>
                <td>{a.site_name}</td>
                <td>{roleLabel(a.role)}</td>
                <td>
                  {formatDateTime(a.starts_at)} → {a.ends_at ? formatDateTime(a.ends_at) : t('sin fin')}
                </td>
                <td>{a.active ? t('Vigente') : t('Programado o vencido')}</td>
                <td>
                  <button type="button" className="link" disabled={revoke.isPending} onClick={() => revoke.mutate(a.id)}>
                    {t('Revocar')}
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      <Grant userId={id} onDone={refresh} />
    </section>
  )
}

function Grant({ userId, onDone }: { userId: string; onDone: () => void }) {
  const catalog = useQuery({ queryKey: ['roles'], queryFn: async () => unwrap(await api.GET('/v1/roles')), staleTime: Infinity })
  const sites = useQuery({ queryKey: ['sites'], queryFn: async () => unwrap(await api.GET('/v1/sites')) })
  const [role, setRole] = useState<Role>('doctor')
  const [site, setSite] = useState('')
  const [ends, setEnds] = useState('')
  const grant = useMutation({
    mutationFn: async () =>
      unwrap(await api.POST('/v1/users/{id}/roles', {
        params: { path: { id: userId } },
        body: { role, site_id: site, ends_at: ends ? new Date(`${ends}T23:59:59`).toISOString() : null },
      })),
    onSuccess: () => {
      setEnds('')
      onDone()
    },
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    grant.mutate()
  }
  const permissions = catalog.data?.find((r) => r.role === role)?.permissions ?? []
  return (
    <form className="panel" onSubmit={submit} aria-label={t('Asignar rol')}>
      <h2>{t('Asignar rol')}</h2>
      <div className="row">
        <Field label={t('Rol')}>
          <select value={role} onChange={(e) => setRole(e.target.value as Role)}>
            {catalog.data?.map((r) => (
              <option key={r.role} value={r.role}>
                {roleLabel(r.role)}
              </option>
            ))}
          </select>
        </Field>
        <Field label={t('Sede')}>
          <select required value={site} onChange={(e) => setSite(e.target.value)}>
            <option value="">{t('Elige…')}</option>
            {sites.data?.filter((s) => s.active).map((s) => (
              <option key={s.id} value={s.id}>
                {s.name}
              </option>
            ))}
          </select>
        </Field>
        <Field label={t('Hasta (opcional)')} hint={t('Para reemplazos o contratos temporales')}>
          <input type="date" value={ends} onChange={(e) => setEnds(e.target.value)} />
        </Field>
      </div>
      <p className="hint">
        {t('Permisos:')} <code>{permissions.join(', ')}</code>
      </p>
      <ErrorBox error={grant.error ?? catalog.error ?? sites.error} />
      <button type="submit" className="primary" disabled={grant.isPending}>
        {t('Asignar rol')}
      </button>
    </form>
  )
}
