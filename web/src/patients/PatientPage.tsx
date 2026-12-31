import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Link, useParams } from 'react-router'
import { api, siteHeader, unwrap, type Schemas } from '../api/client'
import { useAuth } from '../auth/AuthContext'
import { formatDate, formatDateTime, t } from '../i18n'
import { PatientBanner } from '../ui/PatientBanner'
import { ErrorBox, Loading } from '../ui/ui'
import { purposes } from './api'
import { OpenEncounter } from '../encounters/OpenEncounter'
import { PatientAppointments } from '../scheduling/PatientAppointments'
import { Coverage } from './Coverage'
import { PatientForm } from './PatientForm'
import { PhotoControls } from './PatientPhoto'

const purposeLabel = (p: (typeof purposes)[number]) =>
  ({
    care: t('Atención en salud'),
    interoperability: t('Intercambio con otros prestadores (IHCE)'),
    contact: t('Contacto y recordatorios'),
    research: t('Investigación'),
    photo: t('Foto para identificarlo (opcional)'),
  })[p]

export function PatientPage() {
  const { id = '' } = useParams()
  const { can, site } = useAuth()
  const client = useQueryClient()
  const [editing, setEditing] = useState(false)
  const path = { header: siteHeader(), path: { id } }

  const patient = useQuery({
    queryKey: ['patient', site, id],
    queryFn: async () => unwrap(await api.GET('/v1/patients/{id}', { params: path })),
  })
  const consents = useQuery({
    queryKey: ['patient', site, id, 'consents'],
    queryFn: async () => unwrap(await api.GET('/v1/patients/{id}/consents', { params: path })),
  })
  const update = useMutation({
    mutationFn: async (body: Schemas['PatientInput']) => unwrap(await api.PUT('/v1/patients/{id}', { params: path, body })),
    onSuccess: (p) => {
      client.setQueryData(['patient', site, id], p)
      void client.invalidateQueries({ queryKey: ['patients'] })
      setEditing(false)
    },
  })
  const consent = useMutation({
    mutationFn: async (body: { purpose: (typeof purposes)[number]; granted: boolean }) =>
      unwrap(await api.POST('/v1/patients/{id}/consents', { params: path, body })),
    onSuccess: (_, v) => {
      void client.invalidateQueries({ queryKey: ['patient', site, id, 'consents'] })
      // Revocar la autorización de la foto la borra en el servidor.
      if (v.purpose === 'photo' && !v.granted) {
        void client.invalidateQueries({ queryKey: ['patient', site, id] })
        void client.invalidateQueries({ queryKey: ['photo', site, id] })
      }
    },
  })

  if (patient.isPending) return <Loading />
  if (patient.error) return <ErrorBox error={patient.error} />
  const p = patient.data
  const fullName = [p.first_name, p.middle_name, p.first_surname, p.second_surname].filter(Boolean).join(' ')
  const decision = (purpose: string) => consents.data?.find((c) => c.purpose === purpose)

  return (
    <section>
      <PatientBanner name={fullName} documentType={p.document_type} documentNumber={p.document_number} birthDate={p.birth_date} sex={p.sex}
        patientId={id} hasPhoto={p.has_photo} />
      <div className="actionbar">
        {can('patients.register') ? (
          <PhotoControls patientId={id} hasPhoto={p.has_photo} allowed={decision('photo')?.granted === true} />
        ) : (
          <span />
        )}
        <div className="actions">
          {can('clinical.read') && <Link className="button" to={`/patients/${id}/record`}>{t('Historia clínica')}</Link>}
          {can('patients.register') && !editing && <button type="button" onClick={() => setEditing(true)}>{t('Editar datos')}</button>}
        </div>
      </div>
      {editing ? (
        <>
          <PatientForm initial={p} submitLabel={t('Guardar cambios')} pending={update.isPending} error={update.error}
            onSubmit={(v) => update.mutate(v)} />
          <button type="button" className="link" onClick={() => setEditing(false)}>
            {t('Cancelar')}
          </button>
        </>
      ) : (
        <dl className="facts">
          <dt>{t('Documento')}</dt>
          <dd>{p.document_type} {p.document_number}</dd>
          <dt>{t('Nacimiento')}</dt>
          <dd>{formatDate(p.birth_date)}</dd>
          <dt>{t('Sexo')}</dt>
          <dd>{p.sex}</dd>
          <dt>{t('Residencia')}</dt>
          <dd>{p.country_code}{p.municipality_code ? ` · ${p.municipality_code}` : ''}</dd>
          <dt>{t('Contacto')}</dt>
          <dd>{[p.address, p.phone, p.email].filter(Boolean).join(' · ') || '—'}</dd>
          <dt>{t('Última actualización')}</dt>
          <dd>{formatDateTime(p.updated_at)}</dd>
        </dl>
      )}

      {can('admissions.manage') && !editing && <OpenEncounter patientId={id} />}

      <Coverage patientId={id} />

      <PatientAppointments patientId={id} />

      <h2>{t('Autorizaciones de tratamiento de datos')}</h2>
      <p className="hint">{t('Ley 1581 de 2012: cada decisión queda registrada con su fecha; revocar no borra el historial.')}</p>
      <ErrorBox error={consents.error ?? consent.error} />
      <table>
        <thead>
          <tr>
            <th scope="col">{t('Finalidad')}</th>
            <th scope="col">{t('Estado')}</th>
            <th scope="col">{t('Registrada')}</th>
            {can('patients.register') && <th scope="col"><span className="sr-only">{t('Acción')}</span></th>}
          </tr>
        </thead>
        <tbody>
          {purposes.map((purpose) => {
            const d = decision(purpose)
            return (
              <tr key={purpose}>
                <td>{purposeLabel(purpose)}</td>
                <td>{d ? (d.granted ? t('Autorizada') : t('No autorizada')) : t('Sin registrar')}</td>
                <td>{d ? formatDateTime(d.recorded_at) : '—'}</td>
                {can('patients.register') && (
                  <td>
                    <button type="button" disabled={consent.isPending}
                      onClick={() => consent.mutate({ purpose, granted: !(d?.granted ?? false) })}>
                      {d?.granted ? t('Revocar') : t('Autorizar')}
                    </button>
                  </td>
                )}
              </tr>
            )
          })}
        </tbody>
      </table>
    </section>
  )
}
