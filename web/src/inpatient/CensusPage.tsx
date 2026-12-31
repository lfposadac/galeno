import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { api, siteHeader, unwrap } from '../api/client'
import { useAuth } from '../auth/AuthContext'
import { bogotaDate, t } from '../i18n'
import { Empty, ErrorBox, Field, Loading, PageHead } from '../ui/ui'
import { careTypeLabel } from './labels'

// Censo diario por unidad: ingresos a cama, traslados, egresos y pacientes en
// cama al cierre del día (o ahora, si es hoy).
export function CensusPage() {
  const { site } = useAuth()
  const today = bogotaDate()
  const [day, setDay] = useState(today)
  const census = useQuery({
    queryKey: ['census', site, day],
    queryFn: async () => unwrap(await api.GET('/v1/reports/census', { params: { header: siteHeader(), query: { date: day } } })),
  })
  const rows = census.data ?? []
  const total = (k: 'beds' | 'admissions' | 'transfers_in' | 'transfers_out' | 'discharges' | 'census') => rows.reduce((n, r) => n + r[k], 0)
  const pct = (x: number | null) => (x === null ? '—' : `${Math.round(x * 100)} %`)
  const beds = total('beds')

  return (
    <section>
      <PageHead title={t('Censo diario')} />
      <div className="row compact">
        <Field label={t('Día')}>
          <input type="date" value={day} max={today} onChange={(e) => e.target.value && setDay(e.target.value)} />
        </Field>
      </div>
      <ErrorBox error={census.error} />
      {census.isPending ? (
        <Loading />
      ) : rows.length === 0 ? (
        <Empty>{t('La sede aún no tiene unidades de hospitalización ni de observación.')}</Empty>
      ) : (
        <div className="table-scroll">
          <table className="numbers">
            <thead>
              <tr>
                <th scope="col">{t('Unidad')}</th>
                <th scope="col">{t('Camas')}</th>
                <th scope="col">{t('Ingresos')}</th>
                <th scope="col">{t('Traslados recibidos')}</th>
                <th scope="col">{t('Traslados enviados')}</th>
                <th scope="col">{t('Egresos')}</th>
                <th scope="col">{day === today ? t('En cama ahora') : t('En cama al cierre')}</th>
                <th scope="col">{t('Ocupación')}</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((r) => (
                <tr key={r.ward_id}>
                  <th scope="row">
                    {r.ward_name}
                    <span className="sub">{[r.ward_code, careTypeLabel(r.care_type) !== r.ward_name && careTypeLabel(r.care_type)].filter(Boolean).join(' · ')}</span>
                  </th>
                  <td>{r.beds}</td>
                  <td>{r.admissions}</td>
                  <td>{r.transfers_in}</td>
                  <td>{r.transfers_out}</td>
                  <td>{r.discharges}</td>
                  <td>{r.census}</td>
                  <td>{pct(r.occupancy)}</td>
                </tr>
              ))}
            </tbody>
            <tfoot>
              <tr>
                <th scope="row">{t('Sede')}</th>
                <td>{beds}</td>
                <td>{total('admissions')}</td>
                <td>{total('transfers_in')}</td>
                <td>{total('transfers_out')}</td>
                <td>{total('discharges')}</td>
                <td>{total('census')}</td>
                <td>{pct(beds > 0 ? total('census') / beds : null)}</td>
              </tr>
            </tfoot>
          </table>
        </div>
      )}
      <p className="hint">
        {t('Ingresos: primera cama de la atención en el día. Un traslado cuenta como enviado en la unidad de origen y como recibido en la de destino. Ocupación: pacientes en cama sobre camas activas.')}
      </p>
    </section>
  )
}
