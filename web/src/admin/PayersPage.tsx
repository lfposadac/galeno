import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { api, siteHeader, unwrap, type Schemas } from '../api/client'
import { useAuth } from '../auth/AuthContext'
import { t } from '../i18n'
import { ErrorBox, Field, Loading, PageHead } from '../ui/ui'

type Kind = Schemas['PayerKind']

const kinds: { value: Kind; label: () => string }[] = [
  { value: 'eps', label: () => t('EPS') },
  { value: 'adapted', label: () => t('Entidad adaptada') },
  { value: 'arl', label: () => t('ARL') },
  { value: 'soat', label: () => t('Aseguradora SOAT') },
  { value: 'voluntary', label: () => t('Plan voluntario de salud') },
  { value: 'territorial', label: () => t('Entidad territorial') },
  { value: 'other', label: () => t('Otra') },
]
const kindLabel = (k: Kind) => kinds.find((x) => x.value === k)?.label() ?? k

// Entidades responsables de pago. Las registra facturación con el código que
// les asignó la Superintendencia de Salud; no se borran, se desactivan.
export function PayersPage() {
  const { site, can } = useAuth()
  const client = useQueryClient()
  const params = { header: siteHeader() }
  const key = ['payers', site]
  const payers = useQuery({ queryKey: key, queryFn: async () => unwrap(await api.GET('/v1/payers', { params })) })
  const [code, setCode] = useState('')
  const [name, setName] = useState('')
  const [kind, setKind] = useState<Kind>('eps')
  const done = () => client.invalidateQueries({ queryKey: key })
  const create = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/payers', { params, body: { code: code.trim().toUpperCase(), name: name.trim(), kind } })),
    onSuccess: () => {
      setCode('')
      setName('')
      void done()
    },
  })
  const toggle = useMutation({
    mutationFn: async (p: { id: string; active: boolean }) =>
      unwrap(await api.PUT('/v1/payers/{id}', { params: { ...params, path: { id: p.id } }, body: { active: p.active } })),
    onSuccess: () => void done(),
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    create.mutate()
  }
  const manage = can('billing.manage')

  return (
    <section>
      <PageHead title={t('Pagadores')} />
      <ErrorBox error={payers.error ?? toggle.error} />
      {payers.isPending ? (
        <Loading />
      ) : (
        <table>
          <thead>
            <tr>
              <th scope="col">{t('Código')}</th>
              <th scope="col">{t('Nombre')}</th>
              <th scope="col">{t('Tipo')}</th>
              <th scope="col">{t('Estado')}</th>
              {manage && <th scope="col"><span className="sr-only">{t('Acción')}</span></th>}
            </tr>
          </thead>
          <tbody>
            {payers.data?.map((p) => (
              <tr key={p.id}>
                <td>{p.code}</td>
                <td>{p.name}</td>
                <td>{kindLabel(p.kind)}</td>
                <td>{p.active ? t('Activo') : t('Inactivo')}</td>
                {manage && (
                  <td>
                    <button type="button" disabled={toggle.isPending} onClick={() => toggle.mutate({ id: p.id, active: !p.active })}>
                      {p.active ? t('Desactivar') : t('Activar')}
                    </button>
                  </td>
                )}
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {manage && (
        <form className="panel" onSubmit={submit} aria-label={t('Registrar pagador')}>
          <h2>{t('Registrar pagador')}</h2>
          <div className="row">
            <Field label={t('Código')} hint={t('El de la entidad ante la Superintendencia de Salud')}>
              <input required pattern="[A-Za-z0-9\-]{3,12}" value={code} onChange={(e) => setCode(e.target.value)} />
            </Field>
            <Field label={t('Nombre')}>
              <input required minLength={3} maxLength={120} value={name} onChange={(e) => setName(e.target.value)} />
            </Field>
            <Field label={t('Tipo')}>
              <select value={kind} onChange={(e) => setKind(e.target.value as Kind)}>
                {kinds.map((k) => (
                  <option key={k.value} value={k.value}>{k.label()}</option>
                ))}
              </select>
            </Field>
          </div>
          <ErrorBox error={create.error} />
          <button type="submit" className="primary" disabled={create.isPending}>{t('Registrar pagador')}</button>
        </form>
      )}
    </section>
  )
}
