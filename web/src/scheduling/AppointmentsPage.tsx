import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Link } from 'react-router'
import { api, siteHeader, unwrap } from '../api/client'
import { useAuth } from '../auth/AuthContext'
import { useClinicians } from '../encounters/api'
import { bogotaDate, formatTime, t } from '../i18n'
import { Empty, ErrorBox, Field, Loading, PageHead } from '../ui/ui'
import { addDays, channelLabel, partyLabel, statusLabel, type Appointment } from './api'
import { Reschedule } from './Reschedule'

// Citas del día: admisiones marca asistencia, cancela y reprograma; cada
// profesional ve su propia agenda.
export function AppointmentsPage() {
  const { site, can, user } = useAuth()
  const manage = can('admissions.manage')
  const [date, setDate] = useState(bogotaDate)
  const clinicians = useClinicians(manage)
  const [who, setWho] = useState(manage ? '' : (user?.id ?? ''))
  const key = ['appointments', site, date, who]
  const list = useQuery({
    queryKey: key,
    queryFn: async () =>
      unwrap(await api.GET('/v1/appointments', { params: { header: siteHeader(), query: { date, ...(who ? { practitioner_id: who } : {}) } } })),
  })

  return (
    <section>
      <PageHead title={t('Citas del día')} />
      <div className="row compact">
        <Field label={t('Fecha')}>
          <input type="date" value={date} onChange={(e) => e.target.value && setDate(e.target.value)} />
        </Field>
        {manage && (
          <Field label={t('Profesional')}>
            <select value={who} onChange={(e) => setWho(e.target.value)}>
              <option value="">{t('Todos')}</option>
              {clinicians.data?.map((c) => (
                <option key={c.user_id} value={c.user_id}>{c.full_name}</option>
              ))}
            </select>
          </Field>
        )}
        <div className="actions" style={{ marginTop: '1.75rem' }}>
          <button type="button" onClick={() => setDate(addDays(date, -1))}>{t('Día anterior')}</button>
          <button type="button" onClick={() => setDate(addDays(date, 1))}>{t('Día siguiente')}</button>
        </div>
      </div>
      <ErrorBox error={list.error} />
      {list.isPending ? (
        <Loading />
      ) : list.data && list.data.length === 0 ? (
        <Empty>{t('No hay citas este día.')}</Empty>
      ) : (
        <table>
          <thead>
            <tr>
              <th scope="col">{t('Hora')}</th>
              <th scope="col">{t('Paciente')}</th>
              <th scope="col">{t('Servicio')}</th>
              <th scope="col">{t('Profesional')}</th>
              <th scope="col">{t('Estado')}</th>
              {manage && <th scope="col"><span className="sr-only">{t('Acciones')}</span></th>}
            </tr>
          </thead>
          <tbody>
            {list.data?.map((a) => (
              <AppointmentRow key={a.id} a={a} manage={manage} queryKey={key} />
            ))}
          </tbody>
        </table>
      )}
    </section>
  )
}

function AppointmentRow({ a, manage, queryKey }: { a: Appointment; manage: boolean; queryKey: unknown[] }) {
  const client = useQueryClient()
  const [mode, setMode] = useState<'' | 'cancel' | 'move'>('')
  const [reason, setReason] = useState('')
  const [by, setBy] = useState<'patient' | 'institution'>('patient')
  const done = () => {
    setMode('')
    void client.invalidateQueries({ queryKey })
  }
  const params = { header: siteHeader(), path: { id: a.id } }
  const attend = useMutation({
    mutationFn: async (status: 'attended' | 'no_show') => unwrap(await api.POST('/v1/appointments/{id}/attendance', { params, body: { status } })),
    onSuccess: done,
  })
  const cancel = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/appointments/{id}/cancel', { params, body: { reason, by } })),
    onSuccess: done,
  })
  const booked = a.status === 'booked'
  return (
    <>
      <tr>
        <td>
          {formatTime(a.starts_at)}
          <div className="hint">{a.room_code}</div>
        </td>
        <td>
          <Link to={`/patients/${a.patient.id}`}>{a.patient.full_name}</Link>
          <div className="hint">
            {a.patient.document_type} {a.patient.document_number} · {channelLabel(a.channel)}
          </div>
        </td>
        <td>{a.service_name}</td>
        <td>{a.practitioner.full_name}</td>
        <td>
          <span className={`status ${a.status}`}>{statusLabel(a.status)}</span>
          {a.status === 'cancelled' && a.cancelled_by && (
            <div className="hint">{t('Por {who}: {reason}', { who: partyLabel(a.cancelled_by), reason: a.cancel_reason ?? '' })}</div>
          )}
        </td>
        {manage && (
          <td>
            {booked && (
              <div className="actions">
                <button type="button" disabled={attend.isPending} onClick={() => attend.mutate('attended')}>{t('Asistió')}</button>
                <button type="button" disabled={attend.isPending} onClick={() => attend.mutate('no_show')}>{t('No asistió')}</button>
                <button type="button" className="link" onClick={() => setMode(mode === 'move' ? '' : 'move')}>{t('Reprogramar')}</button>
                <button type="button" className="link" onClick={() => setMode(mode === 'cancel' ? '' : 'cancel')}>{t('Cancelar')}</button>
              </div>
            )}
            <ErrorBox error={attend.error} />
          </td>
        )}
      </tr>
      {mode !== '' && (
        <tr>
          <td colSpan={6}>
            {mode === 'cancel' ? (
              <form
                className="row"
                aria-label={t('Cancelar cita')}
                onSubmit={(e) => {
                  e.preventDefault()
                  cancel.mutate()
                }}
              >
                <Field label={t('Motivo')}>
                  <input required minLength={3} maxLength={300} value={reason} onChange={(e) => setReason(e.target.value)} />
                </Field>
                <Field label={t('La pide')}>
                  <select value={by} onChange={(e) => setBy(e.target.value as 'patient' | 'institution')}>
                    <option value="patient">{t('El paciente')}</option>
                    <option value="institution">{t('La institución')}</option>
                  </select>
                </Field>
                <button type="submit" className="primary" disabled={cancel.isPending}>{t('Cancelar cita')}</button>
                <ErrorBox error={cancel.error} />
              </form>
            ) : (
              <Reschedule appointment={a} onDone={done} />
            )}
          </td>
        </tr>
      )}
    </>
  )
}
