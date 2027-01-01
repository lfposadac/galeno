import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { api, siteHeader, unwrap, type Schemas } from '../api/client'
import { formatDate, formatDateTime, t } from '../i18n'
import { Empty, ErrorBox, Field, Loading } from '../ui/ui'

type Sheet = Schemas['SupplySheet']

const qty = (x: number) => x.toLocaleString('es-CO', { maximumFractionDigits: 3 })
const money = (x: number) => x.toLocaleString('es-CO', { style: 'currency', currency: 'COP', maximumFractionDigits: 0 })

/**
 * Hoja de gastos de una cirugía: el carro que sugieren las plantillas de sus
 * procedimientos, lo usado (descargado del kárdex de la bodega de cirugía) y
 * lo devuelto. Lo registra el equipo quirúrgico en sala o hasta 24 horas después.
 */
export function SupplySheet({ id, inTeam, open }: { id: string; inTeam: boolean; open: boolean }) {
  const client = useQueryClient()
  const [picked, setPicked] = useState('')
  const fetchSheet = async (warehouseId: string) => unwrap(await api.GET('/v1/surgeries/{id}/supplies', {
    params: { header: siteHeader(), path: { id }, query: warehouseId ? { warehouse_id: warehouseId } : {} } }))
  // Primero sin bodega, para saber cuáles hay; luego con la elegida, para ver lo disponible.
  const base = useQuery({ queryKey: ['supplies', id, ''], queryFn: () => fetchSheet('') })
  const warehouse = picked || base.data?.warehouses[0]?.id || ''
  const sheet = useQuery({ queryKey: ['supplies', id, warehouse], enabled: !!warehouse, queryFn: () => fetchSheet(warehouse) })
  const data: Sheet | undefined = sheet.data ?? base.data
  const [amounts, setAmounts] = useState<Record<string, string>>({})
  const [lots, setLots] = useState<Record<string, string>>({})
  const [back, setBack] = useState<Record<string, string>>({})
  const [reason, setReason] = useState('')
  const [returning, setReturning] = useState(false)
  const refresh = () => {
    setAmounts({}); setLots({}); setBack({}); setReason(''); setReturning(false)
    void client.invalidateQueries({ queryKey: ['supplies', id] })
  }
  const use = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/surgeries/{id}/supplies', {
      params: { header: siteHeader(), path: { id } },
      body: { warehouse_id: warehouse, lines: data!.kit.filter((k) => Number(amounts[k.item_id] || 0) > 0)
        .map((k) => ({ item_id: k.item_id, quantity: Number(amounts[k.item_id]), lot_number: lots[k.item_id]?.trim() || null })) },
    })),
    onSuccess: refresh,
  })
  const giveBack = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/surgeries/{id}/supplies/returns', {
      params: { header: siteHeader(), path: { id } },
      body: { reason, lines: data!.lines.filter((l) => Number(back[l.id] || 0) > 0).map((l) => ({ supply_id: l.id, quantity: Number(back[l.id]) })) },
    })),
    onSuccess: refresh,
  })
  if (base.isPending) return <Loading />
  if (base.error) return <ErrorBox error={base.error} />
  if (!data) return null
  const writable = inTeam && open && !!warehouse
  const used = data.lines.filter((l) => l.quantity > 0)

  return (
    <section className="supply-sheet no-print">
      <h2>{t('Hoja de gastos')}</h2>
      {data.warehouses.length > 1 && (
        <Field label={t('Bodega de cirugía')}>
          <select value={warehouse} onChange={(e) => setPicked(e.target.value)}>
            {data.warehouses.map((w) => <option key={w.id} value={w.id}>{w.code} · {w.name}</option>)}
          </select>
        </Field>
      )}
      {data.kit.length === 0 ? (
        <p className="sub">{t('Los procedimientos de esta cirugía no tienen carro quirúrgico en la sede.')}</p>
      ) : (
        <form onSubmit={(e) => { e.preventDefault(); use.mutate() }}>
          <div className="table-scroll">
            <table className="stock">
              <caption>{t('Carro quirúrgico')}</caption>
              <thead>
                <tr>
                  <th scope="col">{t('Insumo')}</th>
                  <th scope="col">{t('En el carro')}</th>
                  <th scope="col">{t('Usado')}</th>
                  <th scope="col">{t('Disponible')}</th>
                  {writable && <th scope="col">{t('Registrar ahora')}</th>}
                  {writable && <th scope="col">{t('Lote leído (opcional)')}</th>}
                </tr>
              </thead>
              <tbody>
                {data.kit.map((k) => (
                  <tr key={k.item_id}>
                    <th scope="row">{k.name}<span className="sub">{k.code} · {k.unit}</span></th>
                    <td className="num">{qty(k.quantity)}</td>
                    <td className="num">{qty(k.used)}</td>
                    <td className="num">{k.available == null ? '—' : qty(k.available)}</td>
                    {writable && (
                      <td>
                        <input className="qty" type="number" min={0} step="any" aria-label={t('Registrar ahora de {m}', { m: k.name })}
                          value={amounts[k.item_id] ?? ''} onChange={(e) => setAmounts({ ...amounts, [k.item_id]: e.target.value })} />
                      </td>
                    )}
                    {writable && (
                      <td>
                        <input className="lot" aria-label={t('Lote leído de {m}', { m: k.name })} placeholder={t('Automático')}
                          value={lots[k.item_id] ?? ''} onChange={(e) => setLots({ ...lots, [k.item_id]: e.target.value })} />
                      </td>
                    )}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          {writable && (
            <div className="actions">
              <button type="submit" className="primary" disabled={use.isPending}>{t('Registrar consumo')}</button>
            </div>
          )}
          <ErrorBox error={use.error} />
        </form>
      )}

      <h3>{t('Consumos')}</h3>
      {data.lines.length === 0 ? <Empty>{t('Aún no hay consumos registrados.')}</Empty> : (
        <div className="table-scroll">
          <table className="stock">
            <thead>
              <tr>
                <th scope="col">{t('Insumo')}</th>
                <th scope="col">{t('Lote')}</th>
                <th scope="col">{t('Cantidad')}</th>
                <th scope="col">{t('Costo')}</th>
                <th scope="col">{t('Registró')}</th>
                {returning && <th scope="col">{t('Devolver')}</th>}
              </tr>
            </thead>
            <tbody>
              {data.lines.map((l) => (
                <tr key={l.id} className={l.quantity < 0 ? 'returned' : undefined}>
                  <th scope="row">{l.name}{l.quantity < 0 && <span className="sub">{t('Devolución: {r}', { r: l.reason ?? '' })}</span>}</th>
                  <td>{l.lot_number}<span className="sub">{t('Vence {d}', { d: formatDate(l.expires_on) })}</span></td>
                  <td className="num">{qty(l.quantity)} <span className="sub">{l.unit}</span></td>
                  <td className="num">{money(l.total_cost)}</td>
                  <td>{l.recorded_by}<span className="sub">{formatDateTime(l.recorded_at)}</span></td>
                  {returning && (
                    <td>
                      {l.quantity > 0 && l.quantity - l.returned > 0 && (
                        <input className="qty" type="number" min={0} max={l.quantity - l.returned} step="any"
                          aria-label={t('Devolver de {m}', { m: l.name })} value={back[l.id] ?? ''}
                          onChange={(e) => setBack({ ...back, [l.id]: e.target.value })} />
                      )}
                    </td>
                  )}
                </tr>
              ))}
            </tbody>
            <tfoot>
              <tr><th scope="row" colSpan={3}>{t('Cargo a la cuenta del paciente')}</th><td className="num"><strong>{money(data.total)}</strong></td><td colSpan={returning ? 2 : 1} /></tr>
            </tfoot>
          </table>
        </div>
      )}
      {inTeam && open && used.length > 0 && !returning && (
        <button type="button" className="link" onClick={() => setReturning(true)}>{t('Registrar devolución')}</button>
      )}
      {returning && (
        <form className="panel" onSubmit={(e) => { e.preventDefault(); giveBack.mutate() }}>
          <p className="sub">{t('Lo que salió y no se usó vuelve al mismo lote, al costo con que salió, y baja el cargo.')}</p>
          <Field label={t('Motivo')}>
            <textarea required minLength={10} maxLength={500} rows={2} value={reason} onChange={(e) => setReason(e.target.value)} />
          </Field>
          <div className="actions">
            <button type="submit" className="primary" disabled={giveBack.isPending}>{t('Registrar devolución')}</button>
            <button type="button" onClick={() => setReturning(false)}>{t('Cancelar')}</button>
          </div>
          <ErrorBox error={giveBack.error} />
        </form>
      )}
    </section>
  )
}
