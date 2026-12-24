import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { useNavigate } from 'react-router'
import { api, siteHeader, unwrap } from '../api/client'
import { t } from '../i18n'
import { scopeLabel } from '../records/sections'
import { ErrorBox, Field } from '../ui/ui'
import { useClinicians } from './api'

const scopes = ['outpatient', 'emergency', 'inpatient'] as const

/** Admisiones abre una atención del paciente con su profesional tratante. */
export function OpenEncounter({ patientId }: { patientId: string }) {
  const navigate = useNavigate()
  const client = useQueryClient()
  const clinicians = useClinicians(true)
  const [scope, setScope] = useState<(typeof scopes)[number]>('outpatient')
  const [service, setService] = useState('')
  const [attending, setAttending] = useState('')
  const doctors = clinicians.data?.filter((c) => c.roles.includes('doctor')) ?? []

  const open = useMutation({
    mutationFn: async () =>
      unwrap(await api.POST('/v1/encounters', {
        params: { header: siteHeader() },
        body: { patient_id: patientId, scope, service: service.trim(), attending_id: attending },
      })),
    onSuccess: (e) => {
      void client.invalidateQueries({ queryKey: ['encounters'] })
      void navigate(`/encounters/${e.id}`)
    },
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    open.mutate()
  }

  return (
    <form className="panel" onSubmit={submit} aria-label={t('Abrir atención')}>
      <h2>{t('Abrir atención')}</h2>
      <div className="row">
        <Field label={t('Ámbito')}>
          <select value={scope} onChange={(e) => setScope(e.target.value as (typeof scopes)[number])}>
            {scopes.map((s) => (
              <option key={s} value={s}>
                {scopeLabel(s)}
              </option>
            ))}
          </select>
        </Field>
        <Field label={t('Servicio')} hint={t('Por ejemplo: Medicina general')}>
          <input required minLength={2} maxLength={120} value={service} onChange={(e) => setService(e.target.value)} />
        </Field>
        <Field label={t('Profesional tratante')}>
          <select required value={attending} onChange={(e) => setAttending(e.target.value)}>
            <option value="">{t('Elige…')}</option>
            {doctors.map((c) => (
              <option key={c.user_id} value={c.user_id}>
                {c.full_name}
              </option>
            ))}
          </select>
        </Field>
      </div>
      <ErrorBox error={open.error ?? clinicians.error} />
      <button type="submit" className="primary" disabled={open.isPending}>
        {t('Abrir atención')}
      </button>
    </form>
  )
}
