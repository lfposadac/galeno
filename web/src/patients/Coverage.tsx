import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { api, siteHeader, unwrap } from '../api/client'
import { useAuth } from '../auth/AuthContext'
import { formatDate, t } from '../i18n'
import { ErrorBox, Field } from '../ui/ui'

const today = () => new Date().toLocaleDateString('en-CA')

// Nombres de la tabla RIPSTipoUsuarioVersion2, con su traducción.
const userTypeNames: Record<string, () => string> = {
  '01': () => t('Contributivo cotizante'),
  '02': () => t('Contributivo beneficiario'),
  '03': () => t('Contributivo adicional'),
  '04': () => t('Subsidiado'),
  '05': () => t('No afiliado'),
  '06': () => t('Especial o excepción cotizante'),
  '07': () => t('Especial o excepción beneficiario'),
  '08': () => t('Personas privadas de la libertad a cargo del Fondo Nacional de Salud'),
  '09': () => t('Tomador / amparado ARL'),
  '10': () => t('Tomador / amparado SOAT'),
  '11': () => t('Tomador / amparado planes voluntarios de salud'),
  '12': () => t('Particular'),
  '13': () => t('Especial o excepción no cotizante Ley 352 de 1997'),
}
const userTypeName = (code: string, name: string) => userTypeNames[code]?.() ?? name

// Aseguramiento del paciente: con quién está afiliado y desde cuándo. Un
// traslado se registra como una afiliación nueva; la anterior se cierra sola.
export function Coverage({ patientId }: { patientId: string }) {
  const { can, site } = useAuth()
  const client = useQueryClient()
  const params = { header: siteHeader() }
  const key = ['patient', site, patientId, 'affiliations']

  const affiliations = useQuery({
    queryKey: key,
    queryFn: async () => unwrap(await api.GET('/v1/patients/{id}/affiliations', { params: { ...params, path: { id: patientId } } })),
  })
  const [adding, setAdding] = useState(false)

  const current = affiliations.data?.find((a) => a.valid_to === null)
  return (
    <>
      <div className="section-head">
        <h2>{t('Aseguramiento')}</h2>
        {can('patients.register') && !adding && (
          <button type="button" onClick={() => setAdding(true)}>
            {current ? t('Registrar traslado') : t('Registrar afiliación')}
          </button>
        )}
      </div>
      <ErrorBox error={affiliations.error} />
      {adding && (
        <AffiliationForm patientId={patientId} onDone={() => { setAdding(false); void client.invalidateQueries({ queryKey: key }) }}
          onCancel={() => setAdding(false)} />
      )}
      {affiliations.data && affiliations.data.length === 0 ? (
        <p className="hint">{t('Sin afiliación registrada. Para facturar se necesita el pagador o registrarlo como particular.')}</p>
      ) : (
        <table>
          <thead>
            <tr>
              <th scope="col">{t('Pagador')}</th>
              <th scope="col">{t('Tipo de usuario')}</th>
              <th scope="col">{t('Desde')}</th>
              <th scope="col">{t('Hasta')}</th>
            </tr>
          </thead>
          <tbody>
            {affiliations.data?.map((a) => (
              <tr key={a.id}>
                <td>{a.payer ? `${a.payer.name} (${a.payer.code})` : t('Sin pagador')}</td>
                <td>{a.user_type} · {userTypeName(a.user_type, a.user_type_name)}</td>
                <td>{formatDate(a.valid_from)}</td>
                <td>{a.valid_to ? formatDate(a.valid_to) : t('Vigente')}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </>
  )
}

function AffiliationForm({ patientId, onDone, onCancel }: { patientId: string; onDone: () => void; onCancel: () => void }) {
  const { site } = useAuth()
  const params = { header: siteHeader() }
  const userTypes = useQuery({
    queryKey: ['user-types', site],
    queryFn: async () => unwrap(await api.GET('/v1/reference/user-types', { params })),
    staleTime: Infinity,
  })
  const payers = useQuery({
    queryKey: ['payers', site],
    queryFn: async () => unwrap(await api.GET('/v1/payers', { params })),
  })
  const [userType, setUserType] = useState('01')
  const [payerId, setPayerId] = useState('')
  const [from, setFrom] = useState(today)
  const needsPayer = userTypes.data?.find((u) => u.code === userType)?.needs_payer ?? true

  const save = useMutation({
    mutationFn: async () =>
      unwrap(await api.POST('/v1/patients/{id}/affiliations', {
        params: { ...params, path: { id: patientId } },
        body: { user_type: userType, valid_from: from, payer_id: needsPayer ? payerId : null },
      })),
    onSuccess: onDone,
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    save.mutate()
  }

  return (
    <form className="panel" onSubmit={submit} aria-label={t('Registrar afiliación')}>
      <div className="row">
        <Field label={t('Tipo de usuario')} hint={t('Tabla RIPSTipoUsuarioVersion2')}>
          <select value={userType} onChange={(e) => setUserType(e.target.value)}>
            {userTypes.data?.map((u) => (
              <option key={u.code} value={u.code}>{u.code} · {userTypeName(u.code, u.name)}</option>
            ))}
          </select>
        </Field>
        <Field label={t('Pagador')} hint={needsPayer ? undefined : t('Particular y no afiliado van sin pagador')}>
          <select required={needsPayer} disabled={!needsPayer} value={needsPayer ? payerId : ''} onChange={(e) => setPayerId(e.target.value)}>
            <option value="">{needsPayer ? t('Elige el pagador') : t('Sin pagador')}</option>
            {payers.data?.filter((p) => p.active).map((p) => (
              <option key={p.id} value={p.id}>{p.name} ({p.code})</option>
            ))}
          </select>
        </Field>
        <Field label={t('Vigente desde')} hint={t('Si hay una afiliación anterior, termina el día antes')}>
          <input type="date" required value={from} onChange={(e) => setFrom(e.target.value)} />
        </Field>
      </div>
      <ErrorBox error={save.error ?? payers.error ?? userTypes.error} />
      <div className="actions">
        <button type="submit" className="primary" disabled={save.isPending}>{t('Guardar afiliación')}</button>
        <button type="button" className="link" onClick={onCancel}>{t('Cancelar')}</button>
      </div>
    </form>
  )
}
