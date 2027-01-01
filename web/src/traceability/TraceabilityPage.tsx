import { useMutation, useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { api, siteHeader, unwrap, type Schemas } from '../api/client'
import { useAuth } from '../auth/AuthContext'
import { currentLang, formatDate, formatDateTime, t } from '../i18n'
import { Empty, ErrorBox, Field, Loading } from '../ui/ui'
import { sismedCsv } from './sismed'

type Tab = 'trace' | 'sismed'

const money = (x: number) => x.toLocaleString('es-CO', { style: 'currency', currency: 'COP', maximumFractionDigits: 0 })
const monthLabel = (m: string) => new Date(`${m}-15T12:00:00Z`).toLocaleDateString(currentLang() === 'en' ? 'en-US' : 'es-CO', { month: 'short', year: 'numeric', timeZone: 'UTC' })
const qty = (x: number) => x.toLocaleString('es-CO', { maximumFractionDigits: 3 })
const kindLabel = (k: string) => ({
  receipt: t('Entrada'), transfer_in: t('Traslado recibido'), transfer_out: t('Traslado enviado'), adjustment_in: t('Ajuste de entrada'),
  adjustment_out: t('Ajuste de salida'), issue: t('Salida'), return: t('Devolución'),
})[k] ?? k
const refLabel = (r: string | null) => r === null ? '' : ({
  receipt: t('recepción'), purchase: t('orden de compra'), transfer: t('traslado'), adjustment: t('ajuste'), dispensation: t('dispensación'), surgery: t('cirugía'),
})[r] ?? r

/** Trazabilidad: rastreo de lotes por CUM e INVIMA y consolidado del SISMED. */
export function TraceabilityPage() {
  const [tab, setTab] = useState<Tab>('trace')
  return (
    <section>
      <div className="page-head"><h1>{t('Trazabilidad')}</h1></div>
      <div className="tabs" role="tablist" aria-label={t('Trazabilidad')}>
        {([['trace', t('Rastrear un lote')], ['sismed', t('Consolidado SISMED')]] as const).map(([k, label]) => (
          <button key={k} type="button" role="tab" aria-selected={tab === k} className={tab === k ? 'tab active' : 'tab'} onClick={() => setTab(k)}>{label}</button>
        ))}
      </div>
      {tab === 'trace' ? <Trace /> : <Sismed />}
    </section>
  )
}

function Trace() {
  const { can, site } = useAuth()
  const items = useQuery({ queryKey: ['items'], queryFn: async () => unwrap(await api.GET('/v1/items', { params: { header: siteHeader(), query: {} } })) })
  const [item, setItem] = useState('')
  const [lot, setLot] = useState('')
  const [asked, setAsked] = useState<{ item: string; lot: string } | null>(null)
  const trace = useQuery({
    queryKey: ['lot-trace', site, asked], enabled: asked !== null,
    queryFn: async () => unwrap(await api.GET('/v1/lot-trace', { params: { header: siteHeader(), query: { item_id: asked!.item, lot_number: asked!.lot } } })),
  })
  return (
    <>
      <form className="panel row" onSubmit={(e) => { e.preventDefault(); setAsked({ item, lot: lot.trim().toUpperCase() }) }}>
        <Field label={t('Producto')}>
          <select required value={item} onChange={(e) => setItem(e.target.value)}>
            <option value="">{t('Elige…')}</option>
            {(items.data ?? []).map((i) => <option key={i.id} value={i.id}>{i.name}{i.cum ? ` · CUM ${i.cum}` : ''}</option>)}
          </select>
        </Field>
        <Field label={t('Número de lote')} hint={t('Como aparece en el empaque o en la alerta sanitaria')}>
          <input required value={lot} maxLength={30} onChange={(e) => setLot(e.target.value)} />
        </Field>
        <button type="submit" className="primary">{t('Rastrear')}</button>
      </form>
      <ErrorBox error={trace.error} />
      {asked && trace.isPending && <Loading />}
      {trace.data && <TraceResult data={trace.data} canSeePatients={can('pharmacy.dispense')} />}
    </>
  )
}

function TraceResult({ data, canSeePatients }: { data: Schemas['LotTrace']; canSeePatients: boolean }) {
  const l = data.lot
  return (
    <>
      <h2>{l.name} · {t('lote {n}', { n: l.lot_number })}</h2>
      <dl className="facts">
        <dt>CUM</dt><dd>{l.cum ?? t('Sin CUM')}</dd>
        <dt>{t('Registro INVIMA')}</dt><dd>{l.invima ?? t('Sin registro')}</dd>
        <dt>{t('Vence')}</dt><dd>{formatDate(l.expires_on)}</dd>
        <dt>{t('Queda en la sede')}</dt><dd>{qty(l.on_hand)}</dd>
        <dt>{t('Entregado a pacientes')}</dt><dd>{data.patients === 1 ? t('{u} unidades a un paciente', { u: qty(data.dispensed) }) : t('{u} unidades a {n} pacientes', { u: qty(data.dispensed), n: data.patients })}</dd>
      </dl>
      <h2>{t('Movimientos en la sede')}</h2>
      {data.movements.length === 0 ? <Empty>{t('Este lote no ha tenido movimientos en esta sede.')}</Empty> : (
        <div className="table-scroll">
          <table className="stock">
            <thead><tr><th scope="col">{t('Fecha')}</th><th scope="col">{t('Bodega')}</th><th scope="col">{t('Movimiento')}</th><th scope="col">{t('Cantidad')}</th><th scope="col">{t('Costo unitario')}</th></tr></thead>
            <tbody>
              {data.movements.map((m, i) => (
                <tr key={i}>
                  <td>{formatDateTime(m.at)}</td>
                  <td>{m.warehouse}</td>
                  <td>{kindLabel(m.kind)}{m.reference_type && <span className="sub">{refLabel(m.reference_type)}</span>}</td>
                  <td className="num">{qty(m.quantity)}</td>
                  <td className="num">{money(m.unit_cost)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {canSeePatients && data.patients > 0 && <Recipients itemId={l.item_id} lotNumber={l.lot_number} />}
    </>
  )
}

function Recipients({ itemId, lotNumber }: { itemId: string; lotNumber: string }) {
  const [reason, setReason] = useState('')
  const list = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/lot-trace/recipients', { params: { header: siteHeader() }, body: { item_id: itemId, lot_number: lotNumber, reason } })),
  })
  return (
    <>
      <h2>{t('Pacientes que lo recibieron')}</h2>
      {!list.data && (
        <form className="panel" onSubmit={(e) => { e.preventDefault(); list.mutate() }}>
          <Field label={t('Motivo')} hint={t('La alerta sanitaria o el retiro del mercado. Cada paciente de la lista queda en la bitácora con este motivo.')}>
            <textarea required minLength={10} maxLength={500} rows={2} value={reason} onChange={(e) => setReason(e.target.value)} />
          </Field>
          <ErrorBox error={list.error} />
          <div className="actions"><button type="submit" disabled={list.isPending}>{t('Ver pacientes')}</button></div>
        </form>
      )}
      {list.data && (
        <div className="table-scroll">
          <table className="stock">
            <thead><tr><th scope="col">{t('Paciente')}</th><th scope="col">{t('Dónde')}</th><th scope="col">{t('Fecha')}</th><th scope="col">{t('Cantidad')}</th></tr></thead>
            <tbody>
              {list.data.map((r, i) => (
                <tr key={i}>
                  <th scope="row">{r.patient.full_name}<span className="sub">{r.patient.document_type} {r.patient.document_number}</span></th>
                  <td>{r.source === 'surgery' ? t('Cirugía') : t('Farmacia')}</td>
                  <td>{formatDateTime(r.at)}</td>
                  <td className="num">{qty(r.quantity)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </>
  )
}

function Sismed() {
  const { site } = useAuth()
  const now = new Date(new Date().toLocaleString('en-US', { timeZone: 'America/Bogota' }))
  const current = Math.floor(now.getMonth() / 3) + 1
  const options: { year: number; quarter: number }[] = []
  for (let i = 0; i < 6; i++) {
    const n = now.getFullYear() * 4 + current - 1 - i
    options.push({ year: Math.floor(n / 4), quarter: (n % 4) + 1 })
  }
  const [pick, setPick] = useState(`${options[0]!.year}-${options[0]!.quarter}`)
  const [year, quarter] = pick.split('-').map(Number) as [number, number]
  const report = useQuery({
    queryKey: ['sismed', site, pick],
    // Sin format=csv la respuesta es JSON.
    queryFn: async () => unwrap(await api.GET('/v1/reports/sismed', { params: { header: siteHeader(), query: { year, quarter } } })) as Schemas['SismedReport'],
  })
  const rep = report.data
  const download = () => {
    const url = URL.createObjectURL(new Blob([sismedCsv(rep!.rows)], { type: 'text/csv;charset=utf-8' }))
    const a = document.createElement('a')
    a.href = url
    a.download = `sismed-${year}-T${quarter}.csv`
    a.click()
    URL.revokeObjectURL(url)
  }
  return (
    <>
      <p>{t('Compras y entregas a pacientes de cada medicamento con CUM, por mes. Es la base para preparar el reporte de precios al SISMED; el archivo MED101 del anexo técnico 2 se arma aparte.')}</p>
      <div className="row compact">
        <Field label={t('Trimestre')}>
          <select value={pick} onChange={(e) => setPick(e.target.value)}>
            {options.map((o) => <option key={`${o.year}-${o.quarter}`} value={`${o.year}-${o.quarter}`}>{t('Trimestre {q} de {y}', { q: o.quarter, y: o.year })}</option>)}
          </select>
        </Field>
        {rep && rep.rows.length > 0 && <button type="button" onClick={download}>{t('Descargar CSV')}</button>}
      </div>
      <ErrorBox error={report.error} />
      {report.isPending ? <Loading /> : rep && (
        <>
          <p>{t('Del {a} al {b}. Se reporta a más tardar el {d}.', { a: formatDate(rep.from), b: formatDate(rep.to), d: formatDate(rep.due_on) })}</p>
          {rep.rows.length === 0 ? <Empty>{t('No hubo compras ni entregas de medicamentos con CUM en este trimestre.')}</Empty> : (
            <div className="table-scroll">
              <table className="stock">
                <thead>
                  <tr>
                    <th scope="col">{t('Mes')}</th><th scope="col">{t('Producto')}</th><th scope="col">{t('Unidades compradas')}</th>
                    <th scope="col">{t('Costo unitario')}</th><th scope="col">{t('Valor compras')}</th><th scope="col">{t('Unidades entregadas')}</th><th scope="col">{t('Valor al costo')}</th>
                  </tr>
                </thead>
                <tbody>
                  {rep.rows.map((r) => (
                    <tr key={`${r.month}-${r.item_id}`}>
                      <td className="nowrap">{monthLabel(r.month)}</td>
                      <th scope="row">{r.name}<span className="sub">CUM {r.cum}{r.invima ? ` · ${r.invima}` : ''}</span></th>
                      <td className="num">{qty(r.purchased_units)}</td>
                      <td className="num">{r.min_unit_cost === null ? '—' : r.min_unit_cost === r.max_unit_cost ? money(r.min_unit_cost) : `${money(r.min_unit_cost)} – ${money(r.max_unit_cost!)}`}</td>
                      <td className="num">{money(r.purchase_value)}</td>
                      <td className="num">{qty(r.dispensed_units)}</td>
                      <td className="num">{money(r.dispensed_value)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </>
      )}
    </>
  )
}
