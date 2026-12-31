import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { api, siteHeader, unwrap } from '../api/client'
import { useAuth } from '../auth/AuthContext'
import { formatDateTime, t } from '../i18n'
import { ErrorBox, Field } from '../ui/ui'
import { useBeds, useWards } from './BedsPage'

// Cama de una atención de hospitalización o urgencias: dónde está, por dónde
// pasó y, para admisiones, asignar o trasladar.
export function BedPanel({ encounterId, open }: { encounterId: string; open: boolean }) {
  const { site, can } = useAuth()
  const client = useQueryClient()
  const admit = can('admissions.manage')
  const stays = useQuery({
    queryKey: ['stays', site, encounterId],
    queryFn: async () => unwrap(await api.GET('/v1/encounters/{id}/stays', { params: { header: siteHeader(), path: { id: encounterId } } })),
  })
  const [editing, setEditing] = useState(false)
  const list = stays.data ?? []
  const current = list[0]?.ended_at === null ? list[0] : undefined

  return (
    <div className="panel">
      <div className="panel-head">
        <h2 className="flat">{t('Cama')}</h2>
        {admit && open && !editing && (
          <button type="button" onClick={() => setEditing(true)}>
            {current ? t('Trasladar') : t('Asignar cama')}
          </button>
        )}
      </div>
      <ErrorBox error={stays.error} />
      {editing && (
        <AssignForm encounterId={encounterId} transfer={!!current} onDone={() => {
          setEditing(false)
          void client.invalidateQueries({ queryKey: ['stays'] })
          void client.invalidateQueries({ queryKey: ['beds'] })
        }} />
      )}
      {!stays.isPending && list.length === 0 && !editing && <p>{t('Sin cama asignada.')}</p>}
      {list.length > 0 && (
        <ol className="stays">
          {list.map((s) => (
            <li key={s.id} className={s.ended_at ? 'past' : 'current'}>
              <span>
                <strong>{s.bed_code}</strong> · {s.ward_name}
              </span>
              <span className="sub">
                {s.ended_at
                  ? t('{from} a {to}', { from: formatDateTime(s.started_at), to: formatDateTime(s.ended_at) })
                  : t('Desde {when}', { when: formatDateTime(s.started_at) })}
                {s.end_reason === 'discharge' && ` · ${t('Egreso')}`}
              </span>
              {s.transfer_reason && <span className="sub">{t('Traslado: {why}', { why: s.transfer_reason })}</span>}
            </li>
          ))}
        </ol>
      )}
    </div>
  )
}

function AssignForm({ encounterId, transfer, onDone }: { encounterId: string; transfer: boolean; onDone: () => void }) {
  const beds = useBeds()
  const wards = useWards()
  const [bed, setBed] = useState('')
  const [reason, setReason] = useState('')
  const save = useMutation({
    mutationFn: async () =>
      unwrap(await api.PUT('/v1/encounters/{id}/bed', {
        params: { header: siteHeader(), path: { id: encounterId } },
        body: { bed_id: bed, reason: transfer ? reason : null },
      })),
    onSuccess: onDone,
  })
  const free = (beds.data ?? []).filter((b) => b.active && b.state === 'available')
  return (
    <form className="row" onSubmit={(e) => { e.preventDefault(); save.mutate() }}>
      <Field label={t('Cama disponible')}>
        <select required value={bed} onChange={(e) => setBed(e.target.value)}>
          <option value="">{free.length === 0 ? t('No hay camas disponibles') : t('Elige…')}</option>
          {wards.data?.map((w) => {
            const here = free.filter((b) => b.ward_id === w.id)
            return here.length > 0 && (
              <optgroup key={w.id} label={w.name}>
                {here.map((b) => <option key={b.id} value={b.id}>{b.code}{b.room ? ` (${t('habitación {r}', { r: b.room })})` : ''}</option>)}
              </optgroup>
            )
          })}
        </select>
      </Field>
      {transfer && (
        <Field label={t('Motivo del traslado')}>
          <input required minLength={3} maxLength={300} value={reason} onChange={(e) => setReason(e.target.value)} />
        </Field>
      )}
      <div className="actions">
        <button type="submit" className="primary" disabled={save.isPending}>{transfer ? t('Trasladar') : t('Asignar cama')}</button>
        <button type="button" onClick={onDone}>{t('Cancelar')}</button>
      </div>
      <ErrorBox error={save.error} />
    </form>
  )
}
