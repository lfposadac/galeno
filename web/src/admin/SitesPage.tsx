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
              <th scope="col">{t('Triage III, IV y V')}</th>
            </tr>
          </thead>
          <tbody>
            {sites.data?.map((s) => (
              <tr key={s.id}>
                <td>{s.code}</td>
                <td>{s.name}</td>
                <td>{s.municipality_code}</td>
                <td>{s.active ? t('Activa') : t('Inactiva')}</td>
                <td>
                  <TriageTargets siteId={s.id} siteName={s.name} />
                </td>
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

// Tiempos promedio que la institución fija para las categorías III, IV y V
// (Res. 5596 de 2015, art. 6.4). La I y la II los fija la norma.
function TriageTargets({ siteId, siteName }: { siteId: string; siteName: string }) {
  const client = useQueryClient()
  const key = ['triage-targets', siteId]
  const current = useQuery({
    queryKey: key,
    queryFn: async () => unwrap(await api.GET('/v1/sites/{id}/triage-targets', { params: { path: { id: siteId } } })),
  })
  const [edit, setEdit] = useState<[string, string, string] | null>(null)
  const save = useMutation({
    mutationFn: async (v: [string, string, string]) =>
      unwrap(await api.PUT('/v1/sites/{id}/triage-targets', {
        params: { path: { id: siteId } },
        body: { level3_minutes: Number(v[0]), level4_minutes: Number(v[1]), level5_minutes: Number(v[2]) },
      })),
    onSuccess: (x) => {
      client.setQueryData(key, x)
      setEdit(null)
    },
  })
  const x = current.data
  if (current.isPending) return null
  if (!edit) {
    const set = x && x.level3_minutes !== null
    return (
      <>
        {set ? t('{a}, {b} y {c} min', { a: x.level3_minutes ?? '', b: x.level4_minutes ?? '', c: x.level5_minutes ?? '' }) : t('Sin fijar')}{' '}
        <button type="button" className="link" aria-label={t('Cambiar los tiempos de triage de {site}', { site: siteName })}
          onClick={() => setEdit([String(x?.level3_minutes ?? 60), String(x?.level4_minutes ?? 120), String(x?.level5_minutes ?? 240)])}>
          {t('Cambiar')}
        </button>
      </>
    )
  }
  const field = (i: 0 | 1 | 2, label: string) => (
    <Field label={label}>
      <input type="number" required min={1} max={1440} value={edit[i]}
        onChange={(e) => setEdit(edit.map((v, j) => (j === i ? e.target.value : v)) as [string, string, string])} />
    </Field>
  )
  return (
    <form className="targets-form" aria-label={t('Tiempos de triage de {site}', { site: siteName })}
      onSubmit={(e) => { e.preventDefault(); save.mutate(edit) }}>
      {field(0, t('III (min)'))}
      {field(1, t('IV (min)'))}
      {field(2, t('V (min)'))}
      <button type="submit" className="primary" disabled={save.isPending}>{t('Guardar')}</button>
      <button type="button" onClick={() => setEdit(null)}>{t('Cancelar')}</button>
      <ErrorBox error={save.error} />
    </form>
  )
}
