import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { api, siteHeader, unwrap, type Schemas } from '../api/client'
import { useAuth } from '../auth/AuthContext'
import { formatDateTime, t } from '../i18n'
import { Empty, ErrorBox, Field, Loading } from '../ui/ui'

type Work = Schemas['ImagingWorkItem']
type Study = Schemas['ImagingStudy']

export const modalityLabel = (m: string) =>
  ({ CR: t('Radiografía'), CT: t('Tomografía'), US: t('Ecografía'), MR: t('Resonancia'), MG: t('Mamografía'), XA: t('Angiografía') })[m] ?? m

/**
 * Imágenes diagnósticas: el tecnólogo ve lo que hay por realizar y lo
 * registra; el médico ve los estudios sin informe y los informa.
 */
export function ImagingPage() {
  const { site, can } = useAuth()
  const tech = can('imaging.perform')
  const reader = can('clinical.write')
  const [open, setOpen] = useState<{ work?: Work; study?: string } | null>(null)
  const worklist = useQuery({
    queryKey: ['imaging-worklist', site], enabled: tech,
    queryFn: async () => unwrap(await api.GET('/v1/imaging/worklist', { params: { header: siteHeader() } })),
  })
  const reading = useQuery({
    queryKey: ['imaging-reading', site], enabled: reader,
    queryFn: async () => unwrap(await api.GET('/v1/imaging/reading-list', { params: { header: siteHeader() } })),
  })
  if (open?.work) return <PerformForm work={open.work} onDone={(s) => setOpen(s ? { study: s } : null)} />
  if (open?.study) return <StudyPage id={open.study} onClose={() => setOpen(null)} />
  return (
    <section>
      <div className="page-head"><h1>{t('Imágenes diagnósticas')}</h1></div>
      {tech && (
        <>
          <h2>{t('Por realizar')}</h2>
          <ErrorBox error={worklist.error} />
          {worklist.isPending ? <Loading /> : <WorkTable rows={worklist.data ?? []} empty={t('No hay estudios por realizar en esta sede.')}
            onOpen={(w) => setOpen({ work: w })} />}
        </>
      )}
      {reader && (
        <>
          <h2>{t('Por informar')}</h2>
          <ErrorBox error={reading.error} />
          {reading.isPending ? <Loading /> : <WorkTable rows={reading.data ?? []} empty={t('No hay estudios sin informe en esta sede.')}
            onOpen={(w) => setOpen({ study: w.study!.id })} />}
        </>
      )}
    </section>
  )
}

function WorkTable({ rows, empty, onOpen }: { rows: Work[]; empty: string; onOpen: (w: Work) => void }) {
  if (rows.length === 0) return <Empty>{empty}</Empty>
  return (
    <div className="table-scroll">
      <table className="stock">
        <thead>
          <tr>
            <th scope="col">{t('Paciente')}</th>
            <th scope="col">{t('Estudio')}</th>
            <th scope="col">{t('Indicación')}</th>
            <th scope="col">{t('Ordenó')}</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((w) => (
            <tr key={w.order_id} className={w.priority === 'urgent' ? 'low' : undefined}>
              <th scope="row">
                <button type="button" className="link" onClick={() => onOpen(w)}>{w.patient_name}</button>
                <span className="sub">{w.patient_document}</span>
              </th>
              <td>
                {w.description}
                {w.priority === 'urgent' && <span className="tag danger">{t('Urgente')}</span>}
                <span className="sub">{modalityLabel(w.modality)} · {w.body_part}{w.study ? ` · ${w.study.accession}` : ''}</span>
              </td>
              <td>{w.indication}</td>
              <td>{w.ordered_by}<span className="sub">{formatDateTime(w.ordered_at)}</span></td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

function PerformForm({ work, onDone }: { work: Work; onDone: (studyId?: string) => void }) {
  const client = useQueryClient()
  const [uid, setUid] = useState('')
  const [technique, setTechnique] = useState('')
  const [dose, setDose] = useState('')
  const save = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/orders/{id}/studies', {
      params: { header: siteHeader(), path: { id: work.order_id } },
      body: { study_uid: uid.trim() || null, technique: technique.trim() || null, dose_mgy: work.ionizing ? Number(dose.replace(',', '.')) : null },
    })),
    onSuccess: (s) => {
      void client.invalidateQueries({ queryKey: ['imaging-worklist'] })
      void client.invalidateQueries({ queryKey: ['imaging-reading'] })
      onDone(s.id)
    },
  })
  return (
    <section>
      <div className="page-head">
        <h1>{work.description}</h1>
        <div className="actions"><button type="button" onClick={() => onDone()}>{t('Volver a la lista')}</button></div>
      </div>
      <form className="panel" onSubmit={(e) => { e.preventDefault(); save.mutate() }}>
        <h2 className="flat">{work.patient_name}</h2>
        <p className="sub">{work.patient_document} · {modalityLabel(work.modality)} · {work.body_part}</p>
        <p><strong>{t('Indicación:')}</strong> {work.indication}</p>
        <div className="row">
          <Field label={t('StudyInstanceUID del PACS')} hint={t('Lo da la modalidad al enviar el estudio; dígitos separados por puntos')}>
            <input maxLength={64} inputMode="decimal" value={uid} onChange={(e) => setUid(e.target.value)} />
          </Field>
          {work.ionizing && (
            <Field label={t('Dosis (mGy)')} hint={t('Obligatoria con radiación ionizante')}>
              <input className="qty" required inputMode="decimal" value={dose} onChange={(e) => setDose(e.target.value)} />
            </Field>
          )}
        </div>
        <Field label={t('Técnica (opcional)')}>
          <textarea rows={2} maxLength={500} value={technique} onChange={(e) => setTechnique(e.target.value)} />
        </Field>
        <div className="actions"><button type="submit" className="primary" disabled={save.isPending}>{t('Registrar estudio realizado')}</button></div>
        <ErrorBox error={save.error} />
      </form>
    </section>
  )
}

export function StudyPage({ id, onClose }: { id: string; onClose: () => void }) {
  const { can } = useAuth()
  const client = useQueryClient()
  const study = useQuery({
    queryKey: ['imaging-study', id],
    queryFn: async () => unwrap(await api.GET('/v1/studies/{id}', { params: { header: siteHeader(), path: { id } } })),
  })
  const [editing, setEditing] = useState(false)
  if (study.isPending) return <Loading />
  if (study.error) return <ErrorBox error={study.error} />
  const s = study.data
  return (
    <section>
      <div className="page-head">
        <h1>{s.description}</h1>
        <div className="actions"><button type="button" onClick={onClose}>{t('Volver')}</button></div>
      </div>
      <StudyFacts s={s} />
      {can('clinical.write') && (s.reports.length === 0 || editing) && (
        <ReportForm s={s} onDone={(x) => { client.setQueryData(['imaging-study', id], x); setEditing(false); void client.invalidateQueries({ queryKey: ['imaging-reading'] }) }}
          onCancel={s.reports.length ? () => setEditing(false) : undefined} />
      )}
      {can('clinical.write') && s.reports.length > 0 && !editing && (
        <button type="button" onClick={() => setEditing(true)}>{t('Ampliar o corregir el informe')}</button>
      )}
      <Reports s={s} />
    </section>
  )
}

export function StudyFacts({ s }: { s: Study }) {
  return (
    <div className="panel rx-head">
      <div>
        <h2 className="flat">{s.patient_name}</h2>
        <p className="sub">{s.patient_document} · {t('ordenó {a}', { a: s.ordered_by })}</p>
      </div>
      <dl className="rx-facts">
        <div><dt>{t('Modalidad')}</dt><dd>{modalityLabel(s.modality)} · {s.body_part}</dd></div>
        <div><dt>{t('Accesión')}</dt><dd>{s.accession}</dd></div>
        <div><dt>{t('Realizado')}</dt><dd>{formatDateTime(s.performed_at)} · {s.performed_by}</dd></div>
        {s.dose_mgy != null && <div><dt>{t('Dosis')}</dt><dd>{s.dose_mgy.toLocaleString('es-CO')} mGy</dd></div>}
      </dl>
      <p><strong>{t('Indicación:')}</strong> {s.indication}</p>
      {s.technique && <p><strong>{t('Técnica:')}</strong> {s.technique}</p>}
      {s.viewer_url ? (
        <p><a className="button" href={s.viewer_url} target="_blank" rel="noopener noreferrer">{t('Abrir las imágenes en el visor')}</a></p>
      ) : (
        <p className="sub">{s.study_uid ? t('El visor del PACS no está configurado en este servidor.') : t('El estudio no tiene identificador del PACS.')}</p>
      )}
    </div>
  )
}

export function Reports({ s }: { s: Study }) {
  if (s.reports.length === 0) return <p className="sub">{t('Sin informe todavía.')}</p>
  return (
    <>
      {s.reports.map((r, i) => (
        <article key={r.id} className={i === 0 ? 'panel lab-result' : 'panel lab-result superseded'}>
          <h3 className="flat">{i === 0 ? t('Informe') : t('Versión anterior {n}', { n: r.version })}</h3>
          <p className="sub">{t('Firmó {a} el {d}', { a: r.author_name, d: formatDateTime(r.signed_at) })}</p>
          {r.reason && <p className="amend"><strong>{t('Por qué cambia:')}</strong> {r.reason}</p>}
          <dl className="epicrisis-sections">
            <div><dt>{t('Hallazgos')}</dt><dd>{r.findings}</dd></div>
            <div><dt>{t('Impresión diagnóstica')}</dt><dd>{r.impression}</dd></div>
          </dl>
        </article>
      ))}
    </>
  )
}

function ReportForm({ s, onDone, onCancel }: { s: Study; onDone: (s: Study) => void; onCancel?: () => void }) {
  const last = s.reports[0]
  const [findings, setFindings] = useState(last?.findings ?? '')
  const [impression, setImpression] = useState(last?.impression ?? '')
  const [reason, setReason] = useState('')
  const save = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/studies/{id}/reports', {
      params: { header: siteHeader(), path: { id: s.id } }, body: { findings, impression, reason: last ? reason : null } })),
    onSuccess: onDone,
  })
  return (
    <form className="panel" onSubmit={(e) => { e.preventDefault(); save.mutate() }}>
      <h2 className="flat">{last ? t('Ampliar o corregir el informe') : t('Informe')}</h2>
      <Field label={t('Hallazgos')}><textarea required minLength={10} maxLength={8000} rows={6} value={findings} onChange={(e) => setFindings(e.target.value)} /></Field>
      <Field label={t('Impresión diagnóstica')}><textarea required minLength={3} maxLength={2000} rows={2} value={impression} onChange={(e) => setImpression(e.target.value)} /></Field>
      {last && (
        <Field label={t('Por qué cambia')}><textarea required minLength={10} maxLength={500} rows={2} value={reason} onChange={(e) => setReason(e.target.value)} /></Field>
      )}
      <p className="sub">{t('Al firmar, el informe no se puede cambiar: se amplía o corrige con una versión nueva.')}</p>
      <div className="actions">
        <button type="submit" className="primary" disabled={save.isPending}>{t('Firmar informe')}</button>
        {onCancel && <button type="button" onClick={onCancel}>{t('Cancelar')}</button>}
      </div>
      <ErrorBox error={save.error} />
    </form>
  )
}
