import { useQuery } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { Link } from 'react-router'
import { api, siteHeader, unwrap } from '../api/client'
import { useAuth } from '../auth/AuthContext'
import { formatDate, t } from '../i18n'
import { Empty, ErrorBox, Field, Loading, PageHead } from '../ui/ui'
import { useDocumentTypes } from './api'

type Query = { document_type?: string; document_number?: string; name?: string }

// Búsqueda por documento exacto o por el comienzo del nombre: la API no
// lista pacientes en bloque (docs/threat-model.md).
export function PatientsPage() {
  const { can, site } = useAuth()
  const types = useDocumentTypes()
  const [docType, setDocType] = useState('CC')
  const [number, setNumber] = useState('')
  const [name, setName] = useState('')
  const [query, setQuery] = useState<Query | null>(null)

  const results = useQuery({
    queryKey: ['patients', site, query],
    enabled: query !== null,
    queryFn: async () => unwrap(await api.GET('/v1/patients', { params: { header: siteHeader(), query: query ?? {} } })),
  })

  const byDocument = (e: FormEvent) => {
    e.preventDefault()
    setQuery({ document_type: docType, document_number: number.trim().toUpperCase() })
  }
  const byName = (e: FormEvent) => {
    e.preventDefault()
    setQuery({ name: name.trim() })
  }

  return (
    <section>
      <PageHead title={t('Pacientes')}
        actions={can('patients.register') && <Link className="button primary" to="/patients/new">{t('Registrar paciente')}</Link>} />
      <div className="search">
        <form onSubmit={byDocument} aria-label={t('Buscar por documento')}>
          <Field label={t('Tipo de documento')}>
            <select value={docType} onChange={(e) => setDocType(e.target.value)}>
              {types.data?.map((d) => (
                <option key={d.code} value={d.code}>
                  {d.code} · {d.name}
                </option>
              ))}
            </select>
          </Field>
          <Field label={t('Número')}>
            <input required minLength={4} maxLength={20} value={number} onChange={(e) => setNumber(e.target.value)} />
          </Field>
          <button type="submit">{t('Buscar')}</button>
        </form>
        <form onSubmit={byName} aria-label={t('Buscar por nombre')}>
          <Field label={t('Nombre')} hint={t('Comienzo del nombre completo, mínimo 3 letras')}>
            <input required minLength={3} value={name} onChange={(e) => setName(e.target.value)} />
          </Field>
          <button type="submit">{t('Buscar')}</button>
        </form>
      </div>
      <ErrorBox error={results.error} />
      {results.isFetching && <Loading />}
      {results.data && results.data.length === 0 && <Empty>{t('Sin resultados.')}</Empty>}
      {results.data && results.data.length > 0 && (
        <table>
          <caption className="sr-only">{t('Resultados de la búsqueda')}</caption>
          <thead>
            <tr>
              <th scope="col">{t('Documento')}</th>
              <th scope="col">{t('Nombre')}</th>
              <th scope="col">{t('Nacimiento')}</th>
              <th scope="col">{t('Sexo')}</th>
            </tr>
          </thead>
          <tbody>
            {results.data.map((p) => (
              <tr key={p.id}>
                <td>
                  {p.document_type} {p.document_number}
                </td>
                <td>
                  <Link to={`/patients/${p.id}`}>{p.full_name}</Link>
                </td>
                <td>{formatDate(p.birth_date)}</td>
                <td>{p.sex}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </section>
  )
}
