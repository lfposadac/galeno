import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { api, unwrap } from '../api/client'
import type { components } from '../api/schema'
import { useAuth } from '../auth/AuthContext'
import { bogotaDate, t } from '../i18n'
import { Empty, ErrorBox, Field, Loading, PageHead } from '../ui/ui'
import { careTypeLabel } from './labels'

type Row = components['schemas']['BedIndicators']

const num = (x: number | null, d = 1) => (x === null ? '—' : x.toLocaleString('es-CO', { minimumFractionDigits: d, maximumFractionDigits: d }))
const pct = (x: number | null) => (x === null ? '—' : `${num(x * 100)} %`)

// Indicadores de uso de camas para gerencia: ocupación, giro de cama y
// estancia promedio por unidad, sin datos de pacientes.
export function BedIndicatorsPage() {
  const { site } = useAuth()
  const today = bogotaDate()
  const [from, setFrom] = useState(() => bogotaDate(new Date(Date.now() - 6 * 86400_000)))
  const [to, setTo] = useState(today)
  const report = useQuery({
    queryKey: ['bed-indicators', site, from, to],
    enabled: !!site && from <= to,
    queryFn: async () => unwrap(await api.GET('/v1/reports/bed-indicators', { params: { query: { site_id: site, from, to } } })),
  })
  const row = (r: Row, head: React.ReactNode) => (
    <>
      <th scope="row">{head}</th>
      <td>{r.beds}</td>
      <td>{num(r.bed_days)}</td>
      <td>{num(r.patient_days)}</td>
      <td>{pct(r.occupancy)}</td>
      <td>{r.discharges}</td>
      <td>{num(r.bed_turnover, 2)}</td>
      <td>{num(r.average_stay_days)}</td>
    </>
  )
  return (
    <section>
      <PageHead title={t('Indicadores de camas')} />
      <div className="row compact">
        <Field label={t('Desde')}>
          <input type="date" value={from} max={to} onChange={(e) => e.target.value && setFrom(e.target.value)} />
        </Field>
        <Field label={t('Hasta')}>
          <input type="date" value={to} min={from} max={today} onChange={(e) => e.target.value && setTo(e.target.value)} />
        </Field>
      </div>
      <ErrorBox error={report.error} />
      {report.isPending ? (
        <Loading />
      ) : !report.data || report.data.wards.length === 0 ? (
        <Empty>{t('La sede aún no tiene unidades de hospitalización ni de observación.')}</Empty>
      ) : (
        <div className="table-scroll">
          <table className="numbers">
            <thead>
              <tr>
                <th scope="col">{t('Unidad')}</th>
                <th scope="col">{t('Camas')}</th>
                <th scope="col">{t('Días cama')}</th>
                <th scope="col">{t('Días paciente')}</th>
                <th scope="col">{t('Ocupación')}</th>
                <th scope="col">{t('Egresos')}</th>
                <th scope="col">{t('Giro de cama')}</th>
                <th scope="col">{t('Estancia promedio (días)')}</th>
              </tr>
            </thead>
            <tbody>
              {report.data.wards.map((w) => (
                <tr key={w.ward_id}>
                  {row(w, <>
                    {w.ward_name}
                    <span className="sub">{[w.ward_code, careTypeLabel(w.care_type) !== w.ward_name && careTypeLabel(w.care_type)].filter(Boolean).join(' · ')}</span>
                  </>)}
                </tr>
              ))}
            </tbody>
            <tfoot>
              <tr>{row(report.data.site, t('Sede'))}</tr>
            </tfoot>
          </table>
        </div>
      )}
      <p className="hint">
        {t('Días cama: camas activas por días del periodo, hasta hoy si no ha terminado. Días paciente: tiempo que las camas estuvieron ocupadas. Ocupación: días paciente sobre días cama. Giro de cama: egresos por cama. Estancia promedio: de la primera cama al egreso, de los egresos del periodo, en la unidad donde egresaron.')}
      </p>
    </section>
  )
}
