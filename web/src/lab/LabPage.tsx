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
        correction_reason: last ? reason : null },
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
          <div className="table-scroll">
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
          </div>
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
