import { useQuery } from '@tanstack/react-query'
import { api, siteHeader, unwrap } from '../api/client'
import { formatDateTime, t } from '../i18n'
import { ErrorBox, Loading } from '../ui/ui'
import { ResultTable } from './LabPage'

/** Resultados validados del paciente, en la atención (relación de cuidado). */
export function LabResultsPanel({ patientId }: { patientId: string }) {
  const results = useQuery({
    queryKey: ['lab-results', patientId],
    queryFn: async () => unwrap(await api.GET('/v1/patients/{id}/lab-results', { params: { header: siteHeader(), path: { id: patientId } } })),
  })
  return (
    <section className="lab-panel">
      <h2>{t('Resultados de laboratorio')}</h2>
      <ErrorBox error={results.error} />
      {results.isPending ? <Loading /> : (results.data ?? []).length === 0 ? <p className="sub">{t('Sin resultados validados.')}</p> : (
        results.data!.map((x) => (
          <article key={x.sample_id} className="panel lab-result">
            <h3 className="flat">{x.description}</h3>
            <p className="sub">
              {x.accession} · {t('tomada el {d}', { d: formatDateTime(x.collected_at) })} · {t('validó {a} el {d}', { a: x.result.validated_by ?? '', d: formatDateTime(x.result.validated_at!) })}
              {x.result.version > 1 && ` · ${t('versión {n}', { n: x.result.version })}`}
            </p>
            {x.result.correction_reason && <p className="amend"><strong>{t('Corrección:')}</strong> {x.result.correction_reason}</p>}
            <ResultTable r={x.result} />
            {x.result.comment && <p>{x.result.comment}</p>}
          </article>
        ))
      )}
    </section>
  )
}
