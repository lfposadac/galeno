import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { api, ok, unwrap } from '../api/client'
import { formatDateTime, t } from '../i18n'
import { Empty, ErrorBox, Field, Loading, PageHead, ShortId } from '../ui/ui'

/** Auditoría interna revisa cada acceso de emergencia (nunca el propio). */
export function EmergencyReviewPage() {
  const pending = useQuery({
    queryKey: ['emergency-access'],
    queryFn: async () => unwrap(await api.GET('/v1/emergency-access')),
  })
  return (
    <section>
      <PageHead title={t('Accesos de emergencia por revisar')} />
      <ErrorBox error={pending.error} />
      {pending.isPending && <Loading />}
      {pending.data?.length === 0 && <Empty>{t('No hay accesos pendientes.')}</Empty>}
      {pending.data?.map((a) => <Review key={a.id} access={a} />)}
    </section>
  )
}

function Review({ access }: { access: { id: string; user_id: string; patient_id: string; reason: string; granted_at: string; expires_at: string } }) {
  const client = useQueryClient()
  const [note, setNote] = useState('')
  const review = useMutation({
    mutationFn: async (justified: boolean) =>
      ok(await api.POST('/v1/emergency-access/{id}/review', { params: { path: { id: access.id } }, body: { justified, note: note.trim() } })),
    onSuccess: () => client.invalidateQueries({ queryKey: ['emergency-access'] }),
  })
  return (
    <article className="panel">
      <p>
        <strong>{t('Usuario')}</strong> <ShortId id={access.user_id} /> · <strong>{t('Paciente')}</strong> <ShortId id={access.patient_id} />
      </p>
      <p className="hint">
        {formatDateTime(access.granted_at)} → {formatDateTime(access.expires_at)}
      </p>
      <blockquote>{access.reason}</blockquote>
      <Field label={t('Nota de la revisión')} hint={t('Entre 5 y 500 caracteres')}>
        <textarea minLength={5} maxLength={500} rows={2} value={note} onChange={(e) => setNote(e.target.value)} />
      </Field>
      <ErrorBox error={review.error} />
      <div className="actions">
        <button type="button" className="primary" disabled={review.isPending || note.trim().length < 5} onClick={() => review.mutate(true)}>
          {t('Justificado')}
        </button>
        <button type="button" disabled={review.isPending || note.trim().length < 5} onClick={() => review.mutate(false)}>
          {t('No justificado')}
        </button>
      </div>
    </article>
  )
}
