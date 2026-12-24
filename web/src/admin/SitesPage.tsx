import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { api, unwrap } from '../api/client'
import { t } from '../i18n'
import { ErrorBox, Field, Loading, PageHead } from '../ui/ui'

export function SitesPage() {
  const client = useQueryClient()
  const sites = useQuery({ queryKey: ['sites'], queryFn: async () => unwrap(await api.GET('/v1/sites')) })
  const [code, setCode] = useState('')
  const [name, setName] = useState('')
  const [muni, setMuni] = useState('')
  const create = useMutation({
    mutationFn: async () =>
      unwrap(await api.POST('/v1/sites', { body: { code: code.trim().toUpperCase(), name: name.trim(), municipality_code: muni } })),
    onSuccess: () => {
      setCode('')
      setName('')
      setMuni('')
      void client.invalidateQueries({ queryKey: ['sites'] })
    },
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    create.mutate()
  }
  return (
    <section>
      <PageHead title={t('Sedes')} />
      <ErrorBox error={sites.error} />
      {sites.isPending ? (
        <Loading />
      ) : (
        <table>
          <thead>
            <tr>
              <th scope="col">{t('Código')}</th>
              <th scope="col">{t('Nombre')}</th>
              <th scope="col">{t('Municipio')}</th>
              <th scope="col">{t('Estado')}</th>
            </tr>
          </thead>
          <tbody>
            {sites.data?.map((s) => (
              <tr key={s.id}>
                <td>{s.code}</td>
                <td>{s.name}</td>
                <td>{s.municipality_code}</td>
                <td>{s.active ? t('Activa') : t('Inactiva')}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      <form className="panel" onSubmit={submit} aria-label={t('Crear sede')}>
        <h2>{t('Crear sede')}</h2>
        <div className="row">
          <Field label={t('Código')} hint={t('Mayúsculas, números y guiones')}>
            <input required pattern="[A-Za-z0-9\-]{1,20}" value={code} onChange={(e) => setCode(e.target.value)} />
          </Field>
          <Field label={t('Nombre')}>
            <input required minLength={2} maxLength={200} value={name} onChange={(e) => setName(e.target.value)} />
          </Field>
          <Field label={t('Municipio')} hint={t('Código DIVIPOLA de 5 dígitos')}>
            <input required pattern="[0-9]{5}" value={muni} onChange={(e) => setMuni(e.target.value)} />
          </Field>
        </div>
        <ErrorBox error={create.error} />
        <button type="submit" className="primary" disabled={create.isPending}>
          {t('Crear sede')}
        </button>
      </form>
    </section>
  )
}
