import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { api, siteHeader, unwrap, type Schemas } from '../api/client'
import { useAuth } from '../auth/AuthContext'
import { bogotaDate, formatDate, formatTime, t } from '../i18n'
import { Empty, ErrorBox, Field, Loading } from '../ui/ui'
import { addDays } from './api'

type Slot = Schemas['Slot']

// SlotPicker muestra los cupos libres de un servicio por día, desde una fecha,
// dos semanas hacia adelante. Elegir un cupo llama onPick.
export function SlotPicker({ serviceId, onPick, busy }: { serviceId: string; onPick: (s: Slot) => void; busy?: boolean }) {
  const { site } = useAuth()
  const [from, setFrom] = useState(bogotaDate)
  const to = addDays(from, 13)
  const slots = useQuery({
    queryKey: ['slots', site, serviceId, from],
    enabled: serviceId !== '',
    queryFn: async () =>
      unwrap(await api.GET('/v1/schedule/slots', { params: { header: siteHeader(), query: { service_id: serviceId, from, to } } })),
  })
  const byDay = new Map<string, Slot[]>()
  for (const s of slots.data ?? []) {
    const d = bogotaDate(new Date(s.starts_at))
    byDay.set(d, [...(byDay.get(d) ?? []), s])
  }
  return (
    <div>
      <div className="row compact">
        <Field label={t('Cupos desde')} hint={t('Se muestran dos semanas')}>
          <input type="date" value={from} min={bogotaDate()} onChange={(e) => e.target.value && setFrom(e.target.value)} />
        </Field>
      </div>
      <ErrorBox error={slots.error} />
      {serviceId === '' ? null : slots.isPending ? (
        <Loading />
      ) : byDay.size === 0 ? (
        <Empty>{t('No hay cupos libres en estas dos semanas.')}</Empty>
      ) : (
        <div className="slots">
          {[...byDay].map(([d, list]) => (
            <div key={d}>
              <h3>{formatDate(d)}</h3>
              <div className="times">
                {list.map((s) => (
                  <button key={s.block_id + s.starts_at} type="button" disabled={busy} onClick={() => onPick(s)}
                    title={`${s.practitioner.full_name} · ${s.room_code}`}
                    aria-label={t('{time} con {who}, consultorio {room}', { time: formatTime(s.starts_at), who: s.practitioner.full_name, room: s.room_code })}>
                    {formatTime(s.starts_at)}
                  </button>
                ))}
              </div>
            </div>
          ))}
        </div>
      )}
    </div>
  )
}
