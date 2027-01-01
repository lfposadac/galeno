import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { Link, useParams } from 'react-router'
import { api, siteHeader, unwrap, type Schemas } from '../api/client'
import { useAuth } from '../auth/AuthContext'
import { formatDate, formatDateTime, t } from '../i18n'
import { conditionLabel } from '../records/sections'
import { ErrorBox, Field, Loading } from '../ui/ui'
import { SupplySheet } from './SupplySheet'
import { priorityLabel, surgeryRoleLabel, surgeryStatusLabel, techniqueLabel, useSurgery, type SurgeryDetail } from './api'

const localInput = (d: Date) => new Date(d.getTime() - d.getTimezoneOffset() * 60_000).toISOString().slice(0, 16)
const sexLabel = (s: string) => ({ M: t('Masculino'), F: t('Femenino'), I: t('Indeterminado') })[s] ?? s
const opt = (v: string) => (v.trim() === '' ? null : v.trim())

/**
 * Una cirugía: estado, equipo, descripción quirúrgica y registro de anestesia
 * con los datos de los numerales 4 y 5 del anexo técnico 1 de la Resolución
 * 2284 de 2023 (sustituido por la Resolución 1885 de 2024). Se imprime.
 */
export function SurgeryPage() {
  const { id = '' } = useParams()
  const { user, can } = useAuth()
  const client = useQueryClient()
  const surgery = useSurgery(id)
  // La hoja de gastos se registra hasta 24 horas después de terminar; el servidor lo vuelve a revisar.
  const [openedAt] = useState(() => Date.now())
  const [form, setForm] = useState<'complete' | 'fix' | 'anesthesia' | 'fix-anesthesia' | 'cancel' | null>(null)
  const refresh = () => {
    void client.invalidateQueries({ queryKey: ['surgery'] })
    void client.invalidateQueries({ queryKey: ['surgeries'] })
    setForm(null)
  }
  const start = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/surgeries/{id}/start', { params: { header: siteHeader(), path: { id } } })),
    onSuccess: refresh,
  })
  if (surgery.isPending) return <Loading />
  if (surgery.error) return <ErrorBox error={surgery.error} />
  const g = surgery.data
  const role = g.team?.find((m) => m.user_id === user.id)?.role
  const writer = can('clinical.write')
  const d = g.description
  const a = g.anesthesia

  return (
    <section>
      <div className="page-head no-print">
        <h1>{t('Cirugía')}</h1>
        <div className="actions">
          <Link className="button" to={`/encounters/${g.encounter_id}`}>{t('Volver a la atención')}</Link>
          <Link className="button" to="/surgery">{t('Tablero de cirugía')}</Link>
          <button type="button" onClick={() => window.print()}>{t('Imprimir')}</button>
        </div>
      </div>

      <div className="actionbar no-print">
        <p>
          <strong>{surgeryStatusLabel(g.status)}</strong>
          {g.started_at && ` · ${t('entrada a sala {when}', { when: formatDateTime(g.started_at) })}`}
          {g.cancel_reason && ` · ${g.cancel_reason}`}
        </p>
        <div className="actions">
          {g.status === 'scheduled' && role && writer && (
            <button type="button" className="primary" disabled={start.isPending} onClick={() => start.mutate()}>{t('Entrada a sala')}</button>
          )}
          {g.status === 'in_progress' && role === 'surgeon' && writer && !form && (
            <button type="button" className="primary" onClick={() => setForm('complete')}>{t('Terminar y describir')}</button>
          )}
          {(g.status === 'in_progress' || g.status === 'completed') && role === 'anesthesiologist' && writer && !a && !form && (
            <button type="button" onClick={() => setForm('anesthesia')}>{t('Registro de anestesia')}</button>
          )}
          {g.status === 'scheduled' && (role === 'surgeon' || can('admissions.manage')) && !form && (
            <button type="button" onClick={() => setForm('cancel')}>{t('Cancelar cirugía')}</button>
          )}
        </div>
      </div>
      <ErrorBox error={start.error} />
      {form === 'cancel' && <CancelForm id={id} onDone={refresh} onClose={() => setForm(null)} />}
      {(form === 'complete' || form === 'fix') && (
        <DescriptionForm g={g} fix={form === 'fix' ? d ?? undefined : undefined} onDone={refresh} onClose={() => setForm(null)} />
      )}
      {(form === 'anesthesia' || form === 'fix-anesthesia') && (
        <AnesthesiaForm g={g} fix={form === 'fix-anesthesia' ? a ?? undefined : undefined} onDone={refresh} onClose={() => setForm(null)} />
      )}

      <article className="rx-sheet surgery-sheet">
        <header>
          <div>
            <strong className="rx-site">{t('Descripción quirúrgica')}</strong>
            <span>{g.room_code} · {priorityLabel(g.priority)} · {formatDateTime(g.scheduled_start)}</span>
          </div>
        </header>
        <dl className="rx-facts">
          <div><dt>{t('Paciente')}</dt><dd>{g.patient_name}</dd></div>
          <div><dt>{t('Documento')}</dt><dd>{g.patient_document}</dd></div>
          <div><dt>{t('Fecha de nacimiento y sexo')}</dt><dd>{formatDate(g.patient_birth_date)} · {sexLabel(g.patient_sex)}</dd></div>
          <div><dt>{t('Diagnóstico prequirúrgico')}</dt><dd>{g.pre_diagnosis}</dd></div>
          <div><dt>{t('Diagnóstico posquirúrgico')}</dt><dd>{d?.post_diagnosis ?? '—'}</dd></div>
          <div><dt>{t('Inicio y fin')}</dt><dd>{d ? `${formatDateTime(d.started_at)} – ${formatDateTime(d.ended_at)}` : '—'}</dd></div>
        </dl>
        <h2 className="flat">{t('Procedimientos')}</h2>
        <ul>{g.procedures?.map((p) => <li key={p.line}><strong>{p.code}</strong> {p.description}</li>)}</ul>
        {d ? (
          <>
            {d.correction_reason && <p className="amend"><strong>{t('Corrección:')}</strong> {d.correction_reason}</p>}
            <dl className="epicrisis-sections">
              <div><dt>{t('Descripción del procedimiento')}</dt><dd>{d.description}</dd></div>
              <div><dt>{t('Hallazgos')}</dt><dd>{d.findings}</dd></div>
              {d.complications && <div><dt>{t('Complicaciones y su manejo')}</dt><dd>{d.complications}</dd></div>}
              {d.devices && <div><dt>{t('Dispositivos médicos y material de osteosíntesis')}</dt><dd>{d.devices}</dd></div>}
              {d.medications && <div><dt>{t('Medicamentos no anestésicos')}</dt><dd>{d.medications}</dd></div>}
              <div>
                <dt>{t('Muestras a patología')}</dt>
                <dd>{d.specimens === 0 ? t('Ninguna') : `${d.specimens} · ${d.specimens_note}`}</dd>
              </div>
              {d.note && <div><dt>{t('Nota aclaratoria')}</dt><dd>{d.note}</dd></div>}
              <div><dt>{t('Condición al salir')}</dt><dd>{conditionLabel(d.condition)}</dd></div>
            </dl>
            {role === 'surgeon' && writer && !form && (
              <button type="button" className="link no-print" onClick={() => setForm('fix')}>{t('Corregir la descripción')}</button>
            )}
          </>
        ) : (
          <p className="sub">{g.status === 'cancelled' ? t('La cirugía se canceló.') : t('La descripción se escribe al terminar la cirugía.')}</p>
        )}
        <h2 className="flat">{t('Equipo')}</h2>
        <table className="team-table">
          <tbody>
            {g.team?.map((m) => (
              <tr key={m.user_id}>
                <th scope="row">{surgeryRoleLabel(m.role)}</th>
                <td>{m.full_name}</td>
                <td>{m.document ?? '—'}</td>
                <td>{m.rethus ? `ReTHUS ${m.rethus}` : ''}</td>
              </tr>
            ))}
          </tbody>
        </table>

        <h2 className="flat">{t('Registro de anestesia')}</h2>
        {a ? (
          <>
            {a.correction_reason && <p className="amend"><strong>{t('Corrección:')}</strong> {a.correction_reason}</p>}
            <dl className="rx-facts">
              <div><dt>{t('Técnica')}</dt><dd>{techniqueLabel(a.technique)}{a.asa_class ? ` · ASA ${a.asa_class}` : ''}</dd></div>
              <div><dt>{t('Inicio y fin')}</dt><dd>{formatDateTime(a.started_at)} – {formatDateTime(a.ended_at)}</dd></div>
              <div><dt>{t('Condición al salir')}</dt><dd>{conditionLabel(a.condition)}</dd></div>
              <div><dt>{t('Registró')}</dt><dd>{a.recorded_by_name}</dd></div>
            </dl>
            <dl className="epicrisis-sections">
              <div><dt>{t('Medicamentos y hemoderivados')}</dt><dd>{a.medications}</dd></div>
              {a.complications && <div><dt>{t('Complicaciones y su manejo')}</dt><dd>{a.complications}</dd></div>}
            </dl>
            {role === 'anesthesiologist' && writer && !form && (
              <button type="button" className="link no-print" onClick={() => setForm('fix-anesthesia')}>{t('Corregir el registro de anestesia')}</button>
            )}
          </>
        ) : (
          <p className="sub">{t('Sin registro de anestesia.')}</p>
        )}
      </article>
      {g.status !== 'scheduled' && g.status !== 'cancelled' && (
        <SupplySheet id={g.id} inTeam={!!role}
          open={g.status === 'in_progress' || (g.status === 'completed' && !!g.ended_at && Date.parse(g.ended_at) >= openedAt - 24 * 3600_000)} />
      )}
    </section>
  )
}

function CancelForm({ id, onDone, onClose }: { id: string; onDone: () => void; onClose: () => void }) {
  const [reason, setReason] = useState('')
  const save = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/surgeries/{id}/cancel', { params: { header: siteHeader(), path: { id } }, body: { reason } })),
    onSuccess: onDone,
  })
  return (
    <form className="panel" onSubmit={(e) => { e.preventDefault(); save.mutate() }}>
      <Field label={t('Motivo de la cancelación')}>
        <input required minLength={10} maxLength={500} value={reason} onChange={(e) => setReason(e.target.value)} />
      </Field>
      <div className="actions">
        <button type="submit" className="primary" disabled={save.isPending}>{t('Cancelar cirugía')}</button>
        <button type="button" onClick={onClose}>{t('Volver')}</button>
      </div>
      <ErrorBox error={save.error} />
    </form>
  )
}

function DescriptionForm({ g, fix, onDone, onClose }: { g: SurgeryDetail; fix?: Schemas['SurgeryDescription']; onDone: () => void; onClose: () => void }) {
  const [v, setV] = useState({
    ended_at: localInput(fix ? new Date(fix.ended_at) : new Date()), description: fix?.description ?? '', findings: fix?.findings ?? '',
    complications: fix?.complications ?? '', devices: fix?.devices ?? '', medications: fix?.medications ?? '',
    specimens: String(fix?.specimens ?? 0), specimens_note: fix?.specimens_note ?? '', post_diagnosis: fix?.post_diagnosis ?? g.pre_diagnosis,
    note: fix?.note ?? '', condition: fix?.condition ?? 'alive', reason: '',
  })
  const set = (k: keyof typeof v, x: string) => setV((c) => ({ ...c, [k]: x }))
  const save = useMutation({
    mutationFn: async () => {
      const body: Schemas['SurgeryDescriptionInput'] = {
        ended_at: new Date(v.ended_at).toISOString(), description: v.description, findings: v.findings, complications: opt(v.complications),
        devices: opt(v.devices), medications: opt(v.medications), specimens: Number(v.specimens), specimens_note: Number(v.specimens) > 0 ? opt(v.specimens_note) : null,
        post_diagnosis: v.post_diagnosis, note: opt(v.note), condition: v.condition as 'alive',
      }
      const params = { header: siteHeader(), path: { id: g.id } }
      if (fix) return unwrap(await api.POST('/v1/surgeries/{id}/description', { params, body: { ...body, supersedes: fix.id, correction_reason: v.reason } }))
      return unwrap(await api.POST('/v1/surgeries/{id}/complete', { params, body }))
    },
    onSuccess: onDone,
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    save.mutate()
  }
  return (
    <form className="panel editor" onSubmit={submit} aria-label={t('Descripción quirúrgica')}>
      <h2 className="flat">{fix ? t('Corregir la descripción') : t('Terminar la cirugía')}</h2>
      <div className="fur-grid">
        <Field label={t('Hora de fin')}><input type="datetime-local" required value={v.ended_at} max={localInput(new Date())} onChange={(e) => set('ended_at', e.target.value)} /></Field>
        <Field label={t('Diagnóstico posquirúrgico (CIE-10)')}><input required value={v.post_diagnosis} onChange={(e) => set('post_diagnosis', e.target.value)} /></Field>
        <Field label={t('Muestras a patología')}><input type="number" min={0} max={50} value={v.specimens} onChange={(e) => set('specimens', e.target.value)} /></Field>
        <Field label={t('Condición al salir')}>
          <select value={v.condition} onChange={(e) => set('condition', e.target.value)}>
            <option value="alive">{conditionLabel('alive')}</option>
            <option value="dead">{conditionLabel('dead')}</option>
          </select>
        </Field>
      </div>
      <Field label={t('Descripción del procedimiento')}><textarea required rows={5} minLength={20} maxLength={10000} value={v.description} onChange={(e) => set('description', e.target.value)} /></Field>
      <Field label={t('Hallazgos')}><textarea required rows={3} value={v.findings} onChange={(e) => set('findings', e.target.value)} /></Field>
      {Number(v.specimens) > 0 && (
        <Field label={t('Qué muestras se enviaron')}><input required value={v.specimens_note} onChange={(e) => set('specimens_note', e.target.value)} /></Field>
      )}
      <Field label={t('Complicaciones y su manejo')} hint={t('Vacío si no hubo')}><textarea rows={2} value={v.complications} onChange={(e) => set('complications', e.target.value)} /></Field>
      <Field label={t('Dispositivos médicos y material de osteosíntesis')} hint={t('Si hay hoja de gastos, puede ir vacío')}>
        <textarea rows={2} value={v.devices} onChange={(e) => set('devices', e.target.value)} />
      </Field>
      <Field label={t('Medicamentos no anestésicos (denominación común)')}><textarea rows={2} value={v.medications} onChange={(e) => set('medications', e.target.value)} /></Field>
      <Field label={t('Nota aclaratoria')}><textarea rows={2} value={v.note} onChange={(e) => set('note', e.target.value)} /></Field>
      {fix && (
        <Field label={t('Motivo de la corrección')}><input required minLength={10} maxLength={500} value={v.reason} onChange={(e) => set('reason', e.target.value)} /></Field>
      )}
      <p className="hint">{t('Guardada, no se modifica: se corrige con una versión nueva que conserva la anterior.')}</p>
      <div className="actions">
        <button type="submit" className="primary" disabled={save.isPending}>{fix ? t('Guardar corrección') : t('Terminar cirugía')}</button>
        <button type="button" onClick={onClose}>{t('Cancelar')}</button>
      </div>
      <ErrorBox error={save.error} />
    </form>
  )
}

function AnesthesiaForm({ g, fix, onDone, onClose }: { g: SurgeryDetail; fix?: Schemas['AnesthesiaRecord']; onDone: () => void; onClose: () => void }) {
  const [v, setV] = useState(() => ({
    technique: fix?.technique ?? 'general', asa: fix?.asa_class ? String(fix.asa_class) : '',
    started_at: localInput(fix ? new Date(fix.started_at) : g.started_at ? new Date(g.started_at) : new Date()),
    ended_at: localInput(fix ? new Date(fix.ended_at) : new Date()),
    medications: fix?.medications ?? '', complications: fix?.complications ?? '', condition: fix?.condition ?? 'alive', reason: '',
  }))
  const set = (k: keyof typeof v, x: string) => setV((c) => ({ ...c, [k]: x }))
  const save = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/surgeries/{id}/anesthesia', {
      params: { header: siteHeader(), path: { id: g.id } },
      body: {
        technique: v.technique as 'general', asa_class: v.asa ? Number(v.asa) : null, started_at: new Date(v.started_at).toISOString(),
        ended_at: new Date(v.ended_at).toISOString(), medications: v.medications, complications: opt(v.complications), condition: v.condition as 'alive',
        ...(fix ? { supersedes: fix.id, correction_reason: v.reason } : {}),
      },
    })),
    onSuccess: onDone,
  })
  return (
    <form className="panel editor" onSubmit={(e) => { e.preventDefault(); save.mutate() }} aria-label={t('Registro de anestesia')}>
      <h2 className="flat">{fix ? t('Corregir el registro de anestesia') : t('Registro de anestesia')}</h2>
      <div className="fur-grid">
        <Field label={t('Técnica')}>
          <select value={v.technique} onChange={(e) => set('technique', e.target.value)}>
            {(['general', 'regional', 'local'] as const).map((x) => <option key={x} value={x}>{techniqueLabel(x)}</option>)}
          </select>
        </Field>
        <Field label={t('Clase ASA')}>
          <select value={v.asa} onChange={(e) => set('asa', e.target.value)}>
            <option value="">—</option>
            {[1, 2, 3, 4, 5, 6].map((n) => <option key={n} value={n}>ASA {n}</option>)}
          </select>
        </Field>
        <Field label={t('Inicio')}><input type="datetime-local" required value={v.started_at} onChange={(e) => set('started_at', e.target.value)} /></Field>
        <Field label={t('Fin')}><input type="datetime-local" required value={v.ended_at} max={localInput(new Date())} onChange={(e) => set('ended_at', e.target.value)} /></Field>
        <Field label={t('Condición al salir')}>
          <select value={v.condition} onChange={(e) => set('condition', e.target.value)}>
            <option value="alive">{conditionLabel('alive')}</option>
            <option value="dead">{conditionLabel('dead')}</option>
          </select>
        </Field>
      </div>
      <Field label={t('Medicamentos y hemoderivados (denominación común)')}>
        <textarea required rows={3} value={v.medications} onChange={(e) => set('medications', e.target.value)} />
      </Field>
      <Field label={t('Complicaciones y su manejo')} hint={t('Vacío si no hubo')}><textarea rows={2} value={v.complications} onChange={(e) => set('complications', e.target.value)} /></Field>
      {fix && (
        <Field label={t('Motivo de la corrección')}><input required minLength={10} maxLength={500} value={v.reason} onChange={(e) => set('reason', e.target.value)} /></Field>
      )}
      <div className="actions">
        <button type="submit" className="primary" disabled={save.isPending}>{fix ? t('Guardar corrección') : t('Guardar')}</button>
        <button type="button" onClick={onClose}>{t('Cancelar')}</button>
      </div>
      <ErrorBox error={save.error} />
    </form>
  )
}
