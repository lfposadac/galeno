import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { api, siteHeader, unwrap, type Schemas } from '../api/client'
import { useAuth } from '../auth/AuthContext'
import { bogotaDate, formatDate, formatDateTime, t } from '../i18n'
import { Empty, ErrorBox, Field, Loading } from '../ui/ui'

type Row = Schemas['StockRow']
type Panel = 'warehouse' | 'item' | 'receipt' | 'transfer' | null

const money = (x: number) => x.toLocaleString('es-CO', { style: 'currency', currency: 'COP', maximumFractionDigits: 0 })
const qty = (x: number) => x.toLocaleString('es-CO', { maximumFractionDigits: 3 })
const kindLabel = (k: string) => ({ central: t('Central'), pharmacy: t('Farmacia'), surgery: t('Cirugía'), ward: t('Servicio') })[k] ?? k
const itemKindLabel = (k: string) => ({ medication: t('Medicamento'), supply: t('Insumo'), device: t('Dispositivo') })[k] ?? k
const moveLabel = (k: string) =>
  ({ receipt: t('Entrada'), transfer_in: t('Traslado recibido'), transfer_out: t('Traslado enviado'), adjustment_in: t('Ajuste +'),
    adjustment_out: t('Ajuste −'), issue: t('Salida'), return: t('Devolución') })[k] ?? k

function useWarehouses() {
  const { site } = useAuth()
  return useQuery({
    queryKey: ['warehouses', site],
    queryFn: async () => unwrap(await api.GET('/v1/warehouses', { params: { header: siteHeader() } })),
  })
}

function useItems() {
  return useQuery({
    queryKey: ['items'],
    queryFn: async () => unwrap(await api.GET('/v1/items', { params: { header: siteHeader(), query: {} } })),
  })
}

/** Existencias por bodega, con lotes por vencimiento, mínimos y kárdex. */
export function InventoryPage() {
  const { site } = useAuth()
  const warehouses = useWarehouses()
  const [picked, setPicked] = useState('')
  const [panel, setPanel] = useState<Panel>(null)
  const [kardexOf, setKardexOf] = useState<Row | null>(null)
  const [adjust, setAdjust] = useState<{ row: Row; lot: Row['lots'][number] } | null>(null)
  const warehouse = picked || warehouses.data?.find((w) => w.active)?.id || ''
  const stock = useQuery({
    queryKey: ['stock', site, warehouse],
    enabled: !!warehouse,
    queryFn: async () => unwrap(await api.GET('/v1/warehouses/{id}/stock', { params: { header: siteHeader(), path: { id: warehouse } } })),
  })
  const rows = stock.data ?? []
  const value = rows.reduce((s, r) => s + r.value, 0)
  const alerts = rows.filter((r) => r.below_min).length + rows.flatMap((r) => r.lots).filter((l) => l.expired || l.expires_soon).length

  return (
    <section>
      <div className="page-head">
        <h1>{t('Inventario')}</h1>
        {!panel && (
          <div className="actions">
            <button type="button" onClick={() => setPanel('warehouse')}>{t('Nueva bodega')}</button>
            <button type="button" onClick={() => setPanel('item')}>{t('Nuevo producto')}</button>
            <button type="button" onClick={() => setPanel('transfer')} disabled={!warehouse}>{t('Trasladar')}</button>
            <button type="button" className="primary" onClick={() => setPanel('receipt')} disabled={!warehouse}>{t('Registrar entrada')}</button>
          </div>
        )}
      </div>
      <div className="row compact">
        <Field label={t('Bodega')}>
          <select value={warehouse} onChange={(e) => setPicked(e.target.value)}>
            {warehouses.data?.map((w) => <option key={w.id} value={w.id}>{w.code} · {w.name} ({kindLabel(w.kind)})</option>)}
          </select>
        </Field>
      </div>
      {panel === 'warehouse' && <WarehouseForm onDone={() => setPanel(null)} />}
      {panel === 'item' && <ItemForm onDone={() => setPanel(null)} />}
      {panel === 'receipt' && <ReceiptForm warehouse={warehouse} onDone={() => setPanel(null)} />}
      {panel === 'transfer' && <TransferForm from={warehouse} rows={rows} onDone={() => setPanel(null)} />}
      {adjust && <AdjustForm warehouse={warehouse} row={adjust.row} lot={adjust.lot} onDone={() => setAdjust(null)} />}
      {kardexOf && <KardexPanel warehouse={warehouse} row={kardexOf} onClose={() => setKardexOf(null)} />}
      <ErrorBox error={warehouses.error ?? stock.error} />
      {warehouses.isPending || (warehouse && stock.isPending) ? <Loading /> : !warehouse ? (
        <Empty>{t('La sede aún no tiene bodegas.')}</Empty>
      ) : rows.length === 0 ? (
        <Empty>{t('La bodega no tiene existencias.')}</Empty>
      ) : (
        <>
          <p className="lead">
            {t('{n} productos · valor {v}', { n: rows.length, v: money(value) })}
            {alerts > 0 && <strong className="stock-alert"> · {t('{n} alertas de mínimos o vencimientos', { n: alerts })}</strong>}
          </p>
          <div className="table-scroll">
            <table className="stock">
              <thead>
                <tr>
                  <th scope="col">{t('Producto')}</th>
                  <th scope="col">{t('Existencia')}</th>
                  <th scope="col">{t('Mínimo')}</th>
                  <th scope="col">{t('Costo promedio')}</th>
                  <th scope="col">{t('Valor')}</th>
                  <th scope="col">{t('Lotes (primero el que vence antes)')}</th>
                </tr>
              </thead>
              <tbody>
                {rows.map((r) => (
                  <tr key={r.item.id} className={r.below_min ? 'low' : undefined}>
                    <th scope="row">
                      <button type="button" className="link" onClick={() => setKardexOf(r)}>{r.item.name}</button>
                      <span className="sub">{r.item.code} · {itemKindLabel(r.item.kind)}{r.item.cum ? ` · CUM ${r.item.cum}` : ''}</span>
                    </th>
                    <td className="num">{qty(r.quantity)} <span className="sub">{r.item.unit}</span>{r.below_min && <span className="tag warn">{t('Bajo mínimo')}</span>}</td>
                    <td className="num">{r.min_qty == null ? '—' : qty(r.min_qty)}</td>
                    <td className="num">{money(r.average_cost)}</td>
                    <td className="num">{money(r.value)}</td>
                    <td>
                      <ul className="lots">
                        {r.lots.map((l) => (
                          <li key={l.lot_id} className={l.expired ? 'expired' : l.expires_soon ? 'soon' : undefined}>
                            <span><strong>{l.lot_number}</strong> · {qty(l.quantity)}</span>
                            <span className="sub">
                              {l.expired ? t('Vencido {d}', { d: formatDate(l.expires_on) }) : l.expires_soon ? t('Vence {d}', { d: formatDate(l.expires_on) }) : formatDate(l.expires_on)}
                            </span>
                            <button type="button" className="link" onClick={() => setAdjust({ row: r, lot: l })}>{t('Ajustar')}</button>
                          </li>
                        ))}
                      </ul>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </>
      )}
    </section>
  )
}

function useRefresh() {
  const client = useQueryClient()
  return () => {
    void client.invalidateQueries({ queryKey: ['stock'] })
    void client.invalidateQueries({ queryKey: ['kardex'] })
    void client.invalidateQueries({ queryKey: ['warehouses'] })
    void client.invalidateQueries({ queryKey: ['items'] })
  }
}

function WarehouseForm({ onDone }: { onDone: () => void }) {
  const refresh = useRefresh()
  const [v, setV] = useState({ code: '', name: '', kind: 'pharmacy' as Schemas['WarehouseInput']['kind'] })
  const save = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/warehouses', { params: { header: siteHeader() }, body: v })),
    onSuccess: () => { refresh(); onDone() },
  })
  return (
    <form className="panel" onSubmit={(e) => { e.preventDefault(); save.mutate() }}>
      <h2 className="flat">{t('Nueva bodega')}</h2>
      <div className="row">
        <Field label={t('Código')}><input required maxLength={20} value={v.code} onChange={(e) => setV({ ...v, code: e.target.value })} /></Field>
        <Field label={t('Nombre')}><input required value={v.name} onChange={(e) => setV({ ...v, name: e.target.value })} /></Field>
        <Field label={t('Tipo')}>
          <select value={v.kind} onChange={(e) => setV({ ...v, kind: e.target.value as 'pharmacy' })}>
            {(['central', 'pharmacy', 'surgery', 'ward'] as const).map((k) => <option key={k} value={k}>{kindLabel(k)}</option>)}
          </select>
        </Field>
      </div>
      <div className="actions">
        <button type="submit" className="primary" disabled={save.isPending}>{t('Crear bodega')}</button>
        <button type="button" onClick={onDone}>{t('Cancelar')}</button>
      </div>
      <ErrorBox error={save.error} />
    </form>
  )
}

function ItemForm({ onDone }: { onDone: () => void }) {
  const refresh = useRefresh()
  const meds = useQuery({
    queryKey: ['medications'],
    queryFn: async () => unwrap(await api.GET('/v1/reference/medications', { params: { header: siteHeader(), query: { q: '' } } })),
  })
  const [v, setV] = useState({ code: '', name: '', kind: 'supply' as Schemas['InventoryItemInput']['kind'], unit: '', medication_code: '', cum: '', invima: '', controlled: false })
  const save = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/items', {
      params: { header: siteHeader() },
      body: { code: v.code, name: v.name, kind: v.kind, unit: v.unit, medication_code: v.kind === 'medication' ? v.medication_code : null,
        cum: v.cum.trim() || null, invima: v.invima.trim() || null, controlled: v.kind === 'medication' && v.controlled },
    })),
    onSuccess: () => { refresh(); onDone() },
  })
  return (
    <form className="panel" onSubmit={(e) => { e.preventDefault(); save.mutate() }}>
      <h2 className="flat">{t('Nuevo producto')}</h2>
      <div className="fur-grid">
        <Field label={t('Código')}><input required maxLength={30} value={v.code} onChange={(e) => setV({ ...v, code: e.target.value })} /></Field>
        <Field label={t('Nombre')}><input required value={v.name} onChange={(e) => setV({ ...v, name: e.target.value })} /></Field>
        <Field label={t('Tipo')}>
          <select value={v.kind} onChange={(e) => setV({ ...v, kind: e.target.value as 'supply' })}>
            {(['medication', 'supply', 'device'] as const).map((k) => <option key={k} value={k}>{itemKindLabel(k)}</option>)}
          </select>
        </Field>
        <Field label={t('Unidad de dispensación')}><input required maxLength={30} value={v.unit} onChange={(e) => setV({ ...v, unit: e.target.value })} /></Field>
        {v.kind === 'medication' && (
          <>
            <Field label={t('Medicamento (denominación común)')}>
              <select required value={v.medication_code} onChange={(e) => setV({ ...v, medication_code: e.target.value })}>
                <option value="">{t('Elige…')}</option>
                {meds.data?.map((m) => <option key={m.code} value={m.code}>{m.dci} {m.concentration} · {m.form}</option>)}
              </select>
            </Field>
            <Field label="CUM" hint={t('Expediente y consecutivo')}><input value={v.cum} onChange={(e) => setV({ ...v, cum: e.target.value })} /></Field>
          </>
        )}
        <Field label={t('Registro INVIMA')}><input value={v.invima} onChange={(e) => setV({ ...v, invima: e.target.value })} /></Field>
      </div>
      {v.kind === 'medication' && (
        <label className="check">
          <input type="checkbox" checked={v.controlled} onChange={(e) => setV({ ...v, controlled: e.target.checked })} />
          {t('Medicamento de control especial')}
        </label>
      )}
      <div className="actions">
        <button type="submit" className="primary" disabled={save.isPending}>{t('Crear producto')}</button>
        <button type="button" onClick={onDone}>{t('Cancelar')}</button>
      </div>
      <ErrorBox error={save.error} />
    </form>
  )
}

type Line = { item_id: string; lot_number: string; expires_on: string; quantity: string; unit_cost: string }
const blank = (): Line => ({ item_id: '', lot_number: '', expires_on: '', quantity: '', unit_cost: '' })

function ReceiptForm({ warehouse, onDone }: { warehouse: string; onDone: () => void }) {
  const refresh = useRefresh()
  const items = useItems()
  const [doc, setDoc] = useState('')
  const [lines, setLines] = useState<Line[]>([blank()])
  const set = (i: number, k: keyof Line, x: string) => setLines((ls) => ls.map((l, j) => (j === i ? { ...l, [k]: x } : l)))
  const save = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/inventory/receipts', {
      params: { header: siteHeader() },
      body: { warehouse_id: warehouse, document: doc, lines: lines.map((l) => ({ ...l, quantity: Number(l.quantity), unit_cost: Number(l.unit_cost) })) },
    })),
    onSuccess: () => { refresh(); onDone() },
  })
  const submit = (e: FormEvent) => { e.preventDefault(); save.mutate() }
  return (
    <form className="panel" onSubmit={submit} aria-label={t('Registrar entrada')}>
      <h2 className="flat">{t('Registrar entrada')}</h2>
      <Field label={t('Factura o remisión del proveedor')}><input required minLength={3} maxLength={60} value={doc} onChange={(e) => setDoc(e.target.value)} /></Field>
      {lines.map((l, i) => (
        <div key={i} className="fur-grid receipt-line">
          <Field label={t('Producto')}>
            <select required value={l.item_id} onChange={(e) => set(i, 'item_id', e.target.value)}>
              <option value="">{t('Elige…')}</option>
              {items.data?.filter((x) => x.active).map((x) => <option key={x.id} value={x.id}>{x.name}</option>)}
            </select>
          </Field>
          <Field label={t('Lote')}><input required maxLength={30} value={l.lot_number} onChange={(e) => set(i, 'lot_number', e.target.value)} /></Field>
          <Field label={t('Vence')}><input type="date" required min={bogotaDate()} value={l.expires_on} onChange={(e) => set(i, 'expires_on', e.target.value)} /></Field>
          <Field label={t('Cantidad')}><input type="number" required min={0.001} step="any" value={l.quantity} onChange={(e) => set(i, 'quantity', e.target.value)} /></Field>
          <Field label={t('Costo unitario')}><input type="number" required min={0} step="any" value={l.unit_cost} onChange={(e) => set(i, 'unit_cost', e.target.value)} /></Field>
        </div>
      ))}
      <div className="actions">
        <button type="button" onClick={() => setLines((ls) => [...ls, blank()])}>{t('Otra línea')}</button>
        <button type="submit" className="primary" disabled={save.isPending}>{t('Registrar entrada')}</button>
        <button type="button" onClick={onDone}>{t('Cancelar')}</button>
      </div>
      <ErrorBox error={save.error} />
    </form>
  )
}

function TransferForm({ from, rows, onDone }: { from: string; rows: Row[]; onDone: () => void }) {
  const refresh = useRefresh()
  const warehouses = useWarehouses()
  const [to, setTo] = useState('')
  const [lot, setLot] = useState('')
  const [n, setN] = useState('')
  const save = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/inventory/transfers', {
      params: { header: siteHeader() }, body: { from_warehouse_id: from, to_warehouse_id: to, lines: [{ lot_id: lot, quantity: Number(n) }] },
    })),
    onSuccess: () => { refresh(); onDone() },
  })
  return (
    <form className="panel" onSubmit={(e) => { e.preventDefault(); save.mutate() }}>
      <h2 className="flat">{t('Trasladar')}</h2>
      <div className="row">
        <Field label={t('Lote')}>
          <select required value={lot} onChange={(e) => setLot(e.target.value)}>
            <option value="">{t('Elige…')}</option>
            {rows.flatMap((r) => r.lots.filter((l) => !l.expired).map((l) => (
              <option key={l.lot_id} value={l.lot_id}>{r.item.name} · {l.lot_number} ({qty(l.quantity)})</option>
            )))}
          </select>
        </Field>
        <Field label={t('Cantidad')}><input type="number" required min={0.001} step="any" value={n} onChange={(e) => setN(e.target.value)} /></Field>
        <Field label={t('Hacia')}>
          <select required value={to} onChange={(e) => setTo(e.target.value)}>
            <option value="">{t('Elige…')}</option>
            {warehouses.data?.filter((w) => w.active && w.id !== from).map((w) => <option key={w.id} value={w.id}>{w.code} · {w.name}</option>)}
          </select>
        </Field>
      </div>
      <div className="actions">
        <button type="submit" className="primary" disabled={save.isPending}>{t('Trasladar')}</button>
        <button type="button" onClick={onDone}>{t('Cancelar')}</button>
      </div>
      <ErrorBox error={save.error} />
    </form>
  )
}

function AdjustForm({ warehouse, row, lot, onDone }: { warehouse: string; row: Row; lot: Row['lots'][number]; onDone: () => void }) {
  const refresh = useRefresh()
  const [n, setN] = useState('')
  const [reason, setReason] = useState('')
  const save = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/inventory/adjustments', {
      params: { header: siteHeader() }, body: { warehouse_id: warehouse, lot_id: lot.lot_id, quantity: Number(n), reason },
    })),
    onSuccess: () => { refresh(); onDone() },
  })
  return (
    <form className="panel" onSubmit={(e) => { e.preventDefault(); save.mutate() }}>
      <h2 className="flat">{t('Ajustar {item}, lote {lot}', { item: row.item.name, lot: lot.lot_number })}</h2>
      <div className="row">
        <Field label={t('Cantidad')} hint={t('Negativa para restar')}><input type="number" required step="any" value={n} onChange={(e) => setN(e.target.value)} /></Field>
        <Field label={t('Motivo')}><input required minLength={10} maxLength={500} value={reason} onChange={(e) => setReason(e.target.value)} /></Field>
      </div>
      <div className="actions">
        <button type="submit" className="primary" disabled={save.isPending}>{t('Ajustar')}</button>
        <button type="button" onClick={onDone}>{t('Cancelar')}</button>
      </div>
      <ErrorBox error={save.error} />
    </form>
  )
}

function KardexPanel({ warehouse, row, onClose }: { warehouse: string; row: Row; onClose: () => void }) {
  const { site } = useAuth()
  const list = useQuery({
    queryKey: ['kardex', site, warehouse, row.item.id],
    queryFn: async () => unwrap(await api.GET('/v1/warehouses/{id}/items/{item}/kardex', {
      params: { header: siteHeader(), path: { id: warehouse, item: row.item.id } },
    })),
  })
  return (
    <div className="panel">
      <div className="panel-head">
        <h2 className="flat">{t('Kárdex de {item}', { item: row.item.name })}</h2>
        <button type="button" onClick={onClose}>{t('Cerrar')}</button>
      </div>
      <ErrorBox error={list.error} />
      {list.isPending ? <Loading /> : (
        <div className="table-scroll">
          <table className="numbers">
            <thead>
              <tr>
                <th scope="col">{t('Fecha')}</th>
                <th scope="col">{t('Movimiento')}</th>
                <th scope="col">{t('Lote')}</th>
                <th scope="col">{t('Cantidad')}</th>
                <th scope="col">{t('Costo unitario')}</th>
                <th scope="col">{t('Total')}</th>
                <th scope="col">{t('Saldo')}</th>
                <th scope="col">{t('Promedio')}</th>
              </tr>
            </thead>
            <tbody>
              {list.data?.map((m) => (
                <tr key={m.id}>
                  <th scope="row">{formatDateTime(m.created_at)}<span className="sub">{m.created_by}{m.reason ? ` · ${m.reason}` : ''}</span></th>
                  <td>{moveLabel(m.kind)}</td>
                  <td>{m.lot_number}</td>
                  <td>{qty(m.quantity)}</td>
                  <td>{money(m.unit_cost)}</td>
                  <td>{money(m.total_cost)}</td>
                  <td>{qty(m.balance_after)}</td>
                  <td>{money(m.average_after)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  )
}
