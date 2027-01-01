import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { api, siteHeader, unwrap, type Schemas } from '../api/client'
import { useAuth } from '../auth/AuthContext'
import { formatDate, formatDateTime, t } from '../i18n'
import { Empty, ErrorBox, Field, Loading } from '../ui/ui'

type Order = Schemas['PurchaseOrder']
type Tab = 'orders' | 'invoices' | 'payables' | 'suppliers'

const money = (x: number) => x.toLocaleString('es-CO', { style: 'currency', currency: 'COP', maximumFractionDigits: 0 })
const qty = (x: number) => x.toLocaleString('es-CO', { maximumFractionDigits: 3 })
export const poStatusLabel = (s: string) =>
  ({ draft: t('Borrador'), approved: t('Aprobada'), partial: t('Recibida en parte'), received: t('Recibida'), cancelled: t('Anulada') })[s] ?? s
const today = () => new Date().toLocaleDateString('en-CA', { timeZone: 'America/Bogota' })

/** Compras: órdenes, facturas de proveedores, cuentas por pagar y proveedores. */
export function PurchasingPage() {
  const [tab, setTab] = useState<Tab>('orders')
  const [open, setOpen] = useState<string | null>(null)
  if (open) return <OrderPage id={open} onClose={() => setOpen(null)} />
  return (
    <section>
      <div className="page-head"><h1>{t('Compras')}</h1></div>
      <div className="tabs" role="tablist" aria-label={t('Compras')}>
        {([['orders', t('Órdenes de compra')], ['invoices', t('Facturas de proveedores')], ['payables', t('Cuentas por pagar')], ['suppliers', t('Proveedores')]] as const)
          .map(([k, label]) => (
            <button key={k} type="button" role="tab" aria-selected={tab === k} className={tab === k ? 'tab active' : 'tab'} onClick={() => setTab(k)}>{label}</button>
          ))}
      </div>
      {tab === 'orders' && <Orders onOpen={setOpen} />}
      {tab === 'invoices' && <Invoices />}
      {tab === 'payables' && <Payables />}
      {tab === 'suppliers' && <Suppliers />}
    </section>
  )
}

function useSuppliers() {
  return useQuery({ queryKey: ['suppliers'], queryFn: async () => unwrap(await api.GET('/v1/suppliers', { params: { header: siteHeader() } })) })
}

function Orders({ onOpen }: { onOpen: (id: string) => void }) {
  const { site } = useAuth()
  const [creating, setCreating] = useState(false)
  const orders = useQuery({ queryKey: ['purchase-orders', site], queryFn: async () => unwrap(await api.GET('/v1/purchase-orders', { params: { header: siteHeader() } })) })
  return (
    <>
      {!creating && <div className="actions"><button type="button" className="primary" onClick={() => setCreating(true)}>{t('Nueva orden de compra')}</button></div>}
      {creating && <OrderForm onDone={(id) => { setCreating(false); if (id) onOpen(id) }} />}
      <ErrorBox error={orders.error} />
      {orders.isPending ? <Loading /> : (orders.data ?? []).length === 0 ? <Empty>{t('No hay órdenes de compra en esta sede.')}</Empty> : (
        <div className="table-scroll">
          <table className="stock">
            <thead><tr><th scope="col">{t('Orden')}</th><th scope="col">{t('Proveedor')}</th><th scope="col">{t('Estado')}</th><th scope="col">{t('Total')}</th></tr></thead>
            <tbody>
              {orders.data!.map((o) => (
                <tr key={o.id} className={o.status === 'draft' ? 'low' : undefined}>
                  <th scope="row">
                    <button type="button" className="link" onClick={() => onOpen(o.id)}>{o.number}</button>
                    <span className="sub">{t('elaboró {a} el {d}', { a: o.created_by, d: formatDateTime(o.created_at) })}</span>
                  </th>
                  <td>{o.supplier.name}<span className="sub">NIT {o.supplier.nit}-{o.supplier.dv}</span></td>
                  <td>{poStatusLabel(o.status)}</td>
                  <td className="num">{money(o.total)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </>
  )
}

function OrderForm({ onDone }: { onDone: (id?: string) => void }) {
  const client = useQueryClient()
  const suppliers = useSuppliers()
  const items = useQuery({ queryKey: ['items'], queryFn: async () => unwrap(await api.GET('/v1/items', { params: { header: siteHeader(), query: {} } })) })
  const [supplier, setSupplier] = useState('')
  const [notes, setNotes] = useState('')
  const [lines, setLines] = useState([{ item_id: '', quantity: '', unit_price: '', tax_rate: '0' }])
  const set = (i: number, patch: Partial<(typeof lines)[number]>) => setLines(lines.map((l, j) => (j === i ? { ...l, ...patch } : l)))
  const save = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/purchase-orders', {
      params: { header: siteHeader() },
      body: { supplier_id: supplier, notes: notes.trim() || null, lines: lines.map((l) => ({ item_id: l.item_id, quantity: Number(l.quantity.replace(',', '.')),
        unit_price: Number(l.unit_price.replace(',', '.')), tax_rate: Number(l.tax_rate) as 0 | 5 | 19 })) },
    })),
    onSuccess: (o) => { void client.invalidateQueries({ queryKey: ['purchase-orders'] }); onDone(o.id) },
  })
  return (
    <form className="panel" onSubmit={(e) => { e.preventDefault(); save.mutate() }}>
      <h2 className="flat">{t('Nueva orden de compra')}</h2>
      <Field label={t('Proveedor')}>
        <select required value={supplier} onChange={(e) => setSupplier(e.target.value)}>
          <option value="">{t('Elige')}</option>
          {suppliers.data?.filter((s) => s.active).map((s) => <option key={s.id} value={s.id}>{s.name} · NIT {s.nit}-{s.dv}</option>)}
        </select>
      </Field>
      {lines.map((l, i) => (
        <div className="row receipt-line" key={i}>
          <Field label={t('Producto')}>
            <select required value={l.item_id} onChange={(e) => set(i, { item_id: e.target.value })}>
              <option value="">{t('Elige')}</option>
              {items.data?.filter((x) => x.active).map((x) => <option key={x.id} value={x.id}>{x.name} ({x.unit})</option>)}
            </select>
          </Field>
          <Field label={t('Cantidad')}><input className="qty" required inputMode="decimal" value={l.quantity} onChange={(e) => set(i, { quantity: e.target.value })} /></Field>
          <Field label={t('Precio unitario')}><input className="qty" required inputMode="decimal" value={l.unit_price} onChange={(e) => set(i, { unit_price: e.target.value })} /></Field>
          <Field label={t('IVA')}>
            <select value={l.tax_rate} onChange={(e) => set(i, { tax_rate: e.target.value })}>
              {['0', '5', '19'].map((r) => <option key={r} value={r}>{r} %</option>)}
            </select>
          </Field>
          {lines.length > 1 && <button type="button" className="link" onClick={() => setLines(lines.filter((_, j) => j !== i))}>{t('Quitar')}</button>}
        </div>
      ))}
      <Field label={t('Observaciones (opcional)')}><input maxLength={1000} value={notes} onChange={(e) => setNotes(e.target.value)} /></Field>
      <div className="actions">
        <button type="button" onClick={() => setLines([...lines, { item_id: '', quantity: '', unit_price: '', tax_rate: '0' }])}>{t('Otra línea')}</button>
        <button type="submit" className="primary" disabled={save.isPending}>{t('Guardar borrador')}</button>
        <button type="button" onClick={() => onDone()}>{t('Cancelar')}</button>
      </div>
      <p className="sub">{t('La aprueba otra persona de compras antes de recibirla.')}</p>
      <ErrorBox error={save.error ?? suppliers.error ?? items.error} />
    </form>
  )
}

function OrderPage({ id, onClose }: { id: string; onClose: () => void }) {
  const client = useQueryClient()
  const order = useQuery({ queryKey: ['purchase-order', id], queryFn: async () => unwrap(await api.GET('/v1/purchase-orders/{id}', { params: { header: siteHeader(), path: { id } } })) })
  const [form, setForm] = useState<'receive' | 'cancel' | 'invoice' | null>(null)
  const done = (o?: Order) => {
    if (o) client.setQueryData(['purchase-order', id], o)
    setForm(null)
    void client.invalidateQueries({ queryKey: ['purchase-orders'] })
    void client.invalidateQueries({ queryKey: ['supplier-invoices'] })
    void client.invalidateQueries({ queryKey: ['payables'] })
  }
  const approve = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/purchase-orders/{id}/approve', { params: { header: siteHeader(), path: { id } } })),
    onSuccess: done,
  })
  if (order.isPending) return <Loading />
  if (order.error) return <ErrorBox error={order.error} />
  const o = order.data
  const pendingInvoice = o.receipts.filter((r) => !r.invoice_id)
  return (
    <section>
      <div className="page-head">
        <h1>{o.number}</h1>
        <div className="actions"><button type="button" onClick={onClose}>{t('Volver a compras')}</button></div>
      </div>
      <div className="panel rx-head">
        <div>
          <h2 className="flat">{o.supplier.name}</h2>
          <p className="sub">NIT {o.supplier.nit}-{o.supplier.dv} · {t('plazo de {n} días', { n: o.supplier.terms_days })}</p>
        </div>
        <dl className="rx-facts">
          <div><dt>{t('Estado')}</dt><dd>{poStatusLabel(o.status)}</dd></div>
          <div><dt>{t('Elaboró')}</dt><dd>{o.created_by} · {formatDateTime(o.created_at)}</dd></div>
          {o.approved_by && <div><dt>{t('Aprobó')}</dt><dd>{o.approved_by} · {formatDateTime(o.approved_at!)}</dd></div>}
          <div><dt>{t('Total')}</dt><dd>{money(o.total)} <span className="sub">{t('IVA {v}', { v: money(o.tax) })}</span></dd></div>
        </dl>
        {o.notes && <p>{o.notes}</p>}
        {o.cancel_reason && <p className="stock-alert">{t('Anulada: {r}', { r: o.cancel_reason })}</p>}
      </div>
      {!form && (
        <div className="actions">
          {o.status === 'draft' && <button type="button" className="primary" disabled={approve.isPending} onClick={() => approve.mutate()}>{t('Aprobar')}</button>}
          {(o.status === 'approved' || o.status === 'partial') && <button type="button" className="primary" onClick={() => setForm('receive')}>{t('Registrar recepción')}</button>}
          {pendingInvoice.length > 0 && <button type="button" onClick={() => setForm('invoice')}>{t('Legalizar con la factura')}</button>}
          {(o.status === 'draft' || o.status === 'approved') && <button type="button" onClick={() => setForm('cancel')}>{t('Anular')}</button>}
        </div>
      )}
      <ErrorBox error={approve.error} />
      {form === 'receive' && <ReceiveForm o={o} onDone={done} />}
      {form === 'cancel' && <CancelForm id={id} onDone={done} />}
      {form === 'invoice' && <InvoiceForm o={o} onDone={() => { done(); void order.refetch() }} />}
      <div className="table-scroll">
        <table className="stock">
          <thead><tr><th scope="col">{t('Producto')}</th><th scope="col">{t('Pedido')}</th><th scope="col">{t('Recibido')}</th><th scope="col">{t('Precio unitario')}</th><th scope="col">{t('IVA')}</th><th scope="col">{t('Subtotal')}</th></tr></thead>
          <tbody>
            {o.lines.map((l) => (
              <tr key={l.line}>
                <th scope="row">{l.name}<span className="sub">{l.code} · {l.unit}</span></th>
                <td className="num">{qty(l.quantity)}</td>
                <td className="num">{qty(l.received)}</td>
                <td className="num">{money(l.unit_price)}</td>
                <td className="num">{l.tax_rate} %</td>
                <td className="num">{money(l.subtotal)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <h2>{t('Recepciones')}</h2>
      {o.receipts.length === 0 ? <Empty>{t('Aún no se ha recibido nada.')}</Empty> : (
        <ul className="deliveries">
          {o.receipts.map((r) => (
            <li key={r.id}>
              <strong>{formatDateTime(r.received_at)}</strong> · {r.warehouse} · {r.document} · {t('recibió {a}', { a: r.received_by })} · {money(r.subtotal + r.tax)}
              {r.invoice_id ? <span className="tag ok">{t('Legalizada')}</span> : <span className="tag warn">{t('Sin factura')}</span>}
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}

function ReceiveForm({ o, onDone }: { o: Order; onDone: (o: Order) => void }) {
  const warehouses = useQuery({ queryKey: ['warehouses'], queryFn: async () => unwrap(await api.GET('/v1/warehouses', { params: { header: siteHeader() } })) })
  const [warehouse, setWarehouse] = useState('')
  const [doc, setDoc] = useState('')
  const open = o.lines.filter((l) => l.quantity - l.received > 0)
  const [rows, setRows] = useState(() => Object.fromEntries(open.map((l) => [l.line, { quantity: String(l.quantity - l.received), lot: '', expires: '' }])))
  const save = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/purchase-orders/{id}/receipts', {
      params: { header: siteHeader(), path: { id: o.id } },
      body: { warehouse_id: warehouse || warehouses.data?.find((w) => w.active)?.id || '', document: doc,
        lines: open.filter((l) => Number(rows[l.line]!.quantity) > 0).map((l) => ({ line: l.line, quantity: Number(rows[l.line]!.quantity.replace(',', '.')),
          lot_number: rows[l.line]!.lot, expires_on: rows[l.line]!.expires })) },
    })),
    onSuccess: onDone,
  })
  return (
    <form className="panel" onSubmit={(e) => { e.preventDefault(); save.mutate() }}>
      <h2 className="flat">{t('Registrar recepción')}</h2>
      <div className="row">
        <Field label={t('Bodega')}>
          <select value={warehouse} onChange={(e) => setWarehouse(e.target.value)}>
            {warehouses.data?.filter((w) => w.active).map((w) => <option key={w.id} value={w.id}>{w.code} · {w.name}</option>)}
          </select>
        </Field>
        <Field label={t('Remisión o factura que llega con la mercancía')}><input required minLength={3} maxLength={60} value={doc} onChange={(e) => setDoc(e.target.value)} /></Field>
      </div>
      {open.map((l) => (
        <fieldset key={l.line} className="rx-line">
          <legend>{l.name} · {t('pendiente {n}', { n: qty(l.quantity - l.received) })}</legend>
          <div className="row">
            <Field label={t('Cantidad')}><input className="qty" inputMode="decimal" value={rows[l.line]!.quantity} onChange={(e) => setRows({ ...rows, [l.line]: { ...rows[l.line]!, quantity: e.target.value } })} /></Field>
            <Field label={t('Lote')}><input required maxLength={30} value={rows[l.line]!.lot} onChange={(e) => setRows({ ...rows, [l.line]: { ...rows[l.line]!, lot: e.target.value } })} /></Field>
            <Field label={t('Vence')}><input required type="date" min={today()} value={rows[l.line]!.expires} onChange={(e) => setRows({ ...rows, [l.line]: { ...rows[l.line]!, expires: e.target.value } })} /></Field>
          </div>
        </fieldset>
      ))}
      <p className="sub">{t('Entra al inventario al precio con IVA: la IPS no lo descuenta, así que es mayor valor del costo.')}</p>
      <div className="actions">
        <button type="submit" className="primary" disabled={save.isPending}>{t('Registrar recepción')}</button>
        <button type="button" onClick={() => onDone(o)}>{t('Cancelar')}</button>
      </div>
      <ErrorBox error={save.error ?? warehouses.error} />
    </form>
  )
}

function CancelForm({ id, onDone }: { id: string; onDone: (o?: Order) => void }) {
  const [reason, setReason] = useState('')
  const save = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/purchase-orders/{id}/cancel', { params: { header: siteHeader(), path: { id } }, body: { reason } })),
    onSuccess: onDone,
  })
  return (
    <form className="panel" onSubmit={(e) => { e.preventDefault(); save.mutate() }}>
      <Field label={t('Por qué se anula')}><textarea required minLength={10} maxLength={500} rows={2} value={reason} onChange={(e) => setReason(e.target.value)} /></Field>
      <div className="actions">
        <button type="submit" disabled={save.isPending}>{t('Anular orden')}</button>
        <button type="button" onClick={() => onDone()}>{t('Cancelar')}</button>
      </div>
      <ErrorBox error={save.error} />
    </form>
  )
}

function InvoiceForm({ o, onDone }: { o: Order; onDone: () => void }) {
  const open = o.receipts.filter((r) => !r.invoice_id)
  const [picked, setPicked] = useState<string[]>(open.map((r) => r.id))
  const [number, setNumber] = useState('')
  const [cufe, setCufe] = useState('')
  const [issued, setIssued] = useState(today())
  const [total, setTotal] = useState('')
  const expected = open.filter((r) => picked.includes(r.id)).reduce((a, r) => a + r.subtotal + r.tax, 0)
  const save = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/supplier-invoices', {
      params: { header: siteHeader() },
      body: { supplier_id: o.supplier.id, receipt_ids: picked, number, cufe: cufe.trim() || null, issued_on: issued, total: Number(total.replace(/\./g, '').replace(',', '.')) },
    })),
    onSuccess: onDone,
  })
  return (
    <form className="panel" onSubmit={(e) => { e.preventDefault(); save.mutate() }}>
      <h2 className="flat">{t('Legalizar con la factura del proveedor')}</h2>
      <fieldset className="rx-line">
        <legend>{t('Recepciones que legaliza')}</legend>
        {open.map((r) => (
          <label key={r.id} className="check">
            <input type="checkbox" checked={picked.includes(r.id)} onChange={(e) => setPicked(e.target.checked ? [...picked, r.id] : picked.filter((x) => x !== r.id))} />
            {r.document} · {formatDate(r.received_at)} · {money(r.subtotal + r.tax)}
          </label>
        ))}
      </fieldset>
      <div className="row">
        <Field label={t('Número de la factura')}><input required maxLength={30} value={number} onChange={(e) => setNumber(e.target.value)} /></Field>
        <Field label={t('Fecha de la factura')}><input required type="date" max={today()} value={issued} onChange={(e) => setIssued(e.target.value)} /></Field>
        <Field label={t('Total de la factura')} hint={t('Lo recibido suma {v}', { v: money(expected) })}>
          <input className="qty" required inputMode="decimal" value={total} onChange={(e) => setTotal(e.target.value)} />
        </Field>
      </div>
      <Field label={t('CUFE de la factura electrónica (opcional)')}><input maxLength={96} value={cufe} onChange={(e) => setCufe(e.target.value)} /></Field>
      <p className="sub">{t('Si no cuadra con lo recibido a los precios de la orden, no se registra: pide la nota crédito o débito al proveedor.')}</p>
      <div className="actions">
        <button type="submit" className="primary" disabled={save.isPending || picked.length === 0}>{t('Registrar factura')}</button>
        <button type="button" onClick={onDone}>{t('Cancelar')}</button>
      </div>
      <ErrorBox error={save.error} />
    </form>
  )
}

function Invoices() {
  const { site } = useAuth()
  const client = useQueryClient()
  const list = useQuery({ queryKey: ['supplier-invoices', site], queryFn: async () => unwrap(await api.GET('/v1/supplier-invoices', { params: { header: siteHeader() } })) })
  const [paying, setPaying] = useState<string | null>(null)
  const [amount, setAmount] = useState('')
  const [paidOn, setPaidOn] = useState(today())
  const [reference, setReference] = useState('')
  const pay = useMutation({
    mutationFn: async (id: string) => unwrap(await api.POST('/v1/supplier-invoices/{id}/payments', {
      params: { header: siteHeader(), path: { id } }, body: { amount: Number(amount.replace(/\./g, '').replace(',', '.')), paid_on: paidOn, reference } })),
    onSuccess: () => { setPaying(null); setAmount(''); setReference(''); void client.invalidateQueries({ queryKey: ['supplier-invoices'] }); void client.invalidateQueries({ queryKey: ['payables'] }) },
  })
  if (list.isPending) return <Loading />
  if (list.error) return <ErrorBox error={list.error} />
  if (list.data.length === 0) return <Empty>{t('No hay facturas de proveedores registradas.')}</Empty>
  return (
    <div className="table-scroll">
      <table className="stock">
        <thead><tr><th scope="col">{t('Factura')}</th><th scope="col">{t('Vence')}</th><th scope="col">{t('Total')}</th><th scope="col">{t('Saldo')}</th><th scope="col"><span className="sr-only">{t('Acciones')}</span></th></tr></thead>
        <tbody>
          {list.data.map((x) => (
            <tr key={x.id} className={x.days_late > 0 ? 'low' : undefined}>
              <th scope="row">{x.number}<span className="sub">{x.supplier.name} · {formatDate(x.issued_on)}</span></th>
              <td>{formatDate(x.due_on)}{x.days_late > 0 && <span className="tag danger">{t('{n} días vencida', { n: x.days_late })}</span>}</td>
              <td className="num">{money(x.total)}</td>
              <td className="num">{money(x.balance)}</td>
              <td>
                {x.balance > 0 && paying !== x.id && <button type="button" className="link" onClick={() => { setPaying(x.id); setAmount(String(x.balance)) }}>{t('Registrar pago')}</button>}
                {paying === x.id && (
                  <form className="pay-form" onSubmit={(e) => { e.preventDefault(); pay.mutate(x.id) }}>
                    <Field label={t('Valor')}><input className="qty" required inputMode="decimal" value={amount} onChange={(e) => setAmount(e.target.value)} /></Field>
                    <Field label={t('Fecha')}><input type="date" required max={today()} value={paidOn} onChange={(e) => setPaidOn(e.target.value)} /></Field>
                    <Field label={t('Referencia')}><input required minLength={3} maxLength={60} value={reference} onChange={(e) => setReference(e.target.value)} /></Field>
                    <div className="actions">
                      <button type="submit" className="primary" disabled={pay.isPending}>{t('Guardar pago')}</button>
                      <button type="button" onClick={() => setPaying(null)}>{t('Cancelar')}</button>
                    </div>
                    <ErrorBox error={pay.error} />
                  </form>
                )}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

function Payables() {
  const { site } = useAuth()
  const list = useQuery({ queryKey: ['payables', site], queryFn: async () => unwrap(await api.GET('/v1/payables', { params: { header: siteHeader() } })) })
  if (list.isPending) return <Loading />
  if (list.error) return <ErrorBox error={list.error} />
  if (list.data.length === 0) return <Empty>{t('No se le debe nada a ningún proveedor.')}</Empty>
  const sum = (k: 'current' | 'days_1_30' | 'days_31_60' | 'days_61_90' | 'over_90' | 'total') => list.data.reduce((a, x) => a + x[k], 0)
  return (
    <div className="table-scroll">
      <table className="stock">
        <thead>
          <tr>
            <th scope="col">{t('Proveedor')}</th><th scope="col">{t('Por vencer')}</th><th scope="col">{t('1 a 30 días')}</th><th scope="col">{t('31 a 60')}</th>
            <th scope="col">{t('61 a 90')}</th><th scope="col">{t('Más de 90')}</th><th scope="col">{t('Total')}</th>
          </tr>
        </thead>
        <tbody>
          {list.data.map((a) => (
            <tr key={a.supplier.id}>
              <th scope="row">{a.supplier.name}<span className="sub">NIT {a.supplier.nit}-{a.supplier.dv}</span></th>
              <td className="num">{money(a.current)}</td><td className="num">{money(a.days_1_30)}</td><td className="num">{money(a.days_31_60)}</td>
              <td className="num">{money(a.days_61_90)}</td><td className="num">{money(a.over_90)}</td><td className="num"><strong>{money(a.total)}</strong></td>
            </tr>
          ))}
        </tbody>
        <tfoot>
          <tr>
            <th scope="row">{t('Total')}</th>
            <td className="num">{money(sum('current'))}</td><td className="num">{money(sum('days_1_30'))}</td><td className="num">{money(sum('days_31_60'))}</td>
            <td className="num">{money(sum('days_61_90'))}</td><td className="num">{money(sum('over_90'))}</td><td className="num"><strong>{money(sum('total'))}</strong></td>
          </tr>
        </tfoot>
      </table>
    </div>
  )
}

function Suppliers() {
  const client = useQueryClient()
  const list = useSuppliers()
  const [v, setV] = useState({ nit: '', dv: '', name: '', email: '', terms: '30' })
  const [creating, setCreating] = useState(false)
  const save = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/suppliers', {
      params: { header: siteHeader() }, body: { nit: v.nit, dv: Number(v.dv), name: v.name, email: v.email.trim() || null, terms_days: Number(v.terms) } })),
    onSuccess: () => { setCreating(false); setV({ nit: '', dv: '', name: '', email: '', terms: '30' }); void client.invalidateQueries({ queryKey: ['suppliers'] }) },
  })
  return (
    <>
      {!creating && <div className="actions"><button type="button" className="primary" onClick={() => setCreating(true)}>{t('Nuevo proveedor')}</button></div>}
      {creating && (
        <form className="panel" onSubmit={(e) => { e.preventDefault(); save.mutate() }}>
          <h2 className="flat">{t('Nuevo proveedor')}</h2>
          <div className="row">
            <Field label={t('NIT')} hint={t('Sin el dígito de verificación')}><input required inputMode="numeric" maxLength={20} value={v.nit} onChange={(e) => setV({ ...v, nit: e.target.value })} /></Field>
            <Field label={t('DV')}><input className="qty" required inputMode="numeric" maxLength={1} value={v.dv} onChange={(e) => setV({ ...v, dv: e.target.value })} /></Field>
            <Field label={t('Razón social')}><input required minLength={3} maxLength={200} value={v.name} onChange={(e) => setV({ ...v, name: e.target.value })} /></Field>
          </div>
          <div className="row">
            <Field label={t('Correo (opcional)')}><input type="email" maxLength={200} value={v.email} onChange={(e) => setV({ ...v, email: e.target.value })} /></Field>
            <Field label={t('Plazo de pago (días)')}><input className="qty" required inputMode="numeric" value={v.terms} onChange={(e) => setV({ ...v, terms: e.target.value })} /></Field>
          </div>
          <div className="actions">
            <button type="submit" className="primary" disabled={save.isPending}>{t('Crear proveedor')}</button>
            <button type="button" onClick={() => setCreating(false)}>{t('Cancelar')}</button>
          </div>
          <ErrorBox error={save.error} />
        </form>
      )}
      <ErrorBox error={list.error} />
      {list.isPending ? <Loading /> : (
        <div className="table-scroll">
          <table className="stock">
            <thead><tr><th scope="col">{t('Proveedor')}</th><th scope="col">{t('NIT')}</th><th scope="col">{t('Plazo')}</th></tr></thead>
            <tbody>
              {list.data!.map((s) => (
                <tr key={s.id}><th scope="row">{s.name}{s.email && <span className="sub">{s.email}</span>}</th><td>{s.nit}-{s.dv}</td><td>{t('{n} días', { n: s.terms_days })}</td></tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </>
  )
}
