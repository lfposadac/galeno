import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { api, siteHeader, unwrap } from '../api/client'
import { useAuth } from '../auth/AuthContext'
import { useClinicians } from '../encounters/api'
import { bogotaDate, formatDate, formatTime, t } from '../i18n'
import { Empty, ErrorBox, Field, Loading, PageHead } from '../ui/ui'
import { addDays, useRooms, useServices, weekdayLabels } from './api'

// Agendas: servicios, consultorios y franjas de los profesionales de la sede.
export function AgendasPage() {
  const { can } = useAuth()
  const manage = can('admissions.manage')
  return (
    <section>
      <PageHead title={t('Agendas')} />
      {manage && <OpenAgenda />}
      <Blocks manage={manage} />
      <div className="row" style={{ alignItems: 'stretch' }}>
        <div style={{ flex: '1 1 22rem' }}><ServicesPanel manage={manage} /></div>
        <div style={{ flex: '1 1 22rem' }}><RoomsPanel manage={manage} /></div>
      </div>
    </section>
  )
}

function OpenAgenda() {
  const { site } = useAuth()
  const client = useQueryClient()
  const services = useServices()
  const rooms = useRooms()
  const clinicians = useClinicians(true)
  const today = bogotaDate()
  const [f, setF] = useState({ service_id: '', room_id: '', practitioner_id: '', from: today, to: addDays(today, 27), start: '08:00', end: '12:00', slot_minutes: 20 })
  const [days, setDays] = useState([1, 2, 3, 4, 5])
  const open = useMutation({
    mutationFn: async () =>
      unwrap(await api.POST('/v1/schedule/blocks', {
        params: { header: siteHeader() },
        body: {
          ...f,
          service_id: f.service_id || services.data?.find((s) => s.active)?.id || '',
          room_id: f.room_id || rooms.data?.find((r) => r.active)?.id || '',
          practitioner_id: f.practitioner_id || clinicians.data?.[0]?.user_id || '',
          weekdays: days,
        },
      })),
    onSuccess: () => void client.invalidateQueries({ queryKey: ['blocks', site] }),
  })
  const set = (k: keyof typeof f) => (e: { target: { value: string } }) =>
    setF({ ...f, [k]: k === 'slot_minutes' ? Number(e.target.value) : e.target.value })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    open.mutate()
  }
  return (
    <form className="panel" onSubmit={submit} aria-label={t('Abrir agenda')}>
      <h2>{t('Abrir agenda')}</h2>
      <div className="row">
        <Field label={t('Profesional')}>
          <select value={f.practitioner_id} onChange={set('practitioner_id')}>
            {clinicians.data?.map((c) => <option key={c.user_id} value={c.user_id}>{c.full_name}</option>)}
          </select>
        </Field>
        <Field label={t('Servicio')}>
          <select value={f.service_id} onChange={set('service_id')}>
            {services.data?.filter((s) => s.active).map((s) => <option key={s.id} value={s.id}>{s.name}</option>)}
          </select>
        </Field>
        <Field label={t('Consultorio')}>
          <select value={f.room_id} onChange={set('room_id')}>
            {rooms.data?.filter((r) => r.active).map((r) => <option key={r.id} value={r.id}>{r.code} · {r.name}</option>)}
          </select>
        </Field>
        <Field label={t('Minutos por cupo')}><input type="number" required min={5} max={240} value={f.slot_minutes} onChange={set('slot_minutes')} /></Field>
      </div>
      <div className="row">
        <Field label={t('Desde')}><input type="date" required value={f.from} onChange={set('from')} /></Field>
        <Field label={t('Hasta')} hint={t('Hasta 92 días')}><input type="date" required value={f.to} onChange={set('to')} /></Field>
        <Field label={t('Hora de inicio')}><input type="time" required value={f.start} onChange={set('start')} /></Field>
        <Field label={t('Hora de fin')}><input type="time" required value={f.end} onChange={set('end')} /></Field>
      </div>
      <fieldset className="weekdays">
        <legend>{t('Días')}</legend>
        {weekdayLabels().map((label, i) => (
          <label key={label} className="check">
            <input type="checkbox" checked={days.includes(i + 1)}
              onChange={(e) => setDays(e.target.checked ? [...days, i + 1].sort() : days.filter((d) => d !== i + 1))} />
            {label}
          </label>
        ))}
      </fieldset>
      <ErrorBox error={open.error ?? services.error ?? rooms.error ?? clinicians.error} />
      {open.data && <p className="hint">{t('Se abrieron {n} franjas.', { n: open.data.length })}</p>}
      <button type="submit" className="primary" disabled={open.isPending}>{t('Abrir agenda')}</button>
    </form>
  )
}

function Blocks({ manage }: { manage: boolean }) {
  const { site } = useAuth()
  const client = useQueryClient()
  const [from, setFrom] = useState(bogotaDate)
  const to = addDays(from, 6)
  const blocks = useQuery({
    queryKey: ['blocks', site, from],
    queryFn: async () => unwrap(await api.GET('/v1/schedule/blocks', { params: { header: siteHeader(), query: { from, to } } })),
  })
  const cancel = useMutation({
    mutationFn: async (id: string) => {
      const r = await api.POST('/v1/schedule/blocks/{id}/cancel', { params: { header: siteHeader(), path: { id } } })
      if (r.error) unwrap(r)
    },
    onSuccess: () => void client.invalidateQueries({ queryKey: ['blocks', site] }),
  })
  return (
    <>
      <div className="section-head">
        <h2>{t('Semana del {date}', { date: formatDate(from) })}</h2>
        <div className="actions">
          <button type="button" onClick={() => setFrom(addDays(from, -7))}>{t('Semana anterior')}</button>
          <button type="button" onClick={() => setFrom(addDays(from, 7))}>{t('Semana siguiente')}</button>
        </div>
      </div>
      <ErrorBox error={blocks.error ?? cancel.error} />
      {blocks.isPending ? (
        <Loading />
      ) : blocks.data?.length === 0 ? (
        <Empty>{t('No hay agenda abierta esta semana.')}</Empty>
      ) : (
        <table>
          <thead>
            <tr>
              <th scope="col">{t('Día')}</th>
              <th scope="col">{t('Horario')}</th>
              <th scope="col">{t('Profesional')}</th>
              <th scope="col">{t('Servicio')}</th>
              <th scope="col">{t('Ocupación')}</th>
              {manage && <th scope="col"><span className="sr-only">{t('Acciones')}</span></th>}
            </tr>
          </thead>
          <tbody>
            {blocks.data?.map((b) => (
              <tr key={b.id}>
                <td>{formatDate(bogotaDate(new Date(b.starts_at)))}</td>
                <td>
                  {formatTime(b.starts_at)}–{formatTime(b.ends_at)}
                  <div className="hint">{b.room_code} · {t('{n} min', { n: b.slot_minutes })}</div>
                </td>
                <td>{b.practitioner.full_name}</td>
                <td>{b.service_name}</td>
                <td>{t('{booked} de {capacity}', { booked: b.booked, capacity: b.capacity })}</td>
                {manage && (
                  <td>
                    {b.booked === 0 && (
                      <button type="button" className="link" disabled={cancel.isPending} onClick={() => cancel.mutate(b.id)}>{t('Retirar')}</button>
                    )}
                  </td>
                )}
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </>
  )
}

function ServicesPanel({ manage }: { manage: boolean }) {
  const { site } = useAuth()
  const client = useQueryClient()
  const services = useServices()
  const [name, setName] = useState('')
  const [code, setCode] = useState('')
  const create = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/services', { params: { header: siteHeader() }, body: { name, reps_code: code || null } })),
    onSuccess: () => {
      setName('')
      setCode('')
      void client.invalidateQueries({ queryKey: ['services', site] })
    },
  })
  return (
    <div className="panel">
      <h2>{t('Servicios')}</h2>
      <ul className="plain">
        {services.data?.map((s) => (
          <li key={s.id}>{s.name}{s.reps_code && <span className="hint"> · REPS {s.reps_code}</span>}</li>
        ))}
      </ul>
      {manage && (
        <form className="row" aria-label={t('Crear servicio')} onSubmit={(e) => { e.preventDefault(); create.mutate() }}>
          <Field label={t('Nombre')}><input required minLength={2} maxLength={120} value={name} onChange={(e) => setName(e.target.value)} /></Field>
          <Field label={t('Código REPS')} hint={t('Opcional')}><input inputMode="numeric" pattern="[0-9]{3,4}" value={code} onChange={(e) => setCode(e.target.value)} /></Field>
          <button type="submit" disabled={create.isPending}>{t('Crear')}</button>
        </form>
      )}
      <ErrorBox error={services.error ?? create.error} />
    </div>
  )
}

function RoomsPanel({ manage }: { manage: boolean }) {
  const { site } = useAuth()
  const client = useQueryClient()
  const rooms = useRooms()
  const [code, setCode] = useState('')
  const [name, setName] = useState('')
  const create = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/rooms', { params: { header: siteHeader() }, body: { code: code.toUpperCase(), name } })),
    onSuccess: () => {
      setCode('')
      setName('')
      void client.invalidateQueries({ queryKey: ['rooms', site] })
    },
  })
  return (
    <div className="panel">
      <h2>{t('Consultorios')}</h2>
      <ul className="plain">
        {rooms.data?.map((r) => <li key={r.id}>{r.code} · {r.name}</li>)}
      </ul>
      {manage && (
        <form className="row" aria-label={t('Crear consultorio')} onSubmit={(e) => { e.preventDefault(); create.mutate() }}>
          <Field label={t('Código')}><input required pattern="[A-Za-z0-9\-]{1,12}" value={code} onChange={(e) => setCode(e.target.value)} /></Field>
          <Field label={t('Nombre')}><input required minLength={2} maxLength={80} value={name} onChange={(e) => setName(e.target.value)} /></Field>
          <button type="submit" disabled={create.isPending}>{t('Crear')}</button>
        </form>
      )}
      <ErrorBox error={rooms.error ?? create.error} />
    </div>
  )
}
