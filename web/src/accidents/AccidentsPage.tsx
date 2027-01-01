import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router'
import { api, siteHeader, unwrap } from '../api/client'
import { useAuth } from '../auth/AuthContext'
import { formatDate, t } from '../i18n'
import { Empty, ErrorBox, Loading } from '../ui/ui'
import { useFurCodes } from './api'

export const payerLabel = (p: string) => ({ soat: t('Aseguradora SOAT'), adres: t('ADRES') })[p] ?? p

/** Bandeja de accidentes y eventos de la sede: a quién se reclama y qué falta. */
export function AccidentsPage() {
  const { site } = useAuth()
  const codes = useFurCodes()
  const list = useQuery({
    queryKey: ['accidents', site],
    queryFn: async () => unwrap(await api.GET('/v1/accidents', { params: { header: siteHeader() } })),
  })
  const nature = (c: string) => codes.data?.event_nature?.find((x) => x.code === c)?.name ?? c
  return (
    <section>
      <div className="page-head">
        <h1>{t('Accidentes y eventos')}</h1>
      </div>
      <p className="lead">
        {t('Víctimas de accidentes de tránsito y eventos catastróficos atendidas en la sede, con los datos del Formulario Único de Reclamación de la ADRES.')}
      </p>
      <ErrorBox error={list.error} />
      {list.isPending ? <Loading /> : list.data?.length === 0 ? (
        <Empty>{t('No hay accidentes ni eventos registrados. Se registran desde la atención del paciente.')}</Empty>
      ) : (
        <table>
          <thead>
            <tr>
              <th scope="col">{t('Paciente')}</th>
              <th scope="col">{t('Evento')}</th>
              <th scope="col">{t('Fecha')}</th>
              <th scope="col">{t('Se reclama a')}</th>
              <th scope="col">{t('Para radicar')}</th>
            </tr>
          </thead>
          <tbody>
            {list.data?.map((r) => (
              <tr key={r.encounter_id}>
                <td>
                  <Link to={`/encounters/${r.encounter_id}/accident`}>{r.patient_name}</Link>
                  <div className="sub">{r.admission_number}</div>
                </td>
                <td>{nature(r.nature)}</td>
                <td>{formatDate(r.occurred_on)}</td>
                <td>{payerLabel(r.payer)}</td>
                <td>{r.missing === 1 ? t('Solo falta la factura') : t('Faltan {n} datos', { n: r.missing })}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </section>
  )
}
