import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { api, siteHeader, unwrap, type Schemas } from '../api/client'
import { useAuth } from '../auth/AuthContext'
import { bogotaDate, formatDate, formatTime, t } from '../i18n'
import { ErrorBox, Field } from '../ui/ui'
import { channelLabel, statusLabel, useServices } from './api'
import { SlotPicker } from './SlotPicker'

// Citas del paciente y asignación de una nueva. Si no hay cupo, admisiones
// registra la demanda insatisfecha.
export function PatientAppointments({ patientId }: { patientId: string }) {
  const { can, site } = useAuth()
  const client = useQueryClient()
  const key = ['patient', site, patientId, 'appointments']
  const list = useQuery({
    queryKey: key,
    queryFn: async () => unwrap(await api.GET('/v1/patients/{id}/appointments', { params: { header: siteHeader(), path: { id: patientId } } })),
  })
  const [booking, setBooking] = useState(false)
  // Las de los últimos 30 días y las que siguen asignadas.
  const [cutoff] = useState(() => Date.now() - 30 * 864e5)
  const upcoming = (list.data ?? []).filter((a) => a.status === 'booked' || Date.parse(a.starts_at) > cutoff)

  return (
    <>
      <div className="section-head">
        <h2>{t('Citas')}</h2>
        {can('admissions.manage') && !booking && (
          <button type="button" onClick={() => setBooking(true)}>{t('Asignar cita')}</button>
        )}
      </div>
      <ErrorBox error={list.error} />
      {booking && (
        <Booking patientId={patientId} onClose={() => setBooking(false)} onDone={() => {
          setBooking(false)
          void client.invalidateQueries({ queryKey: key })
        }} />
      )}
      {list.data && upcoming.length === 0 ? (
        <p className="hint">{t('Sin citas recientes ni próximas.')}</p>
      ) : (
        upcoming.length > 0 && (
          <table>
            <thead>
              <tr>
                <th scope="col">{t('Fecha')}</th>
                <th scope="col">{t('Servicio')}</th>
                <th scope="col">{t('Profesional')}</th>
                <th scope="col">{t('Estado')}</th>
              </tr>
            </thead>
            <tbody>
              {[...upcoming].reverse().map((a) => (
                <tr key={a.id}>
                  <td>
                    {formatDate(bogotaDate(new Date(a.starts_at)))} {formatTime(a.starts_at)}
                    <div className="hint">{a.room_code} · {channelLabel(a.channel)}</div>
                  </td>
                  <td>{a.service_name}</td>
                  <td>{a.practitioner.full_name}</td>
                  <td><span className={`status ${a.status}`}>{statusLabel(a.status)}</span></td>
                </tr>
              ))}
            </tbody>
          </table>
        )
      )}
    </>
  )
}

function Booking({ patientId, onDone, onClose }: { patientId: string; onDone: () => void; onClose: () => void }) {
  const services = useServices()
  const active = services.data?.filter((s) => s.active) ?? []
  const [serviceId, setServiceId] = useState('')
  const [channel, setChannel] = useState<Schemas['AppointmentChannel']>('in_person')
  const [desired, setDesired] = useState(bogotaDate)
  const [unmetSaved, setUnmetSaved] = useState(false)
  const params = { header: siteHeader() }
  const book = useMutation({
    mutationFn: async (s: Schemas['Slot']) =>
      unwrap(await api.POST('/v1/appointments', {
        params,
        body: { patient_id: patientId, block_id: s.block_id, starts_at: s.starts_at, channel, desired_date: desired },
      })),
    onSuccess: onDone,
  })
  const unmet = useMutation({
    mutationFn: async () => {
      const r = await api.POST('/v1/unmet-demand', { params, body: { patient_id: patientId, service_id: serviceId, channel, desired_date: desired } })
      if (r.error) unwrap(r)
    },
    onSuccess: () => setUnmetSaved(true),
  })
  const service = serviceId || active[0]?.id || ''

  return (
    <div className="panel" aria-label={t('Asignar cita')}>
      <div className="row">
        <Field label={t('Servicio')}>
          <select value={service} onChange={(e) => { setServiceId(e.target.value); setUnmetSaved(false) }}>
            {active.map((s) => (
              <option key={s.id} value={s.id}>{s.name}</option>
            ))}
          </select>
        </Field>
        <Field label={t('Canal')}>
          <select value={channel} onChange={(e) => setChannel(e.target.value as Schemas['AppointmentChannel'])}>
            <option value="in_person">{t('Presencial')}</option>
            <option value="phone">{t('Teléfono')}</option>
            <option value="web">{t('Web')}</option>
          </select>
        </Field>
        <Field label={t('Fecha que pide el paciente')} hint={t('Se usa para medir la oportunidad')}>
          <input type="date" required min={bogotaDate()} value={desired} onChange={(e) => setDesired(e.target.value)} />
        </Field>
      </div>
      <ErrorBox error={services.error ?? book.error ?? unmet.error} />
      {active.length === 0 && services.data ? (
        <p className="hint">{t('La sede no tiene servicios de consulta externa. Créalos en Agendas.')}</p>
      ) : (
        <SlotPicker serviceId={service} busy={book.isPending} onPick={(s) => book.mutate(s)} />
      )}
      <div className="actions">
        {service && (
          unmetSaved ? (
            <span className="hint">{t('Demanda insatisfecha registrada.')}</span>
          ) : (
            <button type="button" disabled={unmet.isPending} onClick={() => unmet.mutate()}>{t('No hay cupo que le sirva: registrar demanda insatisfecha')}</button>
          )
        )}
        <button type="button" className="link" onClick={onClose}>{t('Cerrar')}</button>
      </div>
    </div>
  )
}
