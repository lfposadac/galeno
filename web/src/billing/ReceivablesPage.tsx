import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { api, unwrap, type Schemas } from '../api/client'
import { formatDate, formatDateTime, t } from '../i18n'
import { Empty, ErrorBox, Field, Loading } from '../ui/ui'

type Receivable = Schemas['Receivable']

const money = (x: number) => x.toLocaleString('es-CO', { style: 'currency', currency: 'COP', maximumFractionDigits: 0 })
const today = () => new Date().toLocaleDateString('en-CA', { timeZone: 'America/Bogota' })

/** Cartera: radicación, recaudos y edades por pagador. */
export function ReceivablesPage() {
  const [all, setAll] = useState(false)
  const [open, setOpen] = useState<string | null>(null)
  const aging = useQuery({ queryKey: ['receivables-aging'], queryFn: async () => unwrap(await api.GET('/v1/receivables/aging')) })
  const list = useQuery({ queryKey: ['receivables', all], queryFn: async () => unwrap(await api.GET('/v1/receivables', { params: { query: all ? { all: 'true' } : {} } })) })
  return (
    <section>
      <div className="page-head"><h1>{t('Cartera')}</h1></div>
      <h2>{t('Por pagador y edad')}</h2>
      <ErrorBox error={aging.error} />
      {aging.isPending ? <Loading /> : (aging.data ?? []).length === 0 ? <Empty>{t('Ningún pagador tiene saldo.')}</Empty> : (
        <div className="table-scroll">
          <table className="stock">
            <thead><tr><th scope="col">{t('Pagador')}</th><th scope="col">{t('Sin radicar')}</th><th scope="col">0–30</th><th scope="col">31–60</th><th scope="col">61–90</th>
              <th scope="col">91–180</th><th scope="col">181–360</th><th scope="col">{t('Más de 360')}</th><th scope="col">{t('Total')}</th></tr></thead>
            <tbody>
              {aging.data!.map((a) => (
                <tr key={a.payer_id}>
                  <th scope="row">{a.payer_name}</th>
                  {[a.unfiled, a.days_0_30, a.days_31_60, a.days_61_90, a.days_91_180, a.days_181_360, a.over_360].map((v, i) => <td key={i} className="num">{v ? money(v) : '—'}</td>)}
                  <td className="num"><strong>{money(a.total)}</strong></td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <h2>{t('Facturas')}</h2>
      <label className="check"><input type="checkbox" checked={all} onChange={(e) => setAll(e.target.checked)} />{t('Incluir las pagadas')}</label>
      <ErrorBox error={list.error} />
      {list.isPending ? <Loading /> : (list.data ?? []).length === 0 ? <Empty>{t('No hay facturas con saldo.')}</Empty> : (
        <div className="table-scroll">
          <table className="stock">
            <thead><tr><th scope="col">{t('Factura')}</th><th scope="col">{t('Pagador')}</th><th scope="col">{t('Radicado')}</th><th scope="col">{t('A cargo del pagador')}</th><th scope="col">{t('Saldo')}</th></tr></thead>
            <tbody>
              {list.data!.map((r) => (
                <tr key={r.invoice_id}>
                  <th scope="row"><button type="button" className="link" onClick={() => setOpen(open === r.invoice_id ? null : r.invoice_id)}>{r.number}</button><span className="sub">{formatDateTime(r.issued_at)}</span></th>
                  <td>{r.payer_name}</td>
                  <td>{r.filed_on ? <>{r.filing_number}<span className="sub">{formatDate(r.filed_on)} · {t('{n} días', { n: r.age_days ?? 0 })}</span></> : <span className="tag warn">{t('Sin radicar')}</span>}</td>
                  <td className="num">{money(r.payer_total)}</td>
                  <td className="num">{money(r.balance)}{r.last_paid_on && <span className="sub">{t('último pago {d}', { d: formatDate(r.last_paid_on) })}</span>}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {open && list.data?.find((r) => r.invoice_id === open) && <Actions r={list.data.find((r) => r.invoice_id === open)!} />}
    </section>
  )
}

function Actions({ r }: { r: Receivable }) {
  const client = useQueryClient()
  const [number, setNumber] = useState('')
  const [date, setDate] = useState(today())
  const [amount, setAmount] = useState('')
  const [ref, setRef] = useState('')
  const done = () => { void client.invalidateQueries({ queryKey: ['receivables'] }); void client.invalidateQueries({ queryKey: ['receivables-aging'] }); setAmount(''); setRef('') }
  const file = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/receivables/{id}/filing', { params: { path: { id: r.invoice_id } }, body: { filing_number: number, filed_on: date } })),
    onSuccess: done,
  })
  const collect = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/receivables/{id}/collections', { params: { path: { id: r.invoice_id } },
      body: { amount: Number(amount.replace(/\./g, '').replace(',', '.')), paid_on: date, reference: ref } })),
    onSuccess: done,
  })
  if (!r.filed_on) return (
    <form className="panel" onSubmit={(e) => { e.preventDefault(); file.mutate() }}>
      <h2 className="flat">{t('Radicar {n}', { n: r.number })}</h2>
      <div className="row">
      <Field label={t('Número de radicado')}><input required minLength={3} maxLength={40} value={number} onChange={(e) => setNumber(e.target.value)} /></Field>
      <Field label={t('Fecha de radicación')}><input type="date" required value={date} onChange={(e) => setDate(e.target.value)} /></Field>
      <button type="submit" className="primary" disabled={file.isPending}>{t('Radicar')}</button>
      </div>
      <ErrorBox error={file.error} />
    </form>
  )
  if (r.balance <= 0) return null
  return (
    <form className="panel" onSubmit={(e) => { e.preventDefault(); collect.mutate() }}>
      <h2 className="flat">{t('Pago de {n}', { n: r.number })}</h2>
      <div className="row">
      <Field label={t('Valor')} hint={t('Saldo: {v}', { v: money(r.balance) })}><input required inputMode="numeric" value={amount} onChange={(e) => setAmount(e.target.value)} /></Field>
      <Field label={t('Fecha del pago')}><input type="date" required value={date} onChange={(e) => setDate(e.target.value)} /></Field>
      <Field label={t('Referencia')}><input required minLength={3} maxLength={60} value={ref} onChange={(e) => setRef(e.target.value)} /></Field>
      <button type="submit" className="primary" disabled={collect.isPending}>{t('Registrar pago')}</button>
      </div>
      <ErrorBox error={collect.error} />
    </form>
  )
}
