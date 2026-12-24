import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { Link } from 'react-router'
import { api, unwrap } from '../api/client'
import { t } from '../i18n'
import { ErrorBox, Field, Loading, PageHead } from '../ui/ui'

const PAGE = 25

export function UsersPage() {
  const [offset, setOffset] = useState(0)
  const [adding, setAdding] = useState(false)
  const users = useQuery({
    queryKey: ['users', offset],
    placeholderData: keepPreviousData,
    queryFn: async () => unwrap(await api.GET('/v1/users', { params: { query: { limit: PAGE, offset } } })),
  })
  const total = users.data?.total ?? 0

  return (
    <section>
      <PageHead title={t('Personal')}
        actions={!adding && <button type="button" className="primary" onClick={() => setAdding(true)}>{t('Crear cuenta')}</button>} />
      {adding && <NewUser onDone={() => setAdding(false)} />}
      <ErrorBox error={users.error} />
      {users.isPending ? (
        <Loading />
      ) : (
        <>
          <table>
            <thead>
              <tr>
                <th scope="col">{t('Nombre')}</th>
                <th scope="col">{t('Correo')}</th>
                <th scope="col">{t('Estado')}</th>
                <th scope="col">{t('Segundo factor')}</th>
              </tr>
            </thead>
            <tbody>
              {users.data?.items.map((u) => (
                <tr key={u.id}>
                  <td>
                    <Link to={`/admin/users/${u.id}`}>{u.full_name}</Link>
                  </td>
                  <td>{u.email}</td>
                  <td>{!u.active ? t('Inactiva') : u.locked ? t('Bloqueada por intentos') : t('Activa')}</td>
                  <td>{u.mfa_enrolled ? t('Configurado') : t('Pendiente')}</td>
                </tr>
              ))}
            </tbody>
          </table>
          <nav className="pager" aria-label={t('Páginas')}>
            <button type="button" disabled={offset === 0} onClick={() => setOffset(Math.max(0, offset - PAGE))}>
              {t('Anterior')}
            </button>
            <span>{t('{from}–{to} de {total}', { from: total === 0 ? 0 : offset + 1, to: Math.min(offset + PAGE, total), total })}</span>
            <button type="button" disabled={offset + PAGE >= total} onClick={() => setOffset(offset + PAGE)}>
              {t('Siguiente')}
            </button>
          </nav>
        </>
      )}
    </section>
  )
}

function NewUser({ onDone }: { onDone: () => void }) {
  const client = useQueryClient()
  const [email, setEmail] = useState('')
  const [name, setName] = useState('')
  const [password, setPassword] = useState('')
  const create = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/users', { body: { email: email.trim(), full_name: name.trim(), password } })),
    onSuccess: () => {
      setPassword('')
      void client.invalidateQueries({ queryKey: ['users'] })
      onDone()
    },
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    create.mutate()
  }
  return (
    <form className="panel" onSubmit={submit} aria-label={t('Crear cuenta')}>
      <h2>{t('Crear cuenta')}</h2>
      <p className="hint">{t('La cuenta nace sin roles. Entrega la contraseña inicial por un canal seguro; el segundo factor se configura en la primera entrada.')}</p>
      <div className="row">
        <Field label={t('Nombre completo')}>
          <input required minLength={2} maxLength={200} value={name} onChange={(e) => setName(e.target.value)} />
        </Field>
        <Field label={t('Correo')}>
          <input type="email" required value={email} onChange={(e) => setEmail(e.target.value)} />
        </Field>
        <Field label={t('Contraseña inicial')} hint={t('Mínimo 12 caracteres')}>
          <input type="password" autoComplete="new-password" required minLength={12} maxLength={128} value={password}
            onChange={(e) => setPassword(e.target.value)} />
        </Field>
      </div>
      <ErrorBox error={create.error} />
      <div className="actions">
        <button type="submit" className="primary" disabled={create.isPending}>
          {t('Crear cuenta')}
        </button>
        <button type="button" onClick={onDone}>
          {t('Cancelar')}
        </button>
      </div>
    </form>
  )
}
