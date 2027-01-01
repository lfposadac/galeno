import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { api, siteHeader, unwrap, type Schemas } from '../api/client'
import { useAuth } from '../auth/AuthContext'
import { formatDate, formatDateTime, t } from '../i18n'
import { Empty, ErrorBox, Field, Loading } from '../ui/ui'

type Dispensing = Schemas['Dispensing']
type Line = Dispensing['lines'][number]

const qty = (x: number) => x.toLocaleString('es-CO', { maximumFractionDigits: 3 })
const money = (x: number) => x.toLocaleString('es-CO', { style: 'currency', currency: 'COP', maximumFractionDigits: 0 })

/** Fórmulas de la sede por entregar y la dispensación de una de ellas. */
export function PharmacyPage() {
  const { site } = useAuth()
  const [open, setOpen] = useState<string | null>(null)
  const queue = useQuery({
    queryKey: ['pharmacy-queue', site],
    queryFn: async () => unwrap(await api.GET('/v1/pharmacy/queue', { params: { header: siteHeader() } })),
  })
  if (open) return <DispensePanel id={open} onClose={() => setOpen(null)} />
  const rows = queue.data ?? []
  const overdue = rows.filter((r) => r.overdue).length
  return (
    <section>
      <div className="page-head"><h1>{t('Dispensación')}</h1></div>
      <ErrorBox error={queue.error} />
      {queue.isPending ? <Loading /> : rows.length === 0 ? (
        <Empty>{t('No hay fórmulas por entregar en esta sede.')}</Empty>
      ) : (
        <>
          <p className="lead">
            {t('{n} fórmulas por entregar', { n: rows.length })}
            {overdue > 0 && <strong className="stock-alert"> · {t('{n} con pendientes de más de 48 horas', { n: overdue })}</strong>}
          </p>
          <div className="table-scroll">
            <table className="stock">
              <thead>
                <tr>
                  <th scope="col">{t('Paciente')}</th>
                  <th scope="col">{t('Formuló')}</th>
                  <th scope="col">{t('Vigente hasta')}</th>
                  <th scope="col">{t('Por entregar')}</th>
                  <th scope="col">{t('Estado')}</th>
                </tr>
              </thead>
              <tbody>
                {rows.map((r) => (
                  <tr key={r.prescription_id} className={r.overdue ? 'low' : undefined}>
                    <th scope="row">
                      <button type="button" className="link" onClick={() => setOpen(r.prescription_id)}>{r.patient_name}</button>
                      <span className="sub">{r.patient_document}</span>
                    </th>
                    <td>{r.prescriber_name}<span className="sub">{formatDateTime(r.created_at)}</span></td>
                    <td>{formatDate(r.valid_until)}</td>
                    <td className="num">{t('{n} unidades', { n: qty(r.pending_units) })}<span className="sub">{r.lines === 1 ? t('1 línea') : t('{n} líneas', { n: r.lines })}</span></td>
                    <td>
                      {r.overdue ? <span className="tag danger">{t('Pendiente vencido')}</span>
                        : r.due_at ? t('Pendiente hasta {d}', { d: formatDateTime(r.due_at) })
                        : t('Sin reclamar')}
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

function DispensePanel({ id, onClose }: { id: string; onClose: () => void }) {
  const { site, can } = useAuth()
  const client = useQueryClient()
  const pharmacies = useQuery({
    queryKey: ['pharmacies', site],
    queryFn: async () => unwrap(await api.GET('/v1/pharmacy/warehouses', { params: { header: siteHeader() } })),
  })
  const [picked, setPicked] = useState('')
  const warehouse = picked || pharmacies.data?.[0]?.id || ''
  const state = useQuery({
    queryKey: ['dispensing', id, warehouse],
    enabled: !!warehouse,
    queryFn: async () => unwrap(await api.GET('/v1/prescriptions/{id}/dispensing', {
      params: { header: siteHeader(), path: { id }, query: { warehouse_id: warehouse } } })),
  })
  const [amounts, setAmounts] = useState<Record<number, string>>({})
  const [lots, setLots] = useState<Record<number, string>>({})
  const [receivedBy, setReceivedBy] = useState('')
  const [control, setControl] = useState('')
  const [returning, setReturning] = useState<string | null>(null)
  const d = state.data
  const amount = (l: Line) => amounts[l.line] ?? String(Math.max(0, Math.min(l.pending, l.available ?? 0)))
  const anyControlled = d?.lines.some((l) => l.controlled && l.pending > 0) ?? false
  const refresh = () => {
    void client.invalidateQueries({ queryKey: ['dispensing', id] })
    void client.invalidateQueries({ queryKey: ['pharmacy-queue'] })
    void client.invalidateQueries({ queryKey: ['stock'] })
  }
  const give = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/prescriptions/{id}/dispensations', {
      params: { header: siteHeader(), path: { id } },
      body: {
        warehouse_id: warehouse, received_by: receivedBy, control_document: control.trim() || null,
        lines: d!.lines.filter((l) => l.pending > 0).map((l) => ({ line: l.line, quantity: Number(amount(l)), lot_number: lots[l.line]?.trim() || null })),
      },
    })),
    onSuccess: () => { setAmounts({}); setLots({}); refresh() },
  })

  return (
    <section>
      <div className="page-head">
        <h1>{t('Dispensar fórmula')}</h1>
        <div className="actions"><button type="button" onClick={onClose}>{t('Volver a la cola')}</button></div>
      </div>
      <ErrorBox error={pharmacies.error ?? state.error} />
      {pharmacies.data && pharmacies.data.length === 0 && <Empty>{t('La sede no tiene una farmacia activa.')}</Empty>}
      {!d ? (state.isPending && warehouse ? <Loading /> : null) : (
        <>
          <div className="panel rx-head">
            <div>
              <h2 className="flat">{d.prescription.patient_name}</h2>
              <p className="sub">{d.prescription.patient_document} · {t('Diagnóstico {c}', { c: d.prescription.diagnosis_code })}</p>
            </div>
            <dl className="rx-facts">
              <div><dt>{t('Formuló')}</dt><dd>{d.prescription.prescriber_name} · {d.prescription.prescriber_rethus}</dd></div>
              <div><dt>{t('Fecha')}</dt><dd>{formatDateTime(d.prescription.created_at)}</dd></div>
              <div><dt>{t('Vigente hasta')}</dt><dd>{formatDate(d.prescription.valid_until)}{d.expired && <span className="tag danger">{t('Vencida')}</span>}</dd></div>
            </dl>
            {(pharmacies.data?.length ?? 0) > 1 && (
              <Field label={t('Farmacia')}>
                <select value={warehouse} onChange={(e) => setPicked(e.target.value)}>
                  {pharmacies.data!.map((w) => <option key={w.id} value={w.id}>{w.code} · {w.name}</option>)}
                </select>
              </Field>
            )}
          </div>

          <form onSubmit={(e) => { e.preventDefault(); give.mutate() }}>
            <div className="table-scroll">
              <table className="stock">
                <thead>
                  <tr>
                    <th scope="col">{t('Medicamento')}</th>
                    <th scope="col">{t('Formulado')}</th>
                    <th scope="col">{t('Entregado')}</th>
                    <th scope="col">{t('Pendiente')}</th>
                    <th scope="col">{t('Disponible')}</th>
                    <th scope="col">{t('Entregar ahora')}</th>
                    <th scope="col">{t('Lote leído (opcional)')}</th>
                  </tr>
                </thead>
                <tbody>
                  {d.lines.map((l) => (
                    <tr key={l.line} className={l.overdue ? 'low' : undefined}>
                      <th scope="row">
                        {l.dci} {l.concentration}
                        {l.controlled && <span className="tag warn">{t('Control especial')}</span>}
                        <span className="sub">{l.form} · {l.dose} {t('cada {h} h por {d} días', { h: l.frequency_hours, d: l.duration_days })}</span>
                      </th>
                      <td className="num">{qty(l.total_units)}<span className="sub">{l.total_units_words}</span></td>
                      <td className="num">{qty(l.dispensed)}{l.returned > 0 && <span className="sub">{t('{n} devueltas', { n: qty(l.returned) })}</span>}</td>
                      <td className="num">
                        {qty(l.pending)}
                        {l.due_at && l.pending > 0 && (
                          <span className={l.overdue ? 'sub overdue' : 'sub'}>
                            {l.overdue ? t('Venció {d}', { d: formatDateTime(l.due_at) }) : t('Hasta {d}', { d: formatDateTime(l.due_at) })}
                          </span>
                        )}
                      </td>
                      <td className="num">{l.available == null ? '—' : qty(l.available)}</td>
                      <td>
                        {l.pending > 0 ? (
                          <input className="qty" type="number" min={0} max={l.pending} step={1} inputMode="numeric"
                            aria-label={t('Entregar ahora de {m}', { m: l.dci })} value={amount(l)}
                            onChange={(e) => setAmounts({ ...amounts, [l.line]: e.target.value })} />
                        ) : <span className="sub">{t('Completa')}</span>}
                      </td>
                      <td>
                        {l.pending > 0 && (
                          <input className="lot" aria-label={t('Lote leído de {m}', { m: l.dci })} placeholder={t('Automático')}
                            value={lots[l.line] ?? ''} onChange={(e) => setLots({ ...lots, [l.line]: e.target.value })} />
                        )}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            {!d.complete && !d.expired && !d.prescription.cancellation && (
              <div className="panel">
                <div className="row">
                  <Field label={t('Recibe')} hint={t('El paciente o quien reclama por él')}>
                    <input required minLength={3} maxLength={120} value={receivedBy} onChange={(e) => setReceivedBy(e.target.value)} />
                  </Field>
                  {anyControlled && (
                    <Field label={t('Número del recetario oficial')} hint={t('Control especial: hasta 15 días desde la fecha de la fórmula')}>
                      <input required maxLength={30} value={control} onChange={(e) => setControl(e.target.value)} />
                    </Field>
                  )}
                </div>
                {anyControlled && !can('pharmacy.controlled') && (
                  <p className="sub">{t('Tu rol no dispensa medicamentos de control especial.')}</p>
                )}
                <p className="sub">{t('Si no hay existencias, entrega cero: queda la reclamación y el pendiente vence a las 48 horas.')}</p>
                <div className="actions">
                  <button type="submit" className="primary" disabled={give.isPending}>{t('Registrar entrega')}</button>
                </div>
                <ErrorBox error={give.error} />
              </div>
            )}
          </form>

          <h2>{t('Entregas')}</h2>
          {d.dispensations.length === 0 ? <Empty>{t('Aún no se ha entregado nada de esta fórmula.')}</Empty> : (
            <ol className="deliveries">
              {d.dispensations.map((x) => (
                <li key={x.id}>
                  <p>
                    <strong>{formatDateTime(x.dispensed_at)}</strong> · {x.warehouse} · {t('entregó {a}, recibió {b}', { a: x.dispensed_by, b: x.received_by })}
                    {x.control_document && <> · {t('Recetario {n}', { n: x.control_document })}</>}
                  </p>
                  <ul>
                    {x.lines.map((l) => {
                      const line = d.lines.find((y) => y.line === l.line)
                      return (
                        <li key={l.id}>
                          {line?.dci}: {l.quantity === 0 ? t('no había; quedó pendiente') : t('{n} del lote {lot} (vence {d}) a {c}',
                            { n: qty(l.quantity), lot: l.lot_number ?? '', d: l.expires_on ? formatDate(l.expires_on) : '', c: money(l.unit_cost) })}
                          {l.returned > 0 && <> · {t('{n} devueltas', { n: qty(l.returned) })}</>}
                        </li>
                      )
                    })}
                  </ul>
                  {x.lines.some((l) => l.quantity - l.returned > 0) && returning !== x.id && (
                    <button type="button" className="link" onClick={() => setReturning(x.id)}>{t('Registrar devolución')}</button>
                  )}
                  {returning === x.id && <ReturnForm dispensation={x} lines={d.lines} onDone={() => { setReturning(null); refresh() }} />}
                </li>
              ))}
            </ol>
          )}
        </>
      )}
    </section>
  )
}

function ReturnForm({ dispensation, lines, onDone }: { dispensation: Dispensing['dispensations'][number]; lines: Line[]; onDone: () => void }) {
  const [amounts, setAmounts] = useState<Record<string, string>>({})
  const [reason, setReason] = useState('')
  const open = dispensation.lines.filter((l) => l.quantity - l.returned > 0)
  const save = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/dispensations/{id}/returns', {
      params: { header: siteHeader(), path: { id: dispensation.id } },
      body: { reason, lines: open.filter((l) => Number(amounts[l.id] || 0) > 0).map((l) => ({ line_id: l.id, quantity: Number(amounts[l.id]) })) },
    })),
    onSuccess: onDone,
  })
  return (
    <form className="panel" onSubmit={(e) => { e.preventDefault(); save.mutate() }}>
      <h3 className="flat">{t('Devolución')}</h3>
      <p className="sub">{t('Vuelve al mismo lote, al costo con que salió. No reabre lo pendiente.')}</p>
      <div className="row">
        {open.map((l) => (
          <Field key={l.id} label={t('{m}, lote {lot} (máximo {n})', { m: lines.find((y) => y.line === l.line)?.dci ?? '', lot: l.lot_number ?? '', n: qty(l.quantity - l.returned) })}>
            <input className="qty" type="number" min={0} max={l.quantity - l.returned} step={1} value={amounts[l.id] ?? ''}
              onChange={(e) => setAmounts({ ...amounts, [l.id]: e.target.value })} />
          </Field>
        ))}
      </div>
      <Field label={t('Motivo')}>
        <textarea required minLength={10} maxLength={500} rows={2} value={reason} onChange={(e) => setReason(e.target.value)} />
      </Field>
      <div className="actions">
        <button type="submit" className="primary" disabled={save.isPending}>{t('Registrar devolución')}</button>
        <button type="button" onClick={onDone}>{t('Cancelar')}</button>
      </div>
      <ErrorBox error={save.error} />
    </form>
  )
}
