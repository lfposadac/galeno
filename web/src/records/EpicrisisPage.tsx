import { useQuery } from '@tanstack/react-query'
import { Link, useParams } from 'react-router'
import { api, siteHeader, unwrap, type Schemas } from '../api/client'
import { useAuth } from '../auth/AuthContext'
import { formatDateTime, t } from '../i18n'
import { ErrorBox, Loading } from '../ui/ui'
import { conditionLabel, diagnosisType, scopeLabel, sectionLabel, sectionsOf } from './sections'

const sexLabel = (s: string) => ({ M: t('Masculino'), F: t('Femenino'), I: t('Indeterminado') })[s] ?? s

function Diagnoses({ list }: { list: Schemas['Diagnosis'][] }) {
  if (list.length === 0) return <p>—</p>
  return (
    <ul className="dx">
      {list.map((d) => (
        <li key={d.code}>
          <strong>{d.code}</strong> {d.description} · {d.role === 'principal' ? t('Principal') : t('Relacionado')} · {diagnosisType(d.type)}
        </li>
      ))}
    </ul>
  )
}

/**
 * Epicrisis para imprimir o entregar, con los datos del numeral 2.2 del anexo
 * técnico 1 de la Resolución 2284 de 2023 (sustituido por la Resolución 1885
 * de 2024): paciente, ingreso y egreso, secciones clínicas, diagnósticos de
 * ingreso y de egreso, condición al egreso, incapacidad y quien la firma.
 */
export function EpicrisisPage() {
  const { id = '' } = useParams()
  const { site } = useAuth()
  const doc = useQuery({
    queryKey: ['epicrisis', site, id],
    queryFn: async () => unwrap(await api.GET('/v1/encounters/{id}/epicrisis', { params: { header: siteHeader(), path: { id } } })),
  })
  if (doc.isPending) return <Loading />
  if (doc.error) return <ErrorBox error={doc.error} />
  const d = doc.data
  const n = d.note
  const sections = sectionsOf.epicrisis.filter((s) => n.content[s])
  return (
    <section>
      <div className="page-head no-print">
        <h1>{t('Epicrisis')}</h1>
        <div className="actions">
          <Link className="button" to={`/encounters/${id}`}>{t('Volver a la atención')}</Link>
          <button type="button" className="primary" onClick={() => window.print()}>{t('Imprimir')}</button>
        </div>
      </div>
      <article className="rx-sheet epicrisis">
        <header>
          <div>
            <strong className="rx-site">{t('Epicrisis')}</strong>
            <span>{scopeLabel(d.scope)} · {d.service}</span>
          </div>
          {d.admission_number && <span className="rx-id">{d.admission_number}</span>}
        </header>
        <dl className="rx-facts">
          <div><dt>{t('Paciente')}</dt><dd>{d.patient.full_name}</dd></div>
          <div><dt>{t('Documento')}</dt><dd>{d.patient.document_type} {d.patient.document_number}</dd></div>
          <div><dt>{t('Edad y sexo')}</dt><dd>{t('{n} años', { n: d.patient.age_years })} · {sexLabel(d.patient.sex)}</dd></div>
          <div><dt>{t('Ingreso')}</dt><dd>{formatDateTime(d.opened_at)} · {d.service}</dd></div>
          <div><dt>{t('Egreso')}</dt><dd>{d.closed_at ? `${formatDateTime(d.closed_at)} · ${d.service}` : t('Pendiente')}</dd></div>
          <div>
            <dt>{t('Condición al egreso')}</dt>
            <dd>
              {n.discharge ? conditionLabel(n.discharge.condition) : '—'}
              {n.discharge?.incapacity_days != null && ` · ${t('{n} días de incapacidad', { n: n.discharge.incapacity_days })}`}
            </dd>
          </div>
        </dl>
        {n.amend_reason && <p className="amend"><strong>{t('Corrección:')}</strong> {n.amend_reason}</p>}
        <h2 className="flat">{t('Diagnósticos de ingreso')}</h2>
        <Diagnoses list={d.admission_diagnoses} />
        <dl className="epicrisis-sections">
          {sections.map((s) => (
            <div key={s}>
              <dt>{sectionLabel(s)}</dt>
              <dd>{n.content[s]}</dd>
            </div>
          ))}
        </dl>
        <h2 className="flat">{t('Diagnósticos de egreso')}</h2>
        <Diagnoses list={n.diagnoses} />
        <footer>
          <p>{t('Firmada {when}', { when: formatDateTime(n.signed_at ?? n.created_at) })}</p>
          <div className="rx-sign">
            <span className="line" />
            <strong>{n.author_name}</strong>
            {d.author_rethus && <span>{t('Registro profesional (ReTHUS) {n}', { n: d.author_rethus })}</span>}
          </div>
        </footer>
      </article>
    </section>
  )
}
