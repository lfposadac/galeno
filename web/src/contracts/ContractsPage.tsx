import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { api, siteHeader, unwrap, type Schemas } from '../api/client'
import { formatDate, formatDateTime, t } from '../i18n'
import { Empty, ErrorBox, Field, Loading } from '../ui/ui'

type Contract = Schemas['Contract']
type Modality = Contract['modality']

const money = (x: number) => x.toLocaleString('es-CO', { style: 'currency', currency: 'COP', maximumFractionDigits: 0 })
export const modalityLabel = (m: string) =>
  ({ event: t('Pago por evento'), capitation: t('Capitación'), global_prospective: t('Pago global prospectivo'), package: t('Paquete o canasta') })[m] ?? m
const prospective = (m: string) => m === 'capitation' || m === 'global_prospective'
const today = () => new Date().toLocaleDateString('en-CA', { timeZone: 'America/Bogota' })

/** Contratos con pagadores: vigencia, modalidad, tarifas y servicios. */
export function ContractsPage() {
  const [open, setOpen] = useState<string | null>(null)
  const [creating, setCreating] = useState(false)
  const list = useQuery({ queryKey: ['contracts'], queryFn: async () => unwrap(await api.GET('/v1/contracts', { params: { header: siteHeader(), query: {} } })) })
  if (open) return <ContractPage id={open} onClose={() => setOpen(null)} />
  return (
    <section>
      <div className="page-head"><h1>{t('Contratos')}</h1></div>
      {!creating && <div className="actions"><button type="button" className="primary" onClick={() => setCreating(true)}>{t('Nuevo contrato')}</button></div>}
      {creating && <ContractForm onDone={(id) => { setCreating(false); if (id) setOpen(id) }} />}
      <ErrorBox error={list.error} />
      {list.isPending ? <Loading /> : (list.data ?? []).length === 0 ? <Empty>{t('No hay contratos registrados.')}</Empty> : (
        <div className="table-scroll">
          <table className="stock">
            <thead><tr><th scope="col">{t('Contrato')}</th><th scope="col">{t('Pagador')}</th><th scope="col">{t('Modalidad')}</th><th scope="col">{t('Vigencia')}</th><th scope="col">{t('Estado')}</th></tr></thead>
            <tbody>
              {list.data!.map((c) => (
                <tr key={c.id} className={c.expiring ? 'low' : undefined}>
                  <th scope="row"><button type="button" className="link" onClick={() => setOpen(c.id)}>{c.number}</button></th>
                  <td>{c.payer_name}</td>
                  <td>{modalityLabel(c.modality)}{c.manual && <span className="sub">{c.manual} {c.adjustment_pct !== 0 && `${c.adjustment_pct > 0 ? '+' : ''}${c.adjustment_pct} %`}</span>}</td>
                  <td>{formatDate(c.valid_from)} – {formatDate(c.valid_to)}</td>
                  <td><StatusTag c={c} /></td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  )
}

function StatusTag({ c }: { c: Contract }) {
  if (c.status === 'terminated') return <span className="tag">{t('Terminado')}</span>
  if (c.expiring) return <span className="tag warn">{t('Vence en {n} días', { n: c.expires_in_days })}</span>
  if (c.current) return <span className="tag ok">{t('Vigente')}</span>
  return <span className="tag">{c.valid_from > today() ? t('Por empezar') : t('Vencido')}</span>
}

function ContractForm({ onDone }: { onDone: (id?: string) => void }) {
  const client = useQueryClient()
  const payers = useQuery({ queryKey: ['payers'], queryFn: async () => unwrap(await api.GET('/v1/payers', { params: { header: siteHeader() } })) })
  const manuals = useQuery({ queryKey: ['tariff-manuals'], queryFn: async () => unwrap(await api.GET('/v1/tariff-manuals', { params: { header: siteHeader() } })) })
  const [f, setF] = useState({ payer_id: '', number: '', modality: 'event' as Modality, manual: '', adjustment_pct: '0', valid_from: today(), valid_to: '',
    cap_amount: '', alert_pct: '80', members: '', monthly_rate: '', global_amount: '' })
  const set = (k: keyof typeof f) => (e: { target: { value: string } }) => setF({ ...f, [k]: e.target.value })
  const num = (v: string) => (v.trim() ? Number(v.replace(/\./g, '').replace(',', '.')) : null)
  const create = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/contracts', { params: { header: siteHeader() }, body: {
      payer_id: f.payer_id, number: f.number, modality: f.modality, manual: f.manual || null, adjustment_pct: num(f.adjustment_pct) ?? 0,
      valid_from: f.valid_from, valid_to: f.valid_to, cap_amount: num(f.cap_amount), alert_pct: num(f.alert_pct),
      members: f.modality === 'capitation' ? num(f.members) : null, monthly_rate: f.modality === 'capitation' ? num(f.monthly_rate) : null,
      global_amount: f.modality === 'global_prospective' ? num(f.global_amount) : null } })),
    onSuccess: (c) => { void client.invalidateQueries({ queryKey: ['contracts'] }); onDone(c.id) },
  })
  return (
    <form className="panel" onSubmit={(e) => { e.preventDefault(); create.mutate() }}>
      <h2 className="flat">{t('Nuevo contrato')}</h2>
      <div className="row">
        <Field label={t('Pagador')}>
          <select required value={f.payer_id} onChange={set('payer_id')}>
            <option value="">{t('Elige…')}</option>
            {(payers.data ?? []).filter((p) => p.active).map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
          </select>
        </Field>
        <Field label={t('Número del contrato')}><input required maxLength={30} value={f.number} onChange={set('number')} /></Field>
        <Field label={t('Modalidad de pago')}>
          <select value={f.modality} onChange={set('modality')}>
            {(['event', 'package', 'capitation', 'global_prospective'] as const).map((m) => <option key={m} value={m}>{modalityLabel(m)}</option>)}
          </select>
        </Field>
      </div>
      <div className="row">
        <Field label={t('Desde')}><input type="date" required value={f.valid_from} onChange={set('valid_from')} /></Field>
        <Field label={t('Hasta')}><input type="date" required value={f.valid_to} onChange={set('valid_to')} /></Field>
        <Field label={t('Tope del contrato (opcional)')}><input inputMode="numeric" value={f.cap_amount} onChange={set('cap_amount')} /></Field>
        <Field label={t('Alerta de ejecución (%)')}><input inputMode="decimal" required value={f.alert_pct} onChange={set('alert_pct')} /></Field>
      </div>
      {f.modality === 'capitation' && (
        <div className="row">
          <Field label={t('Población asignada')}><input inputMode="numeric" required value={f.members} onChange={set('members')} /></Field>
          <Field label={t('Valor por persona al mes')}><input inputMode="numeric" required value={f.monthly_rate} onChange={set('monthly_rate')} /></Field>
        </div>
      )}
      {f.modality === 'global_prospective' && (
        <div className="row"><Field label={t('Valor del periodo')}><input inputMode="numeric" required value={f.global_amount} onChange={set('global_amount')} /></Field></div>
      )}
      {!prospective(f.modality) && (
        <div className="row">
          <Field label={t('Manual tarifario')} hint={t('Sin manual, cada servicio lleva su precio propio.')}>
            <select value={f.manual} onChange={set('manual')}>
              <option value="">{t('Ninguno')}</option>
              {(manuals.data ?? []).map((m) => <option key={m.code} value={m.code}>{m.name}</option>)}
            </select>
          </Field>
          <Field label={t('Ajuste sobre el manual (%)')} hint={t('Por ejemplo, -8 es el manual menos 8 %.')}>
            <input inputMode="decimal" disabled={!f.manual} value={f.adjustment_pct} onChange={set('adjustment_pct')} />
          </Field>
        </div>
      )}
      <div className="actions">
        <button type="submit" className="primary" disabled={create.isPending}>{t('Crear contrato')}</button>
        <button type="button" onClick={() => onDone()}>{t('Cancelar')}</button>
      </div>
      <ErrorBox error={create.error} />
    </form>
  )
}

function ContractPage({ id, onClose }: { id: string; onClose: () => void }) {
  const client = useQueryClient()
  const c = useQuery({ queryKey: ['contract', id], queryFn: async () => unwrap(await api.GET('/v1/contracts/{id}', { params: { header: siteHeader(), path: { id } } })) })
  const [reason, setReason] = useState('')
  const [ending, setEnding] = useState(false)
  const done = () => { void client.invalidateQueries({ queryKey: ['contract', id] }); void client.invalidateQueries({ queryKey: ['contracts'] }) }
  const terminate = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/contracts/{id}/terminate', { params: { header: siteHeader(), path: { id } }, body: { reason } })),
    onSuccess: () => { setEnding(false); done() },
  })
  if (c.isPending) return <Loading />
  if (!c.data) return <ErrorBox error={c.error} />
  const x = c.data
  return (
    <section>
      <div className="page-head">
        <h1>{x.number}</h1>
        <button type="button" onClick={onClose}>{t('Volver a contratos')}</button>
      </div>
      <h2>{x.payer_name}</h2>
      <dl className="facts">
          <dt>{t('Modalidad')}</dt><dd>{modalityLabel(x.modality)}</dd>
          <dt>{t('Vigencia')}</dt><dd>{formatDate(x.valid_from)} – {formatDate(x.valid_to)} <StatusTag c={x} /></dd>
          {x.manual && <><dt>{t('Manual')}</dt><dd>{x.manual}{x.adjustment_pct !== 0 && ` · ${x.adjustment_pct > 0 ? '+' : ''}${x.adjustment_pct} %`}</dd></>}
          {x.cap_amount != null && <><dt>{t('Tope')}</dt><dd>{money(x.cap_amount)} · {t('alerta al {p} %', { p: x.alert_pct })}</dd></>}
          {x.members != null && x.monthly_rate != null && <><dt>{t('Capitación')}</dt><dd>{t('{n} personas × {v} al mes = {t}', { n: x.members.toLocaleString('es-CO'), v: money(x.monthly_rate), t: money(x.members * x.monthly_rate) })}</dd></>}
          {x.global_amount != null && <><dt>{t('Valor del periodo')}</dt><dd>{money(x.global_amount)}</dd></>}
          <dt>{t('Registró')}</dt><dd>{x.created_by} · {formatDateTime(x.created_at)}</dd>
          {x.terminated_reason && <><dt>{t('Terminado')}</dt><dd>{x.terminated_reason}</dd></>}
      </dl>
      <Services c={x} onSaved={done} />
      {x.status === 'active' && <PriceCheck id={x.id} />}
      {x.status === 'active' && (ending ? (
        <form className="panel" onSubmit={(e) => { e.preventDefault(); terminate.mutate() }}>
          <Field label={t('Por qué se termina')}><textarea required minLength={10} maxLength={500} rows={2} value={reason} onChange={(e) => setReason(e.target.value)} /></Field>
          <div className="actions">
            <button type="submit" disabled={terminate.isPending}>{t('Terminar contrato')}</button>
            <button type="button" onClick={() => setEnding(false)}>{t('Cancelar')}</button>
          </div>
          <ErrorBox error={terminate.error} />
        </form>
      ) : <button type="button" className="link" onClick={() => setEnding(true)}>{t('Terminar contrato')}</button>)}
    </section>
  )
}

function Services({ c, onSaved }: { c: Schemas['ContractDetail']; onSaved: () => void }) {
  const [rows, setRows] = useState(() => c.services.map((s) => ({ cups_code: s.cups_code, price: s.own_price == null ? '' : String(s.own_price) })))
  const [code, setCode] = useState('')
  const [editing, setEditing] = useState(false)
  const save = useMutation({
    mutationFn: async () => unwrap(await api.PUT('/v1/contracts/{id}/services', { params: { header: siteHeader(), path: { id: c.id } }, body: {
      services: rows.map((r) => ({ cups_code: r.cups_code, price: r.price.trim() ? Number(r.price.replace(/\./g, '')) : null })) } })),
    onSuccess: () => { setEditing(false); onSaved() },
  })
  return (
    <>
      <h2>{t('Servicios incluidos')}</h2>
      {c.services.length === 0 && !editing && <p>{t('Sin lista de servicios: cubre todo lo que tenga valor en el manual.')}</p>}
      {!editing && c.services.length > 0 && (
        <div className="table-scroll">
          <table className="stock">
            <thead><tr><th scope="col">CUPS</th><th scope="col">{t('Servicio')}</th><th scope="col">{t('Manual hoy')}</th><th scope="col">{t('Precio')}</th></tr></thead>
            <tbody>
              {c.services.map((s) => (
                <tr key={s.cups_code}>
                  <td>{s.cups_code}</td>
                  <th scope="row">{s.description}</th>
                  <td className="num">{s.manual_value == null ? '—' : money(s.manual_value)}</td>
                  <td className="num">{prospective(c.modality) ? t('Incluido') : s.price == null ? '—' : money(s.price)}{s.own_price != null && <span className="sub">{t('precio propio')}</span>}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {c.status === 'active' && !editing && <div className="actions"><button type="button" onClick={() => setEditing(true)}>{t('Editar servicios')}</button></div>}
      {editing && (
        <form className="panel" onSubmit={(e) => { e.preventDefault(); save.mutate() }}>
          <div className="table-scroll">
            <table className="stock">
              <thead><tr><th scope="col">CUPS</th><th scope="col">{t('Precio propio')}</th><th scope="col"><span className="sr-only">{t('Quitar')}</span></th></tr></thead>
              <tbody>
                {rows.map((r, i) => (
                  <tr key={r.cups_code}>
                    <th scope="row">{r.cups_code}</th>
                    <td><input className="qty" inputMode="numeric" aria-label={t('Precio propio de {c}', { c: r.cups_code })} disabled={prospective(c.modality)} value={r.price}
                      onChange={(e) => setRows(rows.map((y, j) => (j === i ? { ...y, price: e.target.value } : y)))} /></td>
                    <td><button type="button" className="link" onClick={() => setRows(rows.filter((_, j) => j !== i))}>{t('Quitar')}</button></td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <div className="row compact">
            <Field label={t('Agregar CUPS')}><input value={code} maxLength={10} onChange={(e) => setCode(e.target.value.trim())} /></Field>
            <button type="button" disabled={!code || rows.some((r) => r.cups_code === code)} onClick={() => { setRows([...rows, { cups_code: code, price: '' }]); setCode('') }}>{t('Agregar')}</button>
          </div>
          <div className="actions">
            <button type="submit" className="primary" disabled={save.isPending}>{t('Guardar servicios')}</button>
            <button type="button" onClick={() => setEditing(false)}>{t('Cancelar')}</button>
          </div>
          <ErrorBox error={save.error} />
        </form>
      )}
    </>
  )
}

function PriceCheck({ id }: { id: string }) {
  const [cups, setCups] = useState('')
  const [on, setOn] = useState(today())
  const quote = useMutation({
    mutationFn: async () => unwrap(await api.GET('/v1/contracts/{id}/price', { params: { header: siteHeader(), path: { id }, query: { cups, on } } })),
  })
  return (
    <form className="panel row compact" onSubmit={(e) => { e.preventDefault(); quote.mutate() }}>
      <Field label={t('Consultar precio de un CUPS')}><input required maxLength={10} value={cups} onChange={(e) => setCups(e.target.value.trim())} /></Field>
      <Field label={t('Fecha')}><input type="date" required value={on} onChange={(e) => setOn(e.target.value)} /></Field>
      <button type="submit">{t('Consultar')}</button>
      <ErrorBox error={quote.error} />
      {quote.data && (
        <p role="status">
          {quote.data.description}: {quote.data.source === 'included' ? t('incluido en el pago prospectivo') : money(quote.data.price!)}
          {quote.data.source === 'manual' && ` (${t('manual {v}, ajuste {a} %', { v: money(quote.data.manual_value!), a: quote.data.adjustment_pct })})`}
          {quote.data.source === 'own' && ` (${t('precio propio del contrato')})`}
        </p>
      )}
    </form>
  )
}
