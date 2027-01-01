import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Link } from 'react-router'
import { api, ok, siteHeader, unwrap } from '../api/client'
import { useAuth } from '../auth/AuthContext'
import { formatDate, formatDateTime, t } from '../i18n'
import { ErrorBox, Field } from '../ui/ui'
import { CodeSearch, type Option } from './CodeSearch'
import { priorityLabel, routeLabel, routes, usePatientOrders, usePatientPrescriptions, type Order, type Prescription } from './api'

const searchCups = async (q: string): Promise<Option[]> =>
  unwrap(await api.GET('/v1/reference/cups', { params: { header: siteHeader(), query: { q } } })).map((c) => ({ code: c.code, label: c.description ?? '' }))
const searchIcd = async (q: string): Promise<Option[]> =>
  unwrap(await api.GET('/v1/reference/icd10', { params: { header: siteHeader(), query: { q } } })).map((c) => ({ code: c.code, label: c.description ?? '' }))

/** Órdenes y fórmulas de una atención: crearlas (si se puede), verlas y anular las propias. */
export function OrdersPanel({ encounterId, patientId, writable }: { encounterId: string; patientId: string; writable: boolean }) {
  const { can } = useAuth()
  const orders = usePatientOrders(patientId)
  const prescriptions = usePatientPrescriptions(patientId)
  const [form, setForm] = useState<'order' | 'prescription' | null>(null)
  const mineO = orders.data?.filter((o) => o.encounter_id === encounterId) ?? []
  const mineP = prescriptions.data?.filter((p) => p.encounter_id === encounterId) ?? []

  return (
    <>
      <div className="page-head sub">
        <h2>{t('Órdenes y fórmula médica')}</h2>
        {writable && !form && (
          <div className="actions">
            {can('clinical.order') && <button type="button" onClick={() => setForm('order')}>{t('Nueva orden')}</button>}
            {can('clinical.prescribe') && <button type="button" onClick={() => setForm('prescription')}>{t('Nueva fórmula')}</button>}
          </div>
        )}
      </div>
      {form === 'order' && <OrderForm encounterId={encounterId} patientId={patientId} onDone={() => setForm(null)} />}
      {form === 'prescription' && <PrescriptionForm encounterId={encounterId} patientId={patientId} onDone={() => setForm(null)} />}
      <ErrorBox error={orders.error ?? prescriptions.error} />
      {mineO.length === 0 && mineP.length === 0 && !orders.isPending && <p className="hint">{t('Aún no hay órdenes ni fórmulas en esta atención.')}</p>}
      {mineO.map((o) => <OrderCard key={o.id} order={o} patientId={patientId} />)}
      {mineP.map((p) => <PrescriptionCard key={p.id} p={p} patientId={patientId} />)}
    </>
  )
}

function OrderForm({ encounterId, patientId, onDone }: { encounterId: string; patientId: string; onDone: () => void }) {
  const { site } = useAuth()
  const client = useQueryClient()
  const [cups, setCups] = useState<Option | null>(null)
  const [dx, setDx] = useState<Option | null>(null)
  const [quantity, setQuantity] = useState(1)
  const [priority, setPriority] = useState<'routine' | 'urgent'>('routine')
  const [indication, setIndication] = useState('')
  const save = useMutation({
    mutationFn: async () =>
      unwrap(await api.POST('/v1/encounters/{id}/orders', {
        params: { header: siteHeader(), path: { id: encounterId } },
        body: { cups_code: cups?.code ?? '', quantity, priority, diagnosis_code: dx?.code ?? '', indication },
      })),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: ['orders', site, patientId] })
      onDone()
    },
  })
  return (
    <form className="panel" aria-label={t('Nueva orden')} onSubmit={(e) => { e.preventDefault(); save.mutate() }}>
      <h3>{t('Nueva orden de procedimiento')}</h3>
      <CodeSearch label={t('Procedimiento (CUPS)')} catalog="cups" search={searchCups} value={cups} onChange={setCups} />
      <CodeSearch label={t('Diagnóstico (CIE-10)')} catalog="icd10-order" search={searchIcd} value={dx} onChange={setDx} />
      <div className="row">
        <Field label={t('Cantidad')}>
          <input type="number" min={1} max={99} value={quantity} onChange={(e) => setQuantity(Number(e.target.value))} required />
        </Field>
        <Field label={t('Prioridad')}>
          <select value={priority} onChange={(e) => setPriority(e.target.value as 'routine' | 'urgent')}>
            <option value="routine">{priorityLabel('routine')}</option>
            <option value="urgent">{priorityLabel('urgent')}</option>
          </select>
        </Field>
      </div>
      <Field label={t('Indicación clínica')}>
        <textarea value={indication} onChange={(e) => setIndication(e.target.value)} rows={2} required minLength={3} maxLength={1000} />
      </Field>
      <ErrorBox error={save.error} />
      <div className="actions">
        <button type="submit" className="primary" disabled={save.isPending || !cups || !dx}>{t('Firmar orden')}</button>
        <button type="button" className="link" onClick={onDone}>{t('Cancelar')}</button>
      </div>
      <p className="hint">{t('Al firmarla no se puede cambiar: si sobra, se anula con el motivo.')}</p>
    </form>
  )
}

type Line = { med: Option | null; route: string; dose: string; frequency: number; days: number; total: number; indications: string; mipres: string; justification: string }
const newLine = (): Line => ({ med: null, route: 'oral', dose: '', frequency: 8, days: 5, total: 15, indications: '', mipres: '', justification: '' })

function PrescriptionForm({ encounterId, patientId, onDone }: { encounterId: string; patientId: string; onDone: () => void }) {
  const { site } = useAuth()
  const client = useQueryClient()
  const [dx, setDx] = useState<Option | null>(null)
  const [validDays, setValidDays] = useState(30)
  const [notes, setNotes] = useState('')
  const [lines, setLines] = useState<Line[]>([newLine()])
  // Medicamentos que no se financian con la UPC: se prescriben en MIPRES.
  const [mipresOnly, setMipresOnly] = useState<Set<string>>(() => new Set())
  const searchMeds = async (q: string): Promise<Option[]> => {
    const found = unwrap(await api.GET('/v1/reference/medications', { params: { header: siteHeader(), query: { q } } }))
    const extra = found.filter((m) => !m.upc_funded).map((m) => m.code)
    if (extra.length) setMipresOnly((prev) => new Set([...prev, ...extra]))
    return found.map((m) => ({ code: m.code, label: `${m.dci} ${m.concentration} · ${m.form}${m.upc_funded ? '' : ` · ${t('MIPRES')}`}` }))
  }
  const needsMipres = (l: Line) => !!l.med && mipresOnly.has(l.med.code)
  const set = (i: number, patch: Partial<Line>) => setLines(lines.map((l, j) => (j === i ? { ...l, ...patch } : l)))
  const save = useMutation({
    mutationFn: async () =>
      unwrap(await api.POST('/v1/encounters/{id}/prescriptions', {
        params: { header: siteHeader(), path: { id: encounterId } },
        body: {
          diagnosis_code: dx?.code ?? '', valid_days: validDays, notes: notes.trim() || null,
          items: lines.map((l) => ({ medication_code: l.med?.code ?? '', route: l.route as (typeof routes)[number], dose: l.dose, frequency_hours: l.frequency,
            duration_days: l.days, total_units: l.total, indications: l.indications.trim() || null,
            mipres_number: needsMipres(l) ? l.mipres.trim() : null, mipres_justification: needsMipres(l) ? l.justification.trim() : null })),
        },
      })),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: ['prescriptions', site, patientId] })
      onDone()
    },
  })
  return (
    <form className="panel" aria-label={t('Nueva fórmula')} onSubmit={(e) => { e.preventDefault(); save.mutate() }}>
      <h3>{t('Nueva fórmula médica')}</h3>
      <CodeSearch label={t('Diagnóstico (CIE-10)')} catalog="icd10-rx" search={searchIcd} value={dx} onChange={setDx} />
      {lines.map((l, i) => (
        <fieldset key={i} className="rx-line">
          <legend>{t('Medicamento {n}', { n: i + 1 })}</legend>
          <CodeSearch label={t('Nombre genérico (DCI)')} catalog="medications" search={searchMeds} value={l.med} onChange={(med) => set(i, { med })} />
          <div className="row cols-3">
            <Field label={t('Vía')}>
              <select value={l.route} onChange={(e) => set(i, { route: e.target.value })}>
                {routes.map((r) => <option key={r} value={r}>{routeLabel(r)}</option>)}
              </select>
            </Field>
            <Field label={t('Dosis')} hint={t('Por ejemplo: 1 tableta')}>
              <input value={l.dose} onChange={(e) => set(i, { dose: e.target.value })} required maxLength={60} />
            </Field>
            <Field label={t('Cada (horas)')}>
              <input type="number" min={1} max={168} value={l.frequency} onChange={(e) => set(i, { frequency: Number(e.target.value) })} required />
            </Field>
            <Field label={t('Durante (días)')}>
              <input type="number" min={1} max={365} value={l.days} onChange={(e) => set(i, { days: Number(e.target.value) })} required />
            </Field>
            <Field label={t('Total de unidades')}>
              <input type="number" min={1} max={9999} value={l.total} onChange={(e) => set(i, { total: Number(e.target.value) })} required />
            </Field>
            <Field label={t('Indicaciones')}>
              <input value={l.indications} onChange={(e) => set(i, { indications: e.target.value })} maxLength={500} />
            </Field>
          </div>
          {needsMipres(l) && (
            <div className="row">
              <Field label={t('Número de prescripción MIPRES')} hint={t('No se financia con la UPC: se prescribe primero en MIPRES (20 dígitos)')}>
                <input required inputMode="numeric" pattern="[0-9]{20}" maxLength={20} value={l.mipres} onChange={(e) => set(i, { mipres: e.target.value })} />
              </Field>
              <Field label={t('Justificación')}>
                <input required minLength={10} maxLength={1000} value={l.justification} onChange={(e) => set(i, { justification: e.target.value })} />
              </Field>
            </div>
          )}
          {lines.length > 1 && (
            <button type="button" className="link" onClick={() => setLines(lines.filter((_, j) => j !== i))}>{t('Quitar medicamento')}</button>
          )}
        </fieldset>
      ))}
      {lines.length < 20 && <button type="button" onClick={() => setLines([...lines, newLine()])}>{t('Agregar medicamento')}</button>}
      <div className="row">
        <Field label={t('Vigencia (días)')}>
          <input type="number" min={1} max={90} value={validDays} onChange={(e) => setValidDays(Number(e.target.value))} required />
        </Field>
        <Field label={t('Indicaciones generales')}>
          <input value={notes} onChange={(e) => setNotes(e.target.value)} maxLength={1000} />
        </Field>
      </div>
      <ErrorBox error={save.error} />
      <div className="actions">
        <button type="submit" className="primary" disabled={save.isPending || !dx || lines.some((l) => !l.med)}>{t('Firmar fórmula')}</button>
        <button type="button" className="link" onClick={onDone}>{t('Cancelar')}</button>
      </div>
      <p className="hint">{t('La fórmula lleva tu nombre y tu registro profesional (ReTHUS). Al firmarla no se puede cambiar: si sobra, se anula con el motivo.')}</p>
    </form>
  )
}

function CancelControl({ kind, id, patientId }: { kind: 'order' | 'prescription'; id: string; patientId: string }) {
  const { site } = useAuth()
  const client = useQueryClient()
  const [open, setOpen] = useState(false)
  const [reason, setReason] = useState('')
  const cancel = useMutation({
    mutationFn: async () => {
      const params = { header: siteHeader(), path: { id } }
      ok(kind === 'order'
        ? await api.POST('/v1/orders/{id}/cancel', { params, body: { reason } })
        : await api.POST('/v1/prescriptions/{id}/cancel', { params, body: { reason } }))
    },
    onSuccess: () => void client.invalidateQueries({ queryKey: [kind === 'order' ? 'orders' : 'prescriptions', site, patientId] }),
  })
  if (!open) return <button type="button" className="link" onClick={() => setOpen(true)}>{t('Anular')}</button>
  return (
    <form className="row compact" aria-label={t('Anular')} onSubmit={(e) => { e.preventDefault(); cancel.mutate() }}>
      <Field label={t('Motivo de la anulación')}>
        <input value={reason} onChange={(e) => setReason(e.target.value)} required minLength={10} maxLength={500} />
      </Field>
      <button type="submit" disabled={cancel.isPending}>{t('Anular')}</button>
      <button type="button" className="link" onClick={() => setOpen(false)}>{t('No')}</button>
      <ErrorBox error={cancel.error} />
    </form>
  )
}

function Cancelled({ c }: { c: { reason: string; cancelled_at: string } | null }) {
  if (!c) return null
  return <p className="cancelled">{t('Anulada el {when}: {reason}', { when: formatDateTime(c.cancelled_at), reason: c.reason })}</p>
}

function OrderCard({ order: o, patientId }: { order: Order; patientId: string }) {
  const { user } = useAuth()
  return (
    <article className={`panel order${o.cancellation ? ' is-cancelled' : ''}`}>
      <header>
        <strong>{o.procedure.code} · {o.procedure.description}</strong>
        <span className={`status ${o.priority === 'urgent' ? 'no_show' : 'booked'}`}>{priorityLabel(o.priority)}</span>
      </header>
      <p>{t('Cantidad {n} · Diagnóstico {dx} · {who}, {when}', { n: o.quantity, dx: o.diagnosis_code, who: o.author_name, when: formatDateTime(o.created_at) })}</p>
      <p>{o.indication}</p>
      <Cancelled c={o.cancellation} />
      {!o.cancellation && o.author_id === user.id && <CancelControl kind="order" id={o.id} patientId={patientId} />}
    </article>
  )
}

function PrescriptionCard({ p, patientId }: { p: Prescription; patientId: string }) {
  const { user } = useAuth()
  return (
    <article className={`panel prescription${p.cancellation ? ' is-cancelled' : ''}`}>
      <header>
        <strong>{t('Fórmula médica')} · {formatDateTime(p.created_at)}</strong>
        <span>{t('Vigente hasta {d}', { d: formatDate(p.valid_until) })}</span>
      </header>
      <ul className="rx-items">
        {p.items.map((it) => (
          <li key={it.line}>
            <strong>{it.dci} {it.concentration}</strong> · {it.form} · {routeLabel(it.route)} · {it.dose} {t('cada {h} h por {d} días', { h: it.frequency_hours, d: it.duration_days })} ·{' '}
            {t('Total {n} ({words})', { n: it.total_units, words: it.total_units_words })}
            {it.mipres_number && <> · {t('MIPRES {n}', { n: it.mipres_number })}</>}
          </li>
        ))}
      </ul>
      <Cancelled c={p.cancellation} />
      <div className="actions">
        {!p.cancellation && <Link className="button" to={`/encounters/${p.encounter_id}/prescriptions/${p.id}`}>{t('Imprimir fórmula')}</Link>}
        {!p.cancellation && p.author_id === user.id && <CancelControl kind="prescription" id={p.id} patientId={patientId} />}
      </div>
    </article>
  )
}
