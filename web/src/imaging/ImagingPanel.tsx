import { useQuery } from '@tanstack/react-query'
import { api, siteHeader, unwrap } from '../api/client'
import { formatDateTime, t } from '../i18n'
import { ErrorBox, Loading } from '../ui/ui'
import { modalityLabel } from './ImagingPage'

/** Estudios de imágenes del paciente en la sede, con su último informe. */
export function ImagingPanel({ patientId }: { patientId: string }) {
  const studies = useQuery({
    queryKey: ['imaging-patient', patientId],
    queryFn: async () => unwrap(await api.GET('/v1/patients/{id}/imaging', { params: { header: siteHeader(), path: { id: patientId } } })),
  })
  return (
    <section className="lab-panel">
      <h2>{t('Imágenes diagnósticas')}</h2>
      <ErrorBox error={studies.error} />
      {studies.isPending ? <Loading /> : (studies.data ?? []).length === 0 ? <p className="sub">{t('Sin estudios realizados.')}</p> : (
        studies.data!.map((s) => {
          const r = s.reports[0]
          return (
            <article key={s.id} className="panel lab-result">
              <h3 className="flat">{s.description}</h3>
              <p className="sub">{modalityLabel(s.modality)} · {s.accession} · {t('realizado el {d}', { d: formatDateTime(s.performed_at) })}</p>
              {r ? (
                <>
                  <p><strong>{t('Impresión diagnóstica')}:</strong> {r.impression}</p>
                  <details>
                    <summary>{t('Hallazgos')}</summary>
                    <p>{r.findings}</p>
                  </details>
                  <p className="sub">{t('Firmó {a} el {d}', { a: r.author_name, d: formatDateTime(r.signed_at) })}{r.version > 1 && ` · ${t('versión {n}', { n: r.version })}`}</p>
                </>
              ) : <p className="sub">{t('Pendiente de informe.')}</p>}
              {s.viewer_url && <a href={s.viewer_url} target="_blank" rel="noopener noreferrer">{t('Abrir las imágenes en el visor')}</a>}
            </article>
          )
        })
      )}
    </section>
  )
}
