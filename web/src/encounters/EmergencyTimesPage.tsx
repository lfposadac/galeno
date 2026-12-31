import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { api, unwrap } from '../api/client'
import { useAuth } from '../auth/AuthContext'
import { bogotaDate, t } from '../i18n'
import { ErrorBox, Field, Loading, PageHead } from '../ui/ui'
import { minutes } from './EmergencyPage'
import { Level } from './triage'

const dash = (n: number | null | undefined, f: (x: number) => string) => (n == null ? '—' : f(n))

// Tiempos de urgencias por categoría: lo que pide medir la Res. 373 de 2026
// (llegada a triage, triage a consulta) y qué parte se atendió dentro del
// tiempo de su categoría.
export function EmergencyTimesPage() {
  const { site } = useAuth()
  const today = bogotaDate()
  const [from, setFrom] = useState(() => bogotaDate(new Date(Date.now() - 29 * 86400_000)))
  const [to, setTo] = useState(today)
  const report = useQuery({
    queryKey: ['emergency', 'times', site, from, to],
    enabled: !!site && from <= to,
    queryFn: async () => unwrap(await api.GET('/v1/emergency/times', { params: { query: { site_id: site, from, to } } })),
  })
  return (
    <section>
      <PageHead title={t('Tiempos de urgencias')} />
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
      ) : (
        <div className="table-scroll">
          <table className="numbers">
            <thead>
              <tr>
                <th scope="col">{t('Categoría')}</th>
                <th scope="col">{t('Ingresos')}</th>
                <th scope="col">{t('Llegada a triage')}</th>
                <th scope="col">{t('Triage a consulta')}</th>
                <th scope="col">{t('Dentro del tiempo')}</th>
              </tr>
            </thead>
            <tbody>
              {report.data?.map((r) => (
                <tr key={r.level}>
                  <th scope="row">
                    <Level level={r.level} />
                  </th>
                  <td>{r.count}</td>
                  <td>{dash(r.arrival_to_triage_minutes, (x) => minutes(Math.round(x)))}</td>
                  <td>{dash(r.triage_to_attention_minutes, (x) => minutes(Math.round(x)))}</td>
                  <td>{dash(r.within_target, (x) => `${Math.round(x * 100)} %`)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <p className="hint">
        {t('Promedios por ingreso del periodo con la última categoría de cada atención. Dentro del tiempo: atendidos antes del máximo de su categoría; sin dato mientras la sede no fije los tiempos de la III a la V.')}
      </p>
    </section>
  )
}
