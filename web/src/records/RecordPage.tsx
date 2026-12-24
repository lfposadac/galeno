import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { Link, useParams } from 'react-router'
import { api, ApiError, siteHeader, unwrap } from '../api/client'
import { useRecord } from '../encounters/api'
import { t } from '../i18n'
import { Empty, ErrorBox, Field, Loading, PageHead } from '../ui/ui'
import { NoteView } from './NoteView'

/** Historia clínica del paciente en la institución (notas firmadas y borradores propios). */
export function RecordPage() {
  const { id = '' } = useParams()
  const record = useRecord(id)
  const noCare = record.error instanceof ApiError && record.error.status === 403

  return (
    <section>
      <PageHead title={t('Historia clínica')} actions={<Link to={`/patients/${id}`}>{t('Datos del paciente')}</Link>} />
      {record.isPending && <Loading />}
      {noCare ? <EmergencyAccess patientId={id} /> : <ErrorBox error={record.error} />}
      {record.data && record.data.length === 0 && <Empty>{t('Aún no hay notas.')}</Empty>}
      {record.data?.map((n) => (
        <div key={n.id}>
          <p className="hint">
            <Link to={`/encounters/${n.encounter_id}`}>{t('Ver la atención')}</Link>
          </p>
          <NoteView note={n} canWrite={false} onEdit={() => undefined} onAmend={() => undefined} />
        </div>
      ))}
    </section>
  )
}

/** Sin relación de cuidado: acceso de emergencia justificado, por dos horas. */
function EmergencyAccess({ patientId }: { patientId: string }) {
  const client = useQueryClient()
  const [reason, setReason] = useState('')
  const grant = useMutation({
    mutationFn: async () =>
      unwrap(await api.POST('/v1/patients/{id}/emergency-access', {
        params: { header: siteHeader(), path: { id: patientId } },
        body: { reason: reason.trim() },
      })),
    onSuccess: () => client.invalidateQueries({ queryKey: ['record'] }),
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    grant.mutate()
  }
  return (
    <form className="panel warning" onSubmit={submit} aria-label={t('Acceso de emergencia')}>
      <h2>{t('No estás en el equipo de ninguna atención de este paciente')}</h2>
      <p>
        {t('Si es una urgencia puedes abrir un acceso de emergencia por dos horas. Queda en la bitácora y auditoría interna lo revisará.')}
      </p>
      <Field label={t('Justificación')} hint={t('Entre 20 y 500 caracteres')}>
        <textarea required minLength={20} maxLength={500} rows={3} value={reason} onChange={(e) => setReason(e.target.value)} />
      </Field>
      <ErrorBox error={grant.error} />
      <button type="submit" className="primary" disabled={grant.isPending}>
        {t('Abrir acceso de emergencia')}
      </button>
    </form>
  )
}
