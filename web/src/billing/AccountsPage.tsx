import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { api, siteHeader, unwrap, type Schemas } from '../api/client'
import { useAuth } from '../auth/AuthContext'
import { formatDateTime, t } from '../i18n'
import { Empty, ErrorBox, Field, Loading } from '../ui/ui'

type Account = Schemas['Account']

const money = (x: number) => x.toLocaleString('es-CO', { style: 'currency', currency: 'COP', maximumFractionDigits: 0 })
const regimeLabel = (a: Account) => !a.payer_id ? t('Particular') : a.regime === 'contributory' ? t('Contributivo, banda {b}', { b: a.income_band ?? '' })
  : a.regime === 'subsidized' ? t('Subsidiado') : t('Sin cuota ni copago')
const sharingLabel = (k: string) => ({ moderating_fee: t('Cuota moderadora'), copay: t('Copago'), none: t('Sin cobro'), private: t('Particular') })[k] ?? k
const sourceLabel = (k: string) => ({ own: t('precio pactado'), manual: t('manual con ajuste'), included: t('incluido en el pago prospectivo'), private: t('manual pleno'), cost: t('al costo') })[k] ?? k

/** Cuentas de la sede: cargos, anulaciones y facturas con cuota o copago. */
export function AccountsPage() {
  const { site } = useAuth()
  const [open, setOpen] = useState<string | null>(null)
  const [all, setAll] = useState(false)
  const list = useQuery({ queryKey: ['accounts', site, all], queryFn: async () => unwrap(await api.GET('/v1/accounts', { params: { header: siteHeader(), query: all ? { all: 'true' } : {} } })) })
  if (open) return <AccountPage id={open} onClose={() => setOpen(null)} />
  return (
    <section>
      <div className="page-head"><h1>{t('Cuentas')}</h1></div>
      <OpenForm onOpened={setOpen} />
      <label className="check"><input type="checkbox" checked={all} onChange={(e) => setAll(e.target.checked)} />{t('Incluir las cerradas')}</label>
      <ErrorBox error={list.error} />
      {list.isPending ? <Loading /> : (list.data ?? []).length === 0 ? <Empty>{t('No hay cuentas abiertas en esta sede.')}</Empty> : (
        <div className="table-scroll">
          <table className="stock">
            <thead><tr><th scope="col">{t('Ingreso')}</th><th scope="col">{t('Paciente')}</th><th scope="col">{t('Pagador')}</th><th scope="col">{t('Por facturar')}</th><th scope="col">{t('Estado')}</th></tr></thead>
            <tbody>
              {list.data!.map((a) => (
                <tr key={a.id}>
                  <th scope="row"><button type="button" className="link" onClick={() => setOpen(a.id)}>{a.admission_number}</button></th>
                  <td>{a.patient_name}</td>
                  <td>{a.payer_name ?? t('Particular')}{a.contract_number && <span className="sub">{a.contract_number}</span>}</td>
                  <td className="num">{money(a.pending)}</td>
                  <td>{a.status === 'open' ? t('Abierta') : t('Cerrada')}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  )
}

function OpenForm({ onOpened }: { onOpened: (id: string) => void }) {
  const client = useQueryClient()
  const [number, setNumber] = useState('')
  const [band, setBand] = useState('')
  const open = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/accounts', { params: { header: siteHeader() }, body: { admission_number: number.trim(), income_band: band ? Number(band) : null } })),
    onSuccess: (a) => { void client.invalidateQueries({ queryKey: ['accounts'] }); onOpened(a.id) },
  })
  return (
    <form className="panel row" onSubmit={(e) => { e.preventDefault(); open.mutate() }}>
      <Field label={t('Número de ingreso')} hint={t('El de la manilla o la hoja de admisión')}><input required value={number} onChange={(e) => setNumber(e.target.value)} /></Field>
      <Field label={t('Banda de ingreso del cotizante')} hint={t('Solo en el régimen contributivo')}>
        <select value={band} onChange={(e) => setBand(e.target.value)}>
          <option value="">{t('No aplica')}</option>
          <option value="1">{t('Menos de 2 SMLMV')}</option>
          <option value="2">{t('De 2 a 5 SMLMV')}</option>
          <option value="3">{t('Más de 5 SMLMV')}</option>
        </select>
      </Field>
      <button type="submit" className="primary" disabled={open.isPending}>{t('Abrir cuenta')}</button>
      <ErrorBox error={open.error} />
    </form>
  )
}

function AccountPage({ id, onClose }: { id: string; onClose: () => void }) {
  const client = useQueryClient()
  const acc = useQuery({ queryKey: ['account', id], queryFn: async () => unwrap(await api.GET('/v1/accounts/{id}', { params: { header: siteHeader(), path: { id } } })) })
  const set = (a: Account) => { client.setQueryData(['account', id], a); void client.invalidateQueries({ queryKey: ['accounts'] }) }
  const [cups, setCups] = useState('')
  const [qty, setQty] = useState('1')
  const [voiding, setVoiding] = useState<string | null>(null)
  const [reason, setReason] = useState('')
  const charge = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/accounts/{id}/charges', { params: { header: siteHeader(), path: { id } }, body: { cups_code: cups.trim(), quantity: Number(qty) } })),
    onSuccess: (a) => { setCups(''); setQty('1'); set(a) },
  })
  const supplies = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/accounts/{id}/supplies', { params: { header: siteHeader(), path: { id } } })),
    onSuccess: set,
  })
  const voidIt = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/charges/{id}/void', { params: { header: siteHeader(), path: { id: voiding! } }, body: { reason } })),
    onSuccess: (a) => { setVoiding(null); setReason(''); set(a) },
  })
  if (acc.isPending) return <Loading />
  if (!acc.data) return <ErrorBox error={acc.error} />
  const a = acc.data
  return (
    <section>
      <div className="page-head">
        <h1>{a.admission_number}</h1>
        <button type="button" onClick={onClose}>{t('Volver a cuentas')}</button>
      </div>
      <dl className="facts">
        <dt>{t('Paciente')}</dt><dd>{a.patient_name}</dd>
        <dt>{t('Pagador')}</dt><dd>{a.payer_name ?? t('Particular')}{a.contract_number && ` · ${t('contrato {n}', { n: a.contract_number })}`}</dd>
        <dt>{t('Régimen')}</dt><dd>{regimeLabel(a)}</dd>
        <dt>{t('Abrió')}</dt><dd>{a.opened_by} · {formatDateTime(a.opened_at)}</dd>
      </dl>
      <h2>{t('Cargos')}</h2>
      {a.charges.length === 0 ? <p>{t('Aún no hay cargos.')}</p> : (
        <div className="table-scroll">
          <table className="stock">
            <thead><tr><th scope="col">{t('Servicio o insumo')}</th><th scope="col">{t('Cantidad')}</th><th scope="col">{t('Valor unitario')}</th><th scope="col">{t('Total')}</th><th scope="col">{t('Estado')}</th></tr></thead>
            <tbody>
              {a.charges.map((c) => (
                <tr key={c.id} className={c.voided_at ? 'voided' : undefined}>
                  <th scope="row">{c.description}<span className="sub">{c.cups_code ?? t('insumo')} · {sourceLabel(c.price_source)}</span></th>
                  <td className="num">{c.quantity}</td>
                  <td className="num">{money(c.unit_price)}</td>
                  <td className="num">{money(c.total)}</td>
                  <td>
                    {c.voided_at ? <>{t('Anulado')}<span className="sub">{c.void_reason}</span></>
                      : c.invoice_id ? a.invoices.find((i) => i.id === c.invoice_id)?.number
                      : a.status === 'open' && <button type="button" className="link" onClick={() => setVoiding(c.id)}>{t('Anular')}</button>}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {voiding && (
        <form className="panel" onSubmit={(e) => { e.preventDefault(); voidIt.mutate() }}>
          <Field label={t('Por qué se anula el cargo')}><textarea required minLength={10} maxLength={500} rows={2} value={reason} onChange={(e) => setReason(e.target.value)} /></Field>
          <div className="actions"><button type="submit" disabled={voidIt.isPending}>{t('Anular cargo')}</button><button type="button" onClick={() => setVoiding(null)}>{t('Cancelar')}</button></div>
          <ErrorBox error={voidIt.error} />
        </form>
      )}
      {a.status === 'open' && (
        <>
          <form className="panel row compact" onSubmit={(e) => { e.preventDefault(); charge.mutate() }}>
            <Field label={t('Cargar servicio (CUPS)')}><input required maxLength={10} value={cups} onChange={(e) => setCups(e.target.value)} /></Field>
            <Field label={t('Cantidad')}><input className="qty" required inputMode="numeric" value={qty} onChange={(e) => setQty(e.target.value)} /></Field>
            <button type="submit" disabled={charge.isPending}>{t('Cargar')}</button>
            <button type="button" className="link" onClick={() => supplies.mutate()}>{t('Cargar insumos quirúrgicos')}</button>
            <ErrorBox error={charge.error ?? supplies.error} />
          </form>
          <p>{t('Por facturar: {v}', { v: money(a.pending) })}</p>
          <InvoiceForm a={a} onDone={set} />
        </>
      )}
      <h2>{t('Facturas')}</h2>
      {a.invoices.length === 0 ? <p>{t('Aún no hay facturas.')}</p> : (
        <div className="table-scroll">
          <table className="stock">
            <thead><tr><th scope="col">{t('Número')}</th><th scope="col">{t('Tipo')}</th><th scope="col">{t('Subtotal')}</th><th scope="col">{t('Paga el paciente')}</th><th scope="col">{t('Paga el pagador')}</th></tr></thead>
            <tbody>
              {a.invoices.map((i) => (
                <tr key={i.id}>
                  <th scope="row">{i.number}<span className="sub">{i.issued_by} · {formatDateTime(i.issued_at)}</span></th>
                  <td>{i.kind === 'final' ? t('Final') : t('Parcial')}</td>
                  <td className="num">{money(i.subtotal)}</td>
                  <td className="num">{money(i.patient_share)}<span className="sub">{sharingLabel(i.cost_sharing)}{i.exemption && `: ${i.exemption}`}</span></td>
                  <td className="num">{money(i.payer_total)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <p className="sub">{t('Prefacturas internas: la factura electrónica de venta con RIPS se emite en una etapa aparte.')}</p>
    </section>
  )
}

function InvoiceForm({ a, onDone }: { a: Account; onDone: (a: Account) => void }) {
  const [kind, setKind] = useState<'partial' | 'final'>('partial')
  const [sharing, setSharing] = useState<'moderating_fee' | 'copay' | 'none'>('moderating_fee')
  const [exemption, setExemption] = useState('')
  const needsChoice = a.payer_id !== null && a.regime !== null
  const issue = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/accounts/{id}/invoices', { params: { header: siteHeader(), path: { id: a.id } },
      body: { kind, ...(needsChoice ? { cost_sharing: sharing, exemption: sharing === 'none' ? exemption : null } : {}) } })),
    onSuccess: onDone,
  })
  return (
    <form className="panel" onSubmit={(e) => { e.preventDefault(); issue.mutate() }}>
      <h2 className="flat">{t('Facturar')}</h2>
      <div className="row">
        <Field label={t('Tipo de factura')}>
          <select value={kind} onChange={(e) => setKind(e.target.value as 'partial' | 'final')}>
            <option value="partial">{t('Parcial (la cuenta sigue abierta)')}</option>
            <option value="final">{t('Final (cierra la cuenta)')}</option>
          </select>
        </Field>
        {needsChoice && (
          <Field label={t('Qué paga el paciente')}>
            <select value={sharing} onChange={(e) => setSharing(e.target.value as typeof sharing)}>
              {a.regime === 'contributory' && <option value="moderating_fee">{t('Cuota moderadora')}</option>}
              <option value="copay">{t('Copago')}</option>
              <option value="none">{t('Nada (exento)')}</option>
            </select>
          </Field>
        )}
      </div>
      {needsChoice && sharing === 'none' && (
        <Field label={t('Por qué no se cobra')} hint={t('Urgencia, evento de interés en salud pública, población exenta…')}>
          <textarea required minLength={10} maxLength={500} rows={2} value={exemption} onChange={(e) => setExemption(e.target.value)} />
        </Field>
      )}
      <div className="actions"><button type="submit" className="primary" disabled={issue.isPending}>{t('Emitir factura')}</button></div>
      <ErrorBox error={issue.error} />
    </form>
  )
}
