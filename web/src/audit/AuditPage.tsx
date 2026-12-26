import { useInfiniteQuery, useMutation, useQuery } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { api, unwrap } from '../api/client'
import { formatDateTime, t } from '../i18n'
import { Empty, ErrorBox, Field, Loading, PageHead, ShortId } from '../ui/ui'

type Filter = { action?: string; actor_id?: string; patient_id?: string }

const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i

/** Bitácora de accesos para auditoría interna: quién hizo qué, sin datos clínicos. */
export function AuditPage() {
  const [action, setAction] = useState('')
  const [actor, setActor] = useState('')
  const [patient, setPatient] = useState('')
  const [filter, setFilter] = useState<Filter>({})

  const events = useInfiniteQuery({
    queryKey: ['audit', filter],
    initialPageParam: undefined as number | undefined,
    queryFn: async ({ pageParam }) =>
      unwrap(await api.GET('/v1/audit/events', { params: { query: { ...filter, before_seq: pageParam, limit: 50 } } })),
    getNextPageParam: (last) => (last.length === 50 ? last[last.length - 1]!.seq : undefined),
  })
  const verify = useMutation({ mutationFn: async () => unwrap(await api.GET('/v1/audit/verify')) })
  const outbox = useQuery({ queryKey: ['outbox'], queryFn: async () => unwrap(await api.GET('/v1/interop/outbox')) })

  const submit = (e: FormEvent) => {
    e.preventDefault()
    setFilter({
      action: action.trim() || undefined,
      actor_id: uuid.test(actor.trim()) ? actor.trim() : undefined,
      patient_id: uuid.test(patient.trim()) ? patient.trim() : undefined,
    })
  }
  const rows = events.data?.pages.flat() ?? []

  return (
    <section>
      <PageHead title={t('Bitácora')}
        actions={
          <button type="button" disabled={verify.isPending} onClick={() => verify.mutate()}>
            {t('Verificar la cadena')}
          </button>
        } />
      {verify.data && (
        <p className={verify.data.intact ? 'notice ok' : 'error'} role="status">
          {verify.data.intact
            ? t('La cadena de hashes está íntegra: ningún evento fue alterado ni borrado.')
            : t('La cadena se rompe en el evento {seq}: hay un evento alterado o borrado.', { seq: verify.data.broken_seq ?? '?' })}
        </p>
      )}
      <ErrorBox error={verify.error} />

      <form className="panel row" onSubmit={submit} aria-label={t('Filtrar la bitácora')}>
        <Field label={t('Acción')} hint={t('Por ejemplo: records.read')}>
          <input value={action} onChange={(e) => setAction(e.target.value)} />
        </Field>
        <Field label={t('Usuario (id)')}>
          <input value={actor} onChange={(e) => setActor(e.target.value)} />
        </Field>
        <Field label={t('Paciente (id)')}>
          <input value={patient} onChange={(e) => setPatient(e.target.value)} />
        </Field>
        <button type="submit">{t('Filtrar')}</button>
      </form>

      <ErrorBox error={events.error} />
      {events.isPending && <Loading />}
      {!events.isPending && rows.length === 0 && <Empty>{t('Sin eventos.')}</Empty>}
      {rows.length > 0 && (
        <table className="audit">
          <thead>
            <tr>
              <th scope="col">#</th>
              <th scope="col">{t('Fecha')}</th>
              <th scope="col">{t('Acción')}</th>
              <th scope="col">{t('Recurso')}</th>
              <th scope="col">{t('Usuario')}</th>
              <th scope="col">{t('Paciente')}</th>
              <th scope="col">{t('Justificación')}</th>
            </tr>
          </thead>
          <tbody>
            {rows.map((e) => (
              <tr key={e.seq}>
                <td>{e.seq}</td>
                <td>{formatDateTime(e.at)}</td>
                <td>
                  <code>{e.action}</code>
                </td>
                <td>
                  {e.resource_type}
                  {e.resource_id && <div className="hint"><ShortId id={e.resource_id} /></div>}
                </td>
                <td className="id">{e.actor_id ? <ShortId id={e.actor_id} /> : t('sistema')}</td>
                <td className="id">{e.patient_id ? <ShortId id={e.patient_id} /> : '—'}</td>
                <td>{e.reason ?? ''}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {events.hasNextPage && (
        <button type="button" className="more" disabled={events.isFetchingNextPage} onClick={() => void events.fetchNextPage()}>
          {t('Cargar más')}
        </button>
      )}

      <h2>{t('Envíos a terceros')}</h2>
      <p className="hint">{t('Procesado: el documento se armó y se guardó, y se entregó si hay un destino configurado.')}</p>
      <ErrorBox error={outbox.error} />
      {outbox.data?.length === 0 && <Empty>{t('Aún no hay envíos.')}</Empty>}
      {outbox.data && outbox.data.length > 0 && (
        <table>
          <thead>
            <tr>
              <th scope="col">{t('Tema')}</th>
              <th scope="col">{t('Pendientes')}</th>
              <th scope="col">{t('Procesados')}</th>
              <th scope="col">{t('Descartados')}</th>
            </tr>
          </thead>
          <tbody>
            {outbox.data.map((s) => (
              <tr key={s.topic}>
                <td>
                  <code>{s.topic}</code>
                </td>
                <td>{s.pending}</td>
                <td>{s.sent}</td>
                <td className={s.dead > 0 ? 'danger' : ''}>{s.dead}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </section>
  )
}
