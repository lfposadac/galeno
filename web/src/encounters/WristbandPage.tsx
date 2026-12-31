import { Link, useParams } from 'react-router'
import { formatDate, t } from '../i18n'
import { scopeLabel } from '../records/sections'
import { Barcode } from '../ui/Barcode'
import { ageOn } from '../ui/PatientBanner'
import { ErrorBox, Loading } from '../ui/ui'
import { useEncounter } from './api'

/**
 * Manilla de identificación. Lleva dos identificadores del paciente (nombre y
 * documento, más la fecha de nacimiento) como pide la buena práctica de
 * identificación correcta, y el número de ingreso en código de barras: es lo
 * que se escanea al dar un medicamento o tomar una muestra. El documento no va
 * en el código para que leerlo no revele la identidad fuera de la clínica.
 */
export function WristbandPage() {
  const { id = '' } = useParams()
  const encounter = useEncounter(id)
  if (encounter.isPending) return <Loading />
  if (encounter.error) return <ErrorBox error={encounter.error} />
  const e = encounter.data
  return (
    <section>
      <div className="page-head no-print">
        <h1>{t('Manilla de identificación')}</h1>
        <div className="actions">
          <Link className="button" to={`/encounters/${id}`}>{t('Volver a la atención')}</Link>
          <button type="button" className="primary" onClick={() => window.print()}>
            {t('Imprimir manilla')}
          </button>
        </div>
      </div>
      <p className="hint no-print">{t('Se imprime en una banda de 25 mm de alto. Verifica el nombre y el documento con el paciente antes de ponerla.')}</p>
      <div className="wristband-sheet">
        <div className="wristband" aria-label={t('Manilla de identificación')}>
          <div className="wb-who">
            <strong className="wb-name">{e.patient.full_name}</strong>
            <span>
              {e.patient.document_type} {e.patient.document_number} · {formatDate(e.patient.birth_date)} ·{' '}
              {t('{n} años', { n: ageOn(e.patient.birth_date) })} · {e.patient.sex}
            </span>
            <span className="wb-where">
              {e.service} · {scopeLabel(e.scope)} · {formatDate(e.opened_at)}
            </span>
          </div>
          <div className="wb-code">
            <Barcode value={e.admission_number} height={44} module={1.5} />
            <span>{e.admission_number}</span>
          </div>
        </div>
      </div>
    </section>
  )
}
