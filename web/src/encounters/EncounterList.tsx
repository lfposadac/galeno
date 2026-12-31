import { Link } from 'react-router'
import type { Schemas } from '../api/client'
import { formatDateTime, t } from '../i18n'
import { scopeLabel, teamRoleLabel } from '../records/sections'
import { Empty } from '../ui/ui'

export function EncounterList({ items }: { items: Schemas['Encounter'][] }) {
  if (items.length === 0) return <Empty>{t('No hay atenciones abiertas.')}</Empty>
  return (
    <table>
      <thead>
        <tr>
          <th scope="col">{t('Paciente')}</th>
          <th scope="col">{t('Servicio')}</th>
          <th scope="col">{t('Abierta')}</th>
          <th scope="col">{t('Equipo')}</th>
        </tr>
      </thead>
      <tbody>
        {items.map((e) => (
          <tr key={e.id}>
            <td>
              <Link to={`/encounters/${e.id}`}>{e.patient.full_name}</Link>
              <div className="hint">
                {e.patient.document_type} {e.patient.document_number}
              </div>
            </td>
            <td>
              {e.service}
              <div className="hint">
                {scopeLabel(e.scope)} · <span className="admission">{e.admission_number}</span>
              </div>
            </td>
            <td>{formatDateTime(e.opened_at)}</td>
            <td>{e.care_team.map((m) => `${m.full_name} (${teamRoleLabel(m.role)})`).join(', ')}</td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}
