import { Link } from 'react-router'
import { formatDateTime, t } from '../i18n'
import { ErrorBox } from '../ui/ui'
import { surgeryStatusLabel, useEncounterSurgeries } from './api'

/** Cirugías de la atención, con enlace a cada una. */
export function SurgeriesPanel({ encounterId }: { encounterId: string }) {
  const list = useEncounterSurgeries(encounterId)
  if (!list.isPending && !list.error && list.data?.length === 0) return null
  return (
    <div className="panel">
      <h2 className="flat">{t('Cirugías')}</h2>
      <ErrorBox error={list.error} />
      <ul className="stays">
        {list.data?.map((g) => (
          <li key={g.id}>
            <span><Link to={`/surgeries/${g.id}`}>{g.procedures?.map((p) => p.description).join(' · ')}</Link></span>
            <span className="sub">{surgeryStatusLabel(g.status)} · {g.room_code} · {formatDateTime(g.started_at ?? g.scheduled_start)}</span>
          </li>
        ))}
      </ul>
    </div>
  )
}
