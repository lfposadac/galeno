import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { api, siteHeader, unwrap, type Schemas } from '../api/client'
import { t } from '../i18n'
import { ErrorBox, Field } from '../ui/ui'
import { DiagnosisPicker } from './DiagnosisPicker'
import { kindLabel, sectionLabel, sectionsOf, type Kind } from './sections'

type Note = Schemas['Note']
type Content = Schemas['NoteContent']['content']

export type EditorMode =
  | { kind: 'new'; encounterId: string; kinds: Kind[] }
  | { kind: 'draft'; note: Note }
  | { kind: 'amend'; note: Note }

/** Escribe un borrador nuevo, edita uno propio o corrige una nota firmada. */
export function NoteEditor({ mode, onDone }: { mode: EditorMode; onDone: () => void }) {
  const client = useQueryClient()
  const initial = mode.kind === 'new' ? undefined : mode.note
  const [kind, setKind] = useState<Kind>(initial ? (initial.kind as Kind) : mode.kind === 'new' ? mode.kinds[0]! : 'consultation')
  const [content, setContent] = useState<Record<string, string>>(initial?.content ?? {})
  const [diagnoses, setDiagnoses] = useState<Schemas['Diagnosis'][]>(initial?.diagnoses ?? [])
  const [reason, setReason] = useState('')

  const save = useMutation({
    mutationFn: async () => {
      const filled = Object.fromEntries(Object.entries(content).filter(([k, v]) => sectionsOf[kind].includes(k as never) && v.trim() !== ''))
      const body = { content: filled as Content, diagnoses: kind === 'nursing' ? [] : diagnoses }
      if (mode.kind === 'new')
        return unwrap(await api.POST('/v1/encounters/{id}/notes', { params: { header: siteHeader(), path: { id: mode.encounterId } }, body: { ...body, kind } }))
      if (mode.kind === 'draft') return unwrap(await api.PUT('/v1/notes/{id}', { params: { header: siteHeader(), path: { id: mode.note.id } }, body }))
      return unwrap(await api.POST('/v1/notes/{id}/amend', { params: { header: siteHeader(), path: { id: mode.note.id } }, body: { ...body, reason: reason.trim() } }))
    },
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: ['record'] })
      onDone()
    },
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    save.mutate()
  }
  const title =
    mode.kind === 'new' ? t('Nueva nota') : mode.kind === 'draft' ? t('Editar borrador') : t('Corregir nota firmada')

  return (
    <form className="panel editor" onSubmit={submit} aria-label={title}>
      <h2>{title}</h2>
      {mode.kind === 'new' && mode.kinds.length > 1 && (
        <Field label={t('Tipo de nota')}>
          <select value={kind} onChange={(e) => setKind(e.target.value as Kind)}>
            {mode.kinds.map((k) => (
              <option key={k} value={k}>
                {kindLabel(k)}
              </option>
            ))}
          </select>
        </Field>
      )}
      {mode.kind === 'amend' && (
        <Field label={t('Motivo de la corrección')} hint={t('Entre 10 y 500 caracteres. La nota original se conserva.')}>
          <textarea required minLength={10} maxLength={500} rows={2} value={reason} onChange={(e) => setReason(e.target.value)} />
        </Field>
      )}
      {sectionsOf[kind].map((s) => (
        <Field key={s} label={sectionLabel(s)}>
          <textarea rows={s === 'vital_signs' || s === 'reason' ? 2 : 4} maxLength={10000} value={content[s] ?? ''}
            onChange={(e) => setContent((c) => ({ ...c, [s]: e.target.value }))} />
        </Field>
      ))}
      {kind !== 'nursing' && <DiagnosisPicker value={diagnoses} onChange={setDiagnoses} />}
      <p className="hint">{t('Se guarda como borrador. Solo tú lo ves hasta que lo firmes; firmado, ya no se puede cambiar.')}</p>
      <ErrorBox error={save.error} />
      <div className="actions">
        <button type="submit" className="primary" disabled={save.isPending}>
          {t('Guardar borrador')}
        </button>
        <button type="button" onClick={onDone}>
          {t('Cancelar')}
        </button>
      </div>
    </form>
  )
}
