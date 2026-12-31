import { TemplateFieldsView } from './templates'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { api, siteHeader, unwrap, type Schemas } from '../api/client'
import { useAuth } from '../auth/AuthContext'
import { formatDateTime, t } from '../i18n'
import { ErrorBox } from '../ui/ui'
import { diagnosisType, kindLabel, permissionOf, sectionLabel, sectionsOf, type Kind } from './sections'

type Note = Schemas['Note']

/** Una nota con sus secciones, diagnósticos y estado; firma y corrección. */
export function NoteView({ note, canWrite, onEdit, onAmend }: { note: Note; canWrite: boolean; onEdit: () => void; onAmend: () => void }) {
  const { user, can } = useAuth()
  const client = useQueryClient()
  const sign = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/notes/{id}/sign', { params: { header: siteHeader(), path: { id: note.id } } })),
    onSuccess: () => client.invalidateQueries({ queryKey: ['record'] }),
  })
  const kind = note.kind as Kind
  const mine = note.author_id === user.id
  const order = sectionsOf[kind]
  const sections = Object.keys(note.content).sort((a, b) => order.indexOf(a as never) - order.indexOf(b as never))
  const replaced = note.superseded_by !== null
  const mayAmend = canWrite && note.status === 'signed' && !replaced && can(permissionOf[kind])

  return (
    <article className={`note ${note.status} ${replaced ? 'replaced' : ''}`} aria-labelledby={`note-${note.id}`}>
      <header>
        <h3 id={`note-${note.id}`}>
          {kindLabel(kind)} · {note.author_name}
        </h3>
        <p className="hint">
          {note.status === 'draft' ? t('Borrador') : t('Firmada {when}', { when: formatDateTime(note.signed_at ?? note.created_at) })}
          {replaced && ` · ${t('Reemplazada por una corrección')}`}
        </p>
      </header>
      {note.amend_reason && (
        <p className="amend">
          <strong>{t('Corrección:')}</strong> {note.amend_reason}
        </p>
      )}
      {note.template && note.fields && <TemplateFieldsView template={note.template} fields={note.fields} />}
      <dl>
        {sections.map((s) => (
          <div key={s}>
            <dt>{sectionLabel(s)}</dt>
            <dd>{note.content[s]}</dd>
          </div>
        ))}
      </dl>
      {note.diagnoses.length > 0 && (
        <ul className="dx">
          {note.diagnoses.map((d) => (
            <li key={d.code}>
              <strong>{d.code}</strong> {d.description} · {d.role === 'principal' ? t('Principal') : t('Relacionado')} · {diagnosisType(d.type)}
            </li>
          ))}
        </ul>
      )}
      <ErrorBox error={sign.error} />
      {(note.status === 'draft' && mine) || mayAmend ? (
        <div className="actions">
          {note.status === 'draft' && mine && (
            <>
              <button type="button" className="primary" disabled={sign.isPending} onClick={() => sign.mutate()}>
                {t('Firmar')}
              </button>
              <button type="button" onClick={onEdit}>
                {t('Editar')}
              </button>
            </>
          )}
          {mayAmend && (
            <button type="button" onClick={onAmend}>
              {t('Corregir')}
            </button>
          )}
        </div>
      ) : null}
    </article>
  )
}
