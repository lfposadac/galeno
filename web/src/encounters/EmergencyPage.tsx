import { useQuery } from '@tanstack/react-query'
import { Fragment, useState } from 'react'
import { Link } from 'react-router'
import { api, siteHeader, unwrap } from '../api/client'
import { useAuth } from '../auth/AuthContext'
import { formatTime, t } from '../i18n'
import { Empty, ErrorBox, Loading, PageHead } from '../ui/ui'
import { Level, TriageForm } from './triage'

/** "1 h 05 min" a partir de minutos. */
export const minutes = (m: number) => (m < 60 ? t('{n} min', { n: m }) : t('{h} h {m} min', { h: Math.floor(m / 60), m: String(m % 60).padStart(2, '0') }))

// Sala de espera de urgencias: quién falta por clasificar y, de los
// clasificados, quién lleva más de lo que su categoría permite. No muestra
// motivo ni signos: eso es historia clínica y vive en la atención.
export function EmergencyPage() {
  const { site, can } = useAuth()
  const [open, setOpen] = useState<string | null>(null)
  const queue = useQuery({
    queryKey: ['emergency', 'queue', site],
    refetchInterval: 60_000,
    queryFn: async () => unwrap(await api.GET('/v1/emergency/queue', { params: { header: siteHeader() } })),
  })
  const rows = queue.data ?? []
  const pending = rows.filter((r) => r.level === null).length
  const late = rows.filter((r) => r.overdue).length

  return (
    <section>
      <PageHead title={t('Urgencias')} />
      <p className="lede">
        {rows.length === 0 ? t('Nadie en espera.') : t('{n} en espera: {p} sin clasificar, {l} fuera de tiempo.', { n: rows.length, p: pending, l: late })}
      </p>
      <ErrorBox error={queue.error} />
      {queue.isPending ? (
        <Loading />
      ) : rows.length === 0 ? (
        <Empty>{t('Cuando admisiones abra una atención de urgencias, el paciente aparece aquí para el triage.')}</Empty>
      ) : (
        <div className="table-scroll">
          <table className="board">
            <thead>
              <tr>
                <th scope="col">{t('Categoría')}</th>
                <th scope="col">{t('Paciente')}</th>
                <th scope="col">{t('Llegada')}</th>
                <th scope="col">{t('Espera')}</th>
                <th scope="col">
                  <span className="sr-only">{t('Acciones')}</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {rows.map((r) => (
                <Fragment key={r.encounter_id}>
                  <tr className={r.overdue ? 'late' : undefined}>
                    <td>
                      <Level level={r.level} />
                    </td>
                    <th scope="row">
                      {r.patient.full_name}
                      <span className="sub">
                        {r.patient.document_type} {r.patient.document_number} · {r.admission_number}
                      </span>
                    </th>
                    <td className="time">{formatTime(r.arrived_at)}</td>
                    <td>
                      {minutes(r.waiting_minutes)}
                      {r.level === null ? (
                        <span className="sub">{t('desde la llegada')}</span>
                      ) : r.target_minutes === null ? (
                        <span className="sub">{t('la sede no ha fijado el tiempo')}</span>
                      ) : r.overdue ? (
                        <strong className="sub late">{t('Fuera de tiempo (máximo {m})', { m: minutes(r.target_minutes) })}</strong>
                      ) : (
                        <span className="sub">{r.target_minutes === 0 ? t('atención inmediata') : t('de {m}', { m: minutes(r.target_minutes) })}</span>
                      )}
                    </td>
                    <td className="row-actions">
                      {can('emergency.triage') && (
                        <button type="button" aria-expanded={open === r.encounter_id} onClick={() => setOpen(open === r.encounter_id ? null : r.encounter_id)}>
                          {r.level === null ? t('Clasificar') : t('Reclasificar')}
                        </button>
                      )}
                      {(r.level !== null || can('clinical.write')) && (
                        <Link className="button" to={`/encounters/${r.encounter_id}`}>
                          {t('Abrir')}
                        </Link>
                      )}
                    </td>
                  </tr>
                  {open === r.encounter_id && (
                    <tr className="expand">
                      <td colSpan={5}>
                        <TriageForm encounterId={r.encounter_id} previous={r.level} onDone={() => setOpen(null)} />
                      </td>
                    </tr>
                  )}
                </Fragment>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <p className="hint">
        {t('Categorías de la Resolución 5596 de 2015: la I se atiende de inmediato y la II en 30 minutos como máximo; los tiempos de la III a la V los fija la sede. La lista se actualiza cada minuto.')}
      </p>
    </section>
  )
}
