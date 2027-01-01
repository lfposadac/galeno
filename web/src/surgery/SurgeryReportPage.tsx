import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { api, unwrap } from '../api/client'
import { useAuth } from '../auth/AuthContext'
import { bogotaDate, t } from '../i18n'
import { Empty, ErrorBox, Field, Loading, PageHead } from '../ui/ui'

const pct = (x: number | null | undefined) =>
  x == null ? '—' : `${(x * 100).toLocaleString('es-CO', { minimumFractionDigits: 1, maximumFractionDigits: 1 })} %`
const hours = (m: number) => (m / 60).toLocaleString('es-CO', { minimumFractionDigits: 1, maximumFractionDigits: 1 })

// Ocupación de salas y productividad de cirujanos para gerencia, sin datos de pacientes.
export function SurgeryReportPage() {
  const { site } = useAuth()
  const today = bogotaDate()
  const [from, setFrom] = useState(() => bogotaDate(new Date(Date.now() - 6 * 86400_000)))
  const [to, setTo] = useState(today)
  const report = useQuery({
    queryKey: ['surgery-report', site, from, to],
    enabled: !!site && from <= to,
    queryFn: async () => unwrap(await api.GET('/v1/reports/surgery', { params: { query: { site_id: site, from, to } } })),
  })
  const r = report.data
  return (
    <section>
      <PageHead title={t('Indicadores de cirugía')} />
      <div className="row compact">
        <Field label={t('Desde')}><input type="date" value={from} max={to} onChange={(e) => e.target.value && setFrom(e.target.value)} /></Field>
        <Field label={t('Hasta')}><input type="date" value={to} min={from} max={today} onChange={(e) => e.target.value && setTo(e.target.value)} /></Field>
      </div>
      <ErrorBox error={report.error} />
      {report.isPending ? <Loading /> : !r || r.rooms.length === 0 ? <Empty>{t('La sede aún no tiene salas de cirugía.')}</Empty> : (
        <>
          <p className="lead">{t('Cancelaciones: {p} de las cirugías programadas en el periodo.', { p: pct(r.cancellation_rate) })}</p>
          <div className="table-scroll">
            <table className="numbers">
              <thead>
                <tr>
                  <th scope="col">{t('Sala')}</th>
                  <th scope="col">{t('Programadas')}</th>
                  <th scope="col">{t('Cumplidas')}</th>
                  <th scope="col">{t('Canceladas')}</th>
                  <th scope="col">{t('Horas en sala')}</th>
                  <th scope="col">{t('Horas disponibles')}</th>
                  <th scope="col">{t('Ocupación')}</th>
                  <th scope="col">{t('Inicio puntual')}</th>
                </tr>
              </thead>
              <tbody>
                {r.rooms.map((x) => (
                  <tr key={x.room_id}>
                    <th scope="row">{x.name}<span className="sub">{x.code}</span></th>
                    <td>{x.scheduled}</td>
                    <td>{x.completed}</td>
                    <td>{x.cancelled}</td>
                    <td>{hours(x.used_minutes)}</td>
                    <td>{hours(x.available_minutes)}</td>
                    <td>{pct(x.occupancy)}</td>
                    <td>{pct(x.on_time_starts)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <h2>{t('Productividad por cirujano')}</h2>
          {r.surgeons.length === 0 ? <Empty>{t('No hay cirugías en el periodo.')}</Empty> : (
            <table className="numbers">
              <thead>
                <tr>
                  <th scope="col">{t('Cirujano')}</th>
                  <th scope="col">{t('Cumplidas')}</th>
                  <th scope="col">{t('Canceladas')}</th>
                  <th scope="col">{t('Horas en sala')}</th>
                </tr>
              </thead>
              <tbody>
                {r.surgeons.map((x) => (
                  <tr key={x.user_id}>
                    <th scope="row">{x.full_name}</th>
                    <td>{x.completed}</td>
                    <td>{x.cancelled}</td>
                    <td>{hours(x.minutes)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
          <p className="hint">
            {t('Ocupación: horas en sala de las cirugías cumplidas sobre las horas de funcionamiento de la sala en el periodo, hasta hoy. Inicio puntual: entrada a sala hasta 15 minutos después de la hora programada.')}
          </p>
        </>
      )}
    </section>
  )
}
