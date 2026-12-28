import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { api, siteHeader, unwrap } from '../api/client'
import { useAuth } from '../auth/AuthContext'
import { bogotaDate, t } from '../i18n'
import { Empty, ErrorBox, Field, Loading, PageHead } from '../ui/ui'

const days = (n: number | null) => (n === null ? '—' : n.toLocaleString(undefined, { maximumFractionDigits: 1 }))

// Oportunidad de citas: las cifras del art. 3 de la Res. 1552 de 2013 por
// servicio, más asistencia, cancelaciones y demanda insatisfecha.
export function OpportunityPage() {
  const { site } = useAuth()
  const [month, setMonth] = useState(() => bogotaDate().slice(0, 7))
  const report = useQuery({
    queryKey: ['opportunity', site, month],
    queryFn: async () => unwrap(await api.GET('/v1/reports/appointment-opportunity', { params: { header: siteHeader(), query: { month } } })),
  })
  return (
    <section>
      <PageHead title={t('Oportunidad de citas')} />
      <div className="row compact">
        <Field label={t('Mes')} hint={t('Citas contadas por la fecha en que se asignaron')}>
          <input type="month" value={month} onChange={(e) => e.target.value && setMonth(e.target.value)} />
        </Field>
      </div>
      <ErrorBox error={report.error} />
      {report.isPending ? (
        <Loading />
      ) : report.data?.length === 0 ? (
        <Empty>{t('La sede no tiene servicios de consulta externa.')}</Empty>
      ) : (
        <div className="table-scroll">
          <table className="numbers">
            <thead>
              <tr>
                <th scope="col">{t('Servicio')}</th>
                <th scope="col">{t('Asignadas')}</th>
                <th scope="col">{t('Espera desde la solicitud')}</th>
                <th scope="col">{t('Espera desde la fecha deseada')}</th>
                <th scope="col">{t('Mínimo')}</th>
                <th scope="col">{t('Máximo')}</th>
                <th scope="col">{t('Horas')}</th>
                <th scope="col">{t('Asistieron')}</th>
                <th scope="col">{t('No asistieron')}</th>
                <th scope="col">{t('Canceló el paciente')}</th>
                <th scope="col">{t('Canceló la institución')}</th>
                <th scope="col">{t('Sin cupo')}</th>
              </tr>
            </thead>
            <tbody>
              {report.data?.map((r) => (
                <tr key={r.service_id}>
                  <th scope="row">{r.service_name}</th>
                  <td>{r.assigned}</td>
                  <td>{days(r.avg_days_from_request)}</td>
                  <td>{days(r.avg_days_from_desired)}</td>
                  <td>{days(r.min_days)}</td>
                  <td>{days(r.max_days)}</td>
                  <td>{days(r.hours_offered)}</td>
                  <td>{r.attended}</td>
                  <td>{r.no_show}</td>
                  <td>{r.cancelled_by_patient}</td>
                  <td>{r.cancelled_by_institution}</td>
                  <td>{r.unmet}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <p className="hint">
        {t('Espera: días promedio entre la solicitud (o la fecha que pidió el paciente) y la fecha asignada; mínimo y máximo, desde la solicitud. Horas: agenda abierta en el mes. Sin cupo: demanda insatisfecha registrada.')}
      </p>
    </section>
  )
}
