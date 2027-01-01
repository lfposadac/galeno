import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { api, siteHeader, unwrap, type Schemas } from '../api/client'
import { useAuth } from '../auth/AuthContext'
import { formatDateTime, t } from '../i18n'
import { Empty, ErrorBox, Field, Loading } from '../ui/ui'
import { FlagTag, areaLabel, formatValue, rangeText, sampleStatusLabel } from './labels'

type Work = Schemas['LabWorkItem']
type Sample = Schemas['LabSample']

/** Lista de trabajo del laboratorio de la sede y el proceso de cada muestra. */
export function LabPage() {
  const { site } = useAuth()
  const [all, setAll] = useState(false)
  const [open, setOpen] = useState<Work | null>(null)
  const list = useQuery({
    queryKey: ['lab-worklist', site, all],
    queryFn: async () => unwrap(await api.GET('/v1/lab/worklist', { params: { header: siteHeader(), query: all ? { all: 'true' } : {} } })),
  })
  if (open) return <OrderPanel work={open} onClose={() => setOpen(null)} />
  const rows = list.data ?? []
  return (
    <section>
      <div className="page-head"><h1>{t('Laboratorio')}</h1></div>
      <label className="check">
        <input type="checkbox" checked={all} onChange={(e) => setAll(e.target.checked)} />
        {t('Incluir los ya validados')}
      </label>
      <ReceiveHL7 />
      <ErrorBox error={list.error} />
      {list.isPending ? <Loading /> : rows.length === 0 ? <Empty>{t('No hay órdenes de laboratorio pendientes en esta sede.')}</Empty> : (
        <div className="table-scroll">
          <table className="stock">
            <thead>
              <tr>
                <th scope="col">{t('Paciente')}</th>
                <th scope="col">{t('Examen')}</th>
                <th scope="col">{t('Muestra y tubo')}</th>
                <th scope="col">{t('Ordenó')}</th>
                <th scope="col">{t('Estado')}</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((w) => (
                <tr key={w.order_id} className={w.priority === 'urgent' && !w.sample ? 'low' : undefined}>
                  <th scope="row">
                    <button type="button" className="link" onClick={() => setOpen(w)}>{w.patient_name}</button>
                    <span className="sub">{w.patient_document}</span>
                  </th>
                  <td>
                    {w.description}
                    {w.priority === 'urgent' && <span className="tag danger">{t('Urgente')}</span>}
                    <span className="sub">{w.cups_code} · {areaLabel(w.area)}</span>
                  </td>
                  <td>{w.specimen}<span className="sub">{w.container}</span></td>
                  <td>{w.ordered_by}<span className="sub">{formatDateTime(w.ordered_at)}</span></td>
                  <td>
                    {w.sample ? <>{sampleStatusLabel(w.sample.status)}<span className="sub">{w.sample.accession}</span></> : t('Sin muestra')}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  )
}

/** Pegar un ORU^R01 del LIS: el resultado entra preliminar en su muestra. */
function ReceiveHL7() {
  const client = useQueryClient()
  const [open, setOpen] = useState(false)
  const [message, setMessage] = useState('')
  const receive = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/lab/hl7', { params: { header: siteHeader() }, body: { message } })),
    onSuccess: () => { setMessage(''); void client.invalidateQueries({ queryKey: ['lab-worklist'] }) },
  })
  if (!open) return <button type="button" className="link" onClick={() => setOpen(true)}>{t('Recibir un resultado del LIS (HL7)')}</button>
  return (
    <form className="panel" onSubmit={(e) => { e.preventDefault(); receive.mutate() }}>
      <Field label={t('Mensaje ORU^R01')} hint={t('La muestra se busca por la accesión (OBR-3); el resultado entra preliminar y lo valida bacteriología.')}>
        <textarea className="mono" required rows={6} value={message} onChange={(e) => setMessage(e.target.value)} />
      </Field>
      <div className="actions">
        <button type="submit" className="primary" disabled={receive.isPending}>{t('Recibir')}</button>
        <button type="button" onClick={() => setOpen(false)}>{t('Cerrar')}</button>
      </div>
      <ErrorBox error={receive.error} />
      {receive.data && <p role="status">{t('Resultado recibido para {a}: {p}', { a: receive.data.sample.accession, p: receive.data.sample.patient_name })}</p>}
    </form>
  )
}

function OrderPanel({ work, onClose }: { work: Work; onClose: () => void }) {
  const client = useQueryClient()
  const [sampleId, setSampleId] = useState(work.sample?.id ?? '')
  const sample = useQuery({
    queryKey: ['lab-sample', sampleId],
    enabled: !!sampleId,
    queryFn: async () => unwrap(await api.GET('/v1/samples/{id}', { params: { header: siteHeader(), path: { id: sampleId } } })),
  })
  const [consent, setConsent] = useState('')
  const collect = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/orders/{id}/samples', {
      params: { header: siteHeader(), path: { id: work.order_id } }, body: { consent_by: consent.trim() || null } })),
    onSuccess: (s) => {
      client.setQueryData(['lab-sample', s.id], s)
      setSampleId(s.id)
      void client.invalidateQueries({ queryKey: ['lab-worklist'] })
    },
  })
  const s = sample.data
  const live = s && s.status !== 'rejected'
  return (
    <section>
      <div className="page-head">
        <h1>{work.description}</h1>
        <div className="actions"><button type="button" onClick={onClose}>{t('Volver a la lista')}</button></div>
      </div>
      <div className="panel rx-head">
        <div>
          <h2 className="flat">{work.patient_name}</h2>
          <p className="sub">{work.patient_document} · {t('ordenó {a} el {d}', { a: work.ordered_by, d: formatDateTime(work.ordered_at) })}</p>
        </div>
        <dl className="rx-facts">
          <div><dt>{t('Muestra')}</dt><dd>{work.specimen}</dd></div>
          <div><dt>{t('Tubo')}</dt><dd>{work.container}</dd></div>
          {s && <div><dt>{t('Accesión')}</dt><dd>{s.accession} · {sampleStatusLabel(s.status)}</dd></div>}
          {s?.test.conditions && <div><dt>{t('Condiciones')}</dt><dd>{s.test.conditions}</dd></div>}
        </dl>
        {s?.indication && <p><strong>{t('Indicación:')}</strong> {s.indication}</p>}
        {s?.test.notifiable && <p className="stock-alert">{t('Evento de notificación obligatoria: si el resultado lo confirma, repórtalo al SIVIGILA.')}</p>}
      </div>
      <ErrorBox error={sample.error} />
      {(!sampleId || s?.status === 'rejected') && (
        <form className="panel" onSubmit={(e) => { e.preventDefault(); collect.mutate() }}>
          {s?.status === 'rejected' && <p className="stock-alert">{t('Muestra rechazada: {r}', { r: s.rejected_reason ?? '' })}</p>}
          {work.consent_required && (
            <Field label={t('Consentimiento informado firmado por')} hint={t('Este examen exige asesoría y el consentimiento de la persona')}>
              <input required minLength={3} maxLength={120} value={consent} onChange={(e) => setConsent(e.target.value)} />
            </Field>
          )}
          <div className="actions"><button type="submit" className="primary" disabled={collect.isPending}>{t('Registrar toma de muestra')}</button></div>
          <ErrorBox error={collect.error} />
        </form>
      )}
      {sampleId && sample.isPending && <Loading />}
      {live && <SampleWork s={s} onChange={(x) => client.setQueryData(['lab-sample', x.id], x)} />}
    </section>
  )
}

function SampleWork({ s, onChange }: { s: Sample; onChange: (s: Sample) => void }) {
  const client = useQueryClient()
  const last = s.results[0]
  const pending = last && !last.validated_at
  const [editing, setEditing] = useState(!last)
  const [values, setValues] = useState<Record<string, string>>(() =>
    Object.fromEntries((last?.values ?? []).map((v) => [v.parameter, v.numeric_value != null ? String(v.numeric_value).replace('.', ',') : v.text_value ?? ''])))
  const [isolates, setIsolates] = useState<IsolateDraft[]>(() => (last?.isolates ?? []).map((i) => ({ organism: i.organism, count: i.count,
    susceptibilities: i.susceptibilities.map((x) => ({ antibiotic: x.antibiotic, interpretation: x.interpretation, mic: x.mic == null ? '' : String(x.mic) })) })))
  const [narrative, setNarrative] = useState(() => last?.narrative ?? { macroscopic: '', microscopic: '', diagnosis: '' })
  const [comment, setComment] = useState('')
  const [reason, setReason] = useState('')
  const [notified, setNotified] = useState('')
  const [rejecting, setRejecting] = useState(false)
  const done = (x: Sample) => {
    onChange(x)
    setEditing(false); setReason(''); setNotified(''); setRejecting(false)
    void client.invalidateQueries({ queryKey: ['lab-worklist'] })
  }
  const enter = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/samples/{id}/results', {
      params: { header: siteHeader(), path: { id: s.id } },
      body: { values: s.test.parameters.map((p) => ({ parameter: p.code, value: values[p.code] ?? '' })), comment: comment.trim() || null,
        correction_reason: last ? reason : null,
        ...(s.test.report_kind === 'culture' && values.GROWTH === 'Crecimiento' ? { isolates: isolates.map((i) => ({ organism: i.organism, count: i.count,
          susceptibilities: i.susceptibilities.map((x) => ({ antibiotic: x.antibiotic, interpretation: x.interpretation as 'S' | 'I' | 'R',
            mic: x.mic.trim() ? Number(x.mic.replace(',', '.')) : null })) })) } : {}),
        ...(s.test.report_kind === 'pathology' ? { narrative } : {}) },
    })),
    onSuccess: done,
  })
  const validate = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/samples/{id}/validate', {
      params: { header: siteHeader(), path: { id: s.id } }, body: { critical_notified_to: notified.trim() || null } })),
    onSuccess: done,
  })
  const reject = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/samples/{id}/reject', { params: { header: siteHeader(), path: { id: s.id } }, body: { reason } })),
    onSuccess: done,
  })

  return (
    <>
      {editing ? (
        <form className="panel" onSubmit={(e) => { e.preventDefault(); enter.mutate() }}>
          <h2 className="flat">{last ? t('Corregir el resultado') : t('Reportar el resultado')}</h2>
          {s.test.parameters.length > 0 && <div className="table-scroll">
            <table className="stock">
              <thead><tr><th scope="col">{t('Parámetro')}</th><th scope="col">{t('Valor')}</th><th scope="col">{t('Referencia')}</th></tr></thead>
              <tbody>
                {s.test.parameters.map((p) => (
                  <tr key={p.code}>
                    <th scope="row">{p.name}{p.unit && <span className="sub">{p.unit}</span>}</th>
                    <td>
                      {p.options.length ? (
                        <select required aria-label={p.name} value={values[p.code] ?? ''} onChange={(e) => setValues({ ...values, [p.code]: e.target.value })}>
                          <option value="">{t('Elige')}</option>
                          {p.options.map((o) => <option key={o} value={o}>{o}</option>)}
                        </select>
                      ) : (
                        <input className="qty" required inputMode="decimal" aria-label={p.name} value={values[p.code] ?? ''}
                          onChange={(e) => setValues({ ...values, [p.code]: e.target.value })} />
                      )}
                    </td>
                    <td>{rangeText(p.range)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>}
          {s.test.report_kind === 'culture' && values.GROWTH === 'Crecimiento' && <CultureEditor isolates={isolates} onChange={setIsolates} />}
          {s.test.report_kind === 'pathology' && (
            <>
              <Field label={t('Descripción macroscópica')}><textarea required minLength={3} maxLength={4000} rows={3} value={narrative.macroscopic} onChange={(e) => setNarrative({ ...narrative, macroscopic: e.target.value })} /></Field>
              <Field label={t('Descripción microscópica')}><textarea required minLength={3} maxLength={4000} rows={4} value={narrative.microscopic} onChange={(e) => setNarrative({ ...narrative, microscopic: e.target.value })} /></Field>
              <Field label={t('Diagnóstico')}><textarea required minLength={3} maxLength={4000} rows={2} value={narrative.diagnosis} onChange={(e) => setNarrative({ ...narrative, diagnosis: e.target.value })} /></Field>
            </>
          )}
          <Field label={t('Comentario (opcional)')}><textarea rows={2} maxLength={1000} value={comment} onChange={(e) => setComment(e.target.value)} /></Field>
          {last && (
            <Field label={t('Por qué se corrige')}>
              <textarea required minLength={10} maxLength={500} rows={2} value={reason} onChange={(e) => setReason(e.target.value)} />
            </Field>
          )}
          <div className="actions">
            <button type="submit" className="primary" disabled={enter.isPending}>{t('Guardar resultado')}</button>
            {last && <button type="button" onClick={() => setEditing(false)}>{t('Cancelar')}</button>}
          </div>
          <ErrorBox error={enter.error} />
        </form>
      ) : (
        <div className="actions">
          <button type="button" onClick={() => setEditing(true)}>{t('Corregir el resultado')}</button>
        </div>
      )}
      {s.status !== 'rejected' && s.test.report_kind === 'values' && <OrderHL7 id={s.id} />}

      {s.status === 'received' && (
        rejecting ? (
          <form className="panel" onSubmit={(e) => { e.preventDefault(); reject.mutate() }}>
            <Field label={t('Por qué se rechaza la muestra')} hint={t('Hemolizada, insuficiente, mal rotulada…')}>
              <textarea required minLength={10} maxLength={500} rows={2} value={reason} onChange={(e) => setReason(e.target.value)} />
            </Field>
            <div className="actions">
              <button type="submit" disabled={reject.isPending}>{t('Rechazar muestra')}</button>
              <button type="button" onClick={() => setRejecting(false)}>{t('Cancelar')}</button>
            </div>
            <ErrorBox error={reject.error} />
          </form>
        ) : <button type="button" className="link" onClick={() => setRejecting(true)}>{t('Rechazar muestra')}</button>
      )}

      {s.results.map((r) => (
        <article key={r.id} className="panel lab-result">
          <h2 className="flat">
            {t('Versión {n}', { n: r.version })} · {r.validated_at ? t('Validado por {a} el {d}', { a: r.validated_by ?? '', d: formatDateTime(r.validated_at) }) : t('Preliminar')}
          </h2>
          <p className="sub">{t('Reportó {a} el {d}', { a: r.entered_by, d: formatDateTime(r.entered_at) })}</p>
          {r.correction_reason && <p className="amend"><strong>{t('Corrección:')}</strong> {r.correction_reason}</p>}
          <ResultTable r={r} />
          {r.comment && <p>{r.comment}</p>}
          {r.critical_notified_to && <p><strong>{t('Crítico avisado a:')}</strong> {r.critical_notified_to}</p>}
          {r === last && pending && (
            <form onSubmit={(e) => { e.preventDefault(); validate.mutate() }}>
              {r.critical && (
                <Field label={t('A quién avisaste el valor crítico')} hint={t('Nombre y cargo del médico tratante')}>
                  <input required minLength={3} maxLength={120} value={notified} onChange={(e) => setNotified(e.target.value)} />
                </Field>
              )}
              <div className="actions"><button type="submit" className="primary" disabled={validate.isPending}>{t('Validar resultado')}</button></div>
              <ErrorBox error={validate.error} />
            </form>
          )}
        </article>
      ))}
    </>
  )
}

export function ResultTable({ r }: { r: Schemas['LabResult'] }) {
  return (
    <>
      {r.values.length > 0 && <ValuesTable r={r} />}
      {r.isolates.map((i) => (
        <div key={i.position} className="isolate">
          <p><strong>{i.organism}</strong> · {i.count}</p>
          {i.susceptibilities.length > 0 && (
            <div className="table-scroll">
              <table className="stock">
                <thead><tr><th scope="col">{t('Antibiótico')}</th><th scope="col">{t('CIM')}</th><th scope="col">{t('Interpretación')}</th></tr></thead>
                <tbody>
                  {i.susceptibilities.map((x) => (
                    <tr key={x.antibiotic}>
                      <th scope="row">{x.name}</th>
                      <td className="num">{x.mic ?? '—'}</td>
                      <td>{interpLabel(x.interpretation)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </div>
      ))}
      {r.narrative && (
        <dl className="facts">
          <dt>{t('Macroscopía')}</dt><dd className="prose">{r.narrative.macroscopic}</dd>
          <dt>{t('Microscopía')}</dt><dd className="prose">{r.narrative.microscopic}</dd>
          <dt>{t('Diagnóstico')}</dt><dd className="prose"><strong>{r.narrative.diagnosis}</strong></dd>
        </dl>
      )}
    </>
  )
}

const interpLabel = (x: string) => ({ S: t('Sensible'), I: t('Intermedio'), R: t('Resistente') })[x] ?? x

function ValuesTable({ r }: { r: Schemas['LabResult'] }) {
  return (
    <div className="table-scroll">
      <table className="stock lab-values">
        <thead><tr><th scope="col">{t('Parámetro')}</th><th scope="col">{t('Resultado')}</th><th scope="col">{t('Referencia')}</th></tr></thead>
        <tbody>
          {r.values.map((v) => (
            <tr key={v.parameter} className={v.flag === 'LL' || v.flag === 'HH' ? 'critical' : undefined}>
              <th scope="row">{v.name}</th>
              <td className="num">{formatValue(v)} <FlagTag flag={v.flag} /></td>
              <td>{v.low != null || v.high != null ? rangeText({ low: v.low, high: v.high }) : '—'}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

interface IsolateDraft { organism: string; count: string; susceptibilities: { antibiotic: string; interpretation: string; mic: string }[] }

/** Aislamientos del cultivo con su antibiograma. */
function CultureEditor({ isolates, onChange }: { isolates: IsolateDraft[]; onChange: (x: IsolateDraft[]) => void }) {
  const abx = useQuery({ queryKey: ['antibiotics'], queryFn: async () => unwrap(await api.GET('/v1/lab/antibiotics', { params: { header: siteHeader() } })) })
  const set = (i: number, x: Partial<IsolateDraft>) => onChange(isolates.map((y, j) => (j === i ? { ...y, ...x } : y)))
  return (
    <fieldset className="panel">
      <legend>{t('Microorganismos aislados')}</legend>
      {isolates.map((iso, i) => (
        <div key={i} className="isolate">
          <div className="row">
            <Field label={t('Microorganismo')}><input required minLength={3} maxLength={120} value={iso.organism} onChange={(e) => set(i, { organism: e.target.value })} /></Field>
            <Field label={t('Recuento')} hint={t('Por ejemplo, >100.000 UFC/mL')}><input required maxLength={40} value={iso.count} onChange={(e) => set(i, { count: e.target.value })} /></Field>
            <button type="button" className="link" onClick={() => onChange(isolates.filter((_, j) => j !== i))}>{t('Quitar')}</button>
          </div>
          <div className="table-scroll">
            <table className="stock">
              <thead><tr><th scope="col">{t('Antibiótico')}</th><th scope="col">{t('CIM (opcional)')}</th><th scope="col">{t('Interpretación')}</th></tr></thead>
              <tbody>
                {(abx.data ?? []).map((a) => {
                  const cur = iso.susceptibilities.find((x) => x.antibiotic === a.code)
                  const put = (x: { interpretation?: string; mic?: string }) => {
                    const next = { antibiotic: a.code, interpretation: cur?.interpretation ?? '', mic: cur?.mic ?? '', ...x }
                    set(i, { susceptibilities: [...iso.susceptibilities.filter((y) => y.antibiotic !== a.code), ...(next.interpretation ? [next] : [])] })
                  }
                  return (
                    <tr key={a.code}>
                      <th scope="row">{a.name}</th>
                      <td><input className="qty" inputMode="decimal" aria-label={t('CIM de {a}', { a: a.name })} disabled={!cur} value={cur?.mic ?? ''} onChange={(e) => put({ mic: e.target.value })} /></td>
                      <td>
                        <select aria-label={t('Interpretación de {a}', { a: a.name })} value={cur?.interpretation ?? ''} onChange={(e) => put({ interpretation: e.target.value })}>
                          <option value="">{t('No probado')}</option>
                          <option value="S">{t('Sensible')}</option>
                          <option value="I">{t('Intermedio')}</option>
                          <option value="R">{t('Resistente')}</option>
                        </select>
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        </div>
      ))}
      {isolates.length < 5 && <button type="button" onClick={() => onChange([...isolates, { organism: '', count: '', susceptibilities: [] }])}>{t('Agregar microorganismo')}</button>}
    </fieldset>
  )
}

/** La orden de la muestra como ORM^O01 para el LIS. */
function OrderHL7({ id }: { id: string }) {
  const [show, setShow] = useState(false)
  const msg = useQuery({
    queryKey: ['sample-hl7', id], enabled: show,
    queryFn: async () => {
      const r = await api.GET('/v1/samples/{id}/hl7', { params: { header: siteHeader(), path: { id } }, parseAs: 'text' })
      return unwrap(r) as string
    },
  })
  if (!show) return <button type="button" className="link" onClick={() => setShow(true)}>{t('Ver la orden en HL7 para el LIS')}</button>
  return (
    <div className="panel">
      <ErrorBox error={msg.error} />
      {msg.data && <pre className="mono hl7">{msg.data.replace(/\r/g, '\n')}</pre>}
    </div>
  )
}
