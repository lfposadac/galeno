import { Link, useParams } from 'react-router'
import { formatDate, formatDateTime, t } from '../i18n'
import { useEncounter } from '../encounters/api'
import { ErrorBox, Loading } from '../ui/ui'
import { routeLabel, usePatientPrescriptions } from './api'

/**
 * Fórmula médica para imprimir, con los datos que pide el Decreto 780 de 2016
 * (art. 2.5.3.10.16): prestador, lugar y fecha, paciente y documento (que es el
 * número de historia), tipo de usuario, medicamentos en nombre genérico con
 * concentración, forma, vía, dosis, frecuencia, duración y total en números y
 * en letras, indicaciones, vigencia y quien formula con su registro.
 */
export function PrescriptionPrintPage() {
  const { id = '', pid = '' } = useParams()
  const encounter = useEncounter(id)
  const list = usePatientPrescriptions(encounter.data?.patient_id ?? '', !!encounter.data)
  if (encounter.isPending || list.isPending) return <Loading />
  const error = encounter.error ?? list.error
  if (error) return <ErrorBox error={error} />
  const p = list.data?.find((x) => x.id === pid)
  if (!p) return <ErrorBox error={new Error(t('No encontrado'))} />
  return (
    <section>
      <div className="page-head no-print">
        <h1>{t('Fórmula médica')}</h1>
        <div className="actions">
          <Link className="button" to={`/encounters/${id}`}>{t('Volver a la atención')}</Link>
          <button type="button" className="primary" onClick={() => window.print()}>{t('Imprimir')}</button>
        </div>
      </div>
      <article className="rx-sheet">
        <header>
          <div>
            <strong className="rx-site">{p.site_name}</strong>
            <span>{t('Fórmula médica')} · {formatDateTime(p.created_at)}</span>
          </div>
          <span className="rx-id">{p.id.slice(0, 8).toUpperCase()}</span>
        </header>
        <dl className="rx-facts">
          <div><dt>{t('Paciente')}</dt><dd>{p.patient_name}</dd></div>
          <div><dt>{t('Documento e historia clínica')}</dt><dd>{p.patient_document}</dd></div>
          <div><dt>{t('Tipo de usuario')}</dt><dd>{p.user_type ?? '—'}</dd></div>
          <div><dt>{t('Diagnóstico (CIE-10)')}</dt><dd>{p.diagnosis_code}</dd></div>
        </dl>
        <table>
          <thead>
            <tr>
              <th scope="col">{t('Medicamento (DCI), concentración y forma')}</th>
              <th scope="col">{t('Vía')}</th>
              <th scope="col">{t('Dosis y frecuencia')}</th>
              <th scope="col">{t('Duración')}</th>
              <th scope="col">{t('Total')}</th>
            </tr>
          </thead>
          <tbody>
            {p.items.map((it) => (
              <tr key={it.line}>
                <td>
                  <strong>{it.dci}</strong> {it.concentration} · {it.form}
                  {it.indications && <div className="hint">{it.indications}</div>}
                  {it.mipres_number && <div className="hint">{t('MIPRES {n}', { n: it.mipres_number })}</div>}
                </td>
                <td>{routeLabel(it.route)}</td>
                <td>{t('{dose} cada {h} horas', { dose: it.dose, h: it.frequency_hours })}</td>
                <td>{t('{d} días', { d: it.duration_days })}</td>
                <td>{it.total_units} ({it.total_units_words})</td>
              </tr>
            ))}
          </tbody>
        </table>
        {p.notes && <p><strong>{t('Indicaciones')}:</strong> {p.notes}</p>}
        <footer>
          <p>{t('Vigente hasta el {d}.', { d: formatDate(p.valid_until) })}</p>
          <div className="rx-sign">
            <span className="line" />
            <strong>{p.prescriber_name}</strong>
            <span>{t('Registro profesional (ReTHUS) {n}', { n: p.prescriber_rethus })}</span>
          </div>
        </footer>
        {p.cancellation && <p className="cancelled">{t('ANULADA')}</p>}
      </article>
    </section>
  )
}
