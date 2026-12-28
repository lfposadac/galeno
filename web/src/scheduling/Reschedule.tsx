import { useMutation } from '@tanstack/react-query'
import { useState } from 'react'
import { api, siteHeader, unwrap } from '../api/client'
import { t } from '../i18n'
import { ErrorBox, Field } from '../ui/ui'
import type { Appointment } from './api'
import { SlotPicker } from './SlotPicker'

// Reschedule mueve una cita a otro cupo del mismo servicio.
export function Reschedule({ appointment, onDone }: { appointment: Appointment; onDone: () => void }) {
  const [by, setBy] = useState<'patient' | 'institution'>('patient')
  const move = useMutation({
    mutationFn: async (slot: { block_id: string; starts_at: string }) =>
      unwrap(await api.POST('/v1/appointments/{id}/reschedule', {
        params: { header: siteHeader(), path: { id: appointment.id } },
        body: { block_id: slot.block_id, starts_at: slot.starts_at, by },
      })),
    onSuccess: onDone,
  })
  return (
    <div aria-label={t('Reprogramar cita')}>
      <div className="row">
        <Field label={t('La pide')} hint={t('Si la pide la institución, la oportunidad se mide desde la solicitud original')}>
          <select value={by} onChange={(e) => setBy(e.target.value as 'patient' | 'institution')}>
            <option value="patient">{t('El paciente')}</option>
            <option value="institution">{t('La institución')}</option>
          </select>
        </Field>
      </div>
      <SlotPicker serviceId={appointment.service_id} busy={move.isPending} onPick={(s) => move.mutate(s)} />
      <ErrorBox error={move.error} />
    </div>
  )
}
