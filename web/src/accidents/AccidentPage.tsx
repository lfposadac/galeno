import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent, type ReactNode } from 'react'
import { Link, useParams } from 'react-router'
import { api, siteHeader, unwrap } from '../api/client'
import { useAuth } from '../auth/AuthContext'
import { useEncounter } from '../encounters/api'
import { formatDateTime, t } from '../i18n'
import { PatientBanner } from '../ui/PatientBanner'
import { ErrorBox, Field, Loading } from '../ui/ui'
import { payerLabel } from './AccidentsPage'
import { useFurCodes, type Accident, type AccidentInput, type Person } from './api'

type Codes = Record<string, { code: string; name: string }[]>

const today = () => new Date().toLocaleDateString('en-CA', { timeZone: 'America/Bogota' })
const opt = (v: string) => (v.trim() === '' ? null : v.trim())

function Select({ value, onChange, list, required, empty }: { value: string; onChange: (v: string) => void; list?: { code: string; name: string }[]; required?: boolean; empty?: string }) {
  return (
    <select required={required} value={value} onChange={(e) => onChange(e.target.value)}>
      <option value="">{empty ?? t('Elige…')}</option>
      {list?.map((c) => <option key={c.code} value={c.code}>{c.code} · {c.name}</option>)}
    </select>
  )
}

function Section({ title, children, hint }: { title: string; children: ReactNode; hint?: string }) {
  return (
    <fieldset className="fur-section">
      <legend>{title}</legend>
      {hint && <p className="hint">{hint}</p>}
      {children}
    </fieldset>
  )
}

const blankPerson = (): Person => ({ document_type: 'CC', document_number: '', first_name: '', first_surname: '' })

function PersonFields({ value, onChange, docs }: { value: Person; onChange: (p: Person) => void; docs: string[] }) {
  const set = (k: keyof Person, v: string) => onChange({ ...value, [k]: k === 'document_type' || k === 'document_number' || k === 'first_name' ? v : opt(v) })
  return (
    <div className="fur-grid">
      <Field label={t('Tipo de documento')}>
        <select value={value.document_type} onChange={(e) => set('document_type', e.target.value)}>
          {docs.map((d) => <option key={d} value={d}>{d}</option>)}
        </select>
      </Field>
      <Field label={t('Número de documento')}><input required maxLength={20} value={value.document_number} onChange={(e) => set('document_number', e.target.value)} /></Field>
      <Field label={value.document_type === 'NI' ? t('Razón social') : t('Primer nombre')}>
        <input required maxLength={30} value={value.first_name} onChange={(e) => set('first_name', e.target.value)} />
      </Field>
      {value.document_type !== 'NI' && (
        <>
          <Field label={t('Segundo nombre')}><input maxLength={30} value={value.middle_name ?? ''} onChange={(e) => set('middle_name', e.target.value)} /></Field>
          <Field label={t('Primer apellido')}><input required maxLength={30} value={value.first_surname ?? ''} onChange={(e) => set('first_surname', e.target.value)} /></Field>
          <Field label={t('Segundo apellido')}><input maxLength={30} value={value.second_surname ?? ''} onChange={(e) => set('second_surname', e.target.value)} /></Field>
          <Field label={t('Dirección de residencia')}><input maxLength={100} value={value.address ?? ''} onChange={(e) => set('address', e.target.value)} /></Field>
          <Field label={t('Teléfono')} hint={t('10 dígitos')}><input inputMode="numeric" value={value.phone ?? ''} onChange={(e) => set('phone', e.target.value)} /></Field>
          <Field label={t('Municipio (DIVIPOLA)')}><input inputMode="numeric" maxLength={5} value={value.municipality_code ?? ''} onChange={(e) => set('municipality_code', e.target.value)} /></Field>
        </>
      )}
    </div>
  )
}

/**
 * Datos del accidente de tránsito o evento catastrófico de una atención, con
 * las secciones del Formulario Único de Reclamación (Circular ADRES 3 de 2026).
 */
export function AccidentPage() {
  const { id = '' } = useParams()
  const { site } = useAuth()
  const encounter = useEncounter(id)
  const codes = useFurCodes()
  const current = useQuery({
    queryKey: ['accident', site, id],
    retry: false,
    queryFn: async () => {
      const r = await api.GET('/v1/encounters/{id}/accident', { params: { header: siteHeader(), path: { id } } })
      return r.response.status === 404 ? null : unwrap(r)
    },
  })
  if (encounter.isPending || codes.isPending || current.isPending) return <Loading />
  const error = encounter.error ?? codes.error ?? current.error
  if (error || !encounter.data || !codes.data) return <ErrorBox error={error} />
  const e = encounter.data
  return (
    <section>
      <PatientBanner name={e.patient.full_name} documentType={e.patient.document_type} documentNumber={e.patient.document_number}
        birthDate={e.patient.birth_date} sex={e.patient.sex} patientId={e.patient_id} hasPhoto={e.patient.has_photo}>
        <span className="admission">{t('Ingreso {n}', { n: e.admission_number })}</span>
      </PatientBanner>
      <div className="page-head">
        <h1>{t('Accidente o evento')}</h1>
        <div className="actions">
          <Link className="button" to={`/encounters/${id}`}>{t('Volver a la atención')}</Link>
          <Link className="button" to="/accidents">{t('Accidentes y eventos')}</Link>
        </div>
      </div>
      <AccidentForm key={current.data?.updated_at ?? 'new'} encounterId={id} codes={codes.data} saved={current.data ?? null} />
    </section>
  )
}

function AccidentForm({ encounterId, codes, saved }: { encounterId: string; codes: Codes; saved: Accident | null }) {
  const client = useQueryClient()
  const { site } = useAuth()
  const [v, setV] = useState<AccidentInput>(() => saved ?? {
    nature: '01', occurred_on: today(), zone: '02', municipality_code: '', address: '', description: '', care_type: '1',
    insured: true, osteosynthesis: false,
  })
  const set = <K extends keyof AccidentInput>(k: K, val: AccidentInput[K]) => setV((x) => ({ ...x, [k]: val }))
  const accident = v.nature === '01'
  const status = v.insurance_status ?? ''
  const policy = !!v.insured || status === '4' || status === '6'
  const remission = ['3', '7', '8'].includes(v.care_type)
  const transport = ['2', '6', '8'].includes(v.care_type)
  const ownerRelevant = accident && (['2', '4', '6', '8'].includes(status) || !!v.owner)
  const driverRelevant = accident && (['2', '4', '6', '7', '8'].includes(status) || !!v.driver)

  const save = useMutation({
    mutationFn: async () => {
      const body: AccidentInput = {
        ...v,
        other_description: v.nature === '17' ? opt(v.other_description ?? '') : null,
        victim_condition: accident ? v.victim_condition ?? null : null,
        insured: accident ? !!v.insured : false,
        insurance_status: accident && !v.insured ? v.insurance_status ?? null : null,
        plate: accident ? opt(v.plate ?? '') : null,
        vehicle_type: accident ? opt(v.vehicle_type ?? '') : null,
        insurer_code: accident && policy ? opt(v.insurer_code ?? '') : null,
        policy_number: accident && policy ? opt(v.policy_number ?? '') : null,
        policy_from: accident && policy ? opt(v.policy_from ?? '') : null,
        policy_to: accident && policy ? opt(v.policy_to ?? '') : null,
        siras_number: accident ? opt(v.siras_number ?? '') : null,
        tope_exhausted: accident && status === '6' ? v.tope_exhausted ?? false : null,
        owner: ownerRelevant ? v.owner ?? null : null,
        driver: driverRelevant ? v.driver ?? null : null,
        remission: remission ? v.remission ?? null : null,
        transport: transport ? v.transport ?? null : null,
      }
      return unwrap(await api.PUT('/v1/encounters/{id}/accident', { params: { header: siteHeader(), path: { id: encounterId } }, body }))
    },
    onSuccess: (out) => {
      client.setQueryData(['accident', site, encounterId], out)
      void client.invalidateQueries({ queryKey: ['accidents'] })
    },
  })
  const result = save.data ?? saved
  const submit = (ev: FormEvent) => {
    ev.preventDefault()
    save.mutate()
  }
  const descLen = v.description.length

  return (
    <div className="fur">
      <form className="fur-form" onSubmit={submit} aria-label={t('Datos del accidente o evento')}>
        <Section title={t('Evento')}>
          <div className="fur-grid">
            <Field label={t('Naturaleza del evento')}>
              <Select required value={v.nature} list={codes.event_nature} onChange={(x) => set('nature', x)} />
            </Field>
            {v.nature === '17' && (
              <Field label={t('Otro evento')} hint={t('Con el número del acto administrativo que lo declaró')}>
                <input required minLength={3} maxLength={40} value={v.other_description ?? ''} onChange={(e) => set('other_description', e.target.value)} />
              </Field>
            )}
            <Field label={t('Fecha del evento')}>
              <input type="date" required max={today()} value={v.occurred_on} onChange={(e) => set('occurred_on', e.target.value)} />
            </Field>
            <Field label={t('Zona')}>
              <select value={v.zone} onChange={(e) => set('zone', e.target.value as '01')}>
                <option value="02">{t('Urbana')}</option>
                <option value="01">{t('Rural')}</option>
              </select>
            </Field>
            <Field label={t('Municipio (DIVIPOLA)')}>
              <input required inputMode="numeric" pattern="[0-9]{5}" maxLength={5} value={v.municipality_code} onChange={(e) => set('municipality_code', e.target.value)} />
            </Field>
            <Field label={t('Dirección donde ocurrió')}>
              <input required minLength={3} maxLength={100} value={v.address} onChange={(e) => set('address', e.target.value)} />
            </Field>
          </div>
          <Field label={t('Qué pasó')} hint={t('{n} de 100 a 1000 caracteres, sin comas', { n: descLen })}>
            <textarea required rows={4} minLength={100} maxLength={1000} value={v.description}
              onChange={(e) => set('description', e.target.value.replace(/,/g, ''))} />
          </Field>
        </Section>

        {accident && (
          <Section title={t('Vehículo y seguro')}>
            <div className="fur-grid">
              <Field label={t('La víctima era')}>
                <Select required value={v.victim_condition ?? ''} list={codes.victim_condition} onChange={(x) => set('victim_condition', x || null)} />
              </Field>
              <Field label={t('¿El vehículo tiene SOAT vigente?')}>
                <select value={v.insured ? 'yes' : 'no'} onChange={(e) => setV((x) => ({ ...x, insured: e.target.value === 'yes', insurance_status: e.target.value === 'yes' ? null : x.insurance_status ?? '2' }))}>
                  <option value="yes">{t('Sí: se reclama a la aseguradora')}</option>
                  <option value="no">{t('No: se reclama a la ADRES')}</option>
                </select>
              </Field>
              {!v.insured && (
                <Field label={t('Estado de aseguramiento')}>
                  <Select required value={status} list={codes.insurance_status} onChange={(x) => set('insurance_status', x || null)} />
                </Field>
              )}
              {status !== '3' && (
                <>
                  <Field label={t('Placa')}><input maxLength={12} value={v.plate ?? ''} onChange={(e) => set('plate', e.target.value)} /></Field>
                  <Field label={t('Tipo de vehículo')}>
                    <Select value={v.vehicle_type ?? ''} list={codes.vehicle_type} onChange={(x) => set('vehicle_type', x || null)} />
                  </Field>
                </>
              )}
              {policy && (
                <>
                  <Field label={t('Código de la aseguradora')}><input maxLength={6} value={v.insurer_code ?? ''} onChange={(e) => set('insurer_code', e.target.value)} /></Field>
                  <Field label={t('Número de póliza SOAT')}><input maxLength={20} value={v.policy_number ?? ''} onChange={(e) => set('policy_number', e.target.value)} /></Field>
                  <Field label={t('Vigente desde')}><input type="date" value={v.policy_from ?? ''} onChange={(e) => set('policy_from', e.target.value)} /></Field>
                  <Field label={t('Vigente hasta')}><input type="date" value={v.policy_to ?? ''} onChange={(e) => set('policy_to', e.target.value)} /></Field>
                </>
              )}
              <Field label={t('Radicado SIRAS')}><input maxLength={20} value={v.siras_number ?? ''} onChange={(e) => set('siras_number', e.target.value)} /></Field>
            </div>
            {status === '6' && (
              <label className="check">
                <input type="checkbox" checked={!!v.tope_exhausted} onChange={(e) => set('tope_exhausted', e.target.checked)} />
                {t('Se cobra por agotamiento del tope de la aseguradora (adjunta su certificado)')}
              </label>
            )}
          </Section>
        )}

        {accident && (
          <Section title={t('Propietario del vehículo')} hint={ownerRelevant ? undefined : t('Solo se pide con vehículo no asegurado, póliza falsa, tarifa diferencial o sin placa.')}>
            {v.owner ? (
              <>
                <PersonFields value={v.owner} onChange={(p) => set('owner', p)} docs={['CC', 'CE', 'CD', 'PA', 'PE', 'DE', 'PT', 'NI']} />
                <button type="button" className="link" onClick={() => set('owner', null)}>{t('Quitar')}</button>
              </>
            ) : (
              <button type="button" onClick={() => set('owner', blankPerson())}>{t('Agregar propietario')}</button>
            )}
          </Section>
        )}

        {accident && (
          <Section title={t('Conductor')} hint={driverRelevant ? undefined : t('Solo se pide si el vehículo no tiene SOAT vigente y no es fantasma.')}>
            {v.driver ? (
              <>
                <PersonFields value={v.driver} onChange={(p) => set('driver', p)} docs={['CC', 'TI', 'CE', 'CD', 'PA', 'PE', 'DE', 'PT', 'SC', 'AS', 'MS']} />
                <button type="button" className="link" onClick={() => set('driver', null)}>{t('Quitar')}</button>
              </>
            ) : (
              <button type="button" onClick={() => set('driver', blankPerson())}>{t('Agregar conductor')}</button>
            )}
          </Section>
        )}

        <Section title={t('Atención de la víctima')}>
          <div className="fur-grid">
            <Field label={t('Tipo de atención')}>
              <Select required value={v.care_type} list={codes.care_type} onChange={(x) => setV((cur) => ({
                ...cur, care_type: x,
                remission: ['3', '7', '8'].includes(x) ? cur.remission ?? { ambulance_plate: '', service_type: '1', referring_provider: '', receiving_provider: '',
                  receiving_professional_document_type: 'CC', receiving_professional_document_number: '', accepted_at: new Date().toISOString() } : null,
                transport: ['2', '6', '8'].includes(x) ? cur.transport ?? { service_type: '1', ambulance_plate: '', receiving_provider: '', pickup_address: cur.address,
                  destination_address: '' } : null,
              }))} />
            </Field>
          </div>
          <label className="check">
            <input type="checkbox" checked={!!v.osteosynthesis} onChange={(e) => set('osteosynthesis', e.target.checked)} />
            {t('Se usó material de osteosíntesis (adjunta su factura)')}
          </label>
        </Section>

        {transport && v.transport && (
          <Section title={t('Transporte primario')}>
            <div className="fur-grid">
              <Field label={t('Ambulancia')}>
                <Select required value={v.transport.service_type} list={codes.ambulance_service} onChange={(x) => set('transport', { ...v.transport!, service_type: x as '1' })} />
              </Field>
              <Field label={t('Placa de la ambulancia')}><input required value={v.transport.ambulance_plate} onChange={(e) => set('transport', { ...v.transport!, ambulance_plate: e.target.value })} /></Field>
              <Field label={t('Habilitación del prestador que recibe')} hint={t('Código REPS con la sede')}>
                <input required inputMode="numeric" value={v.transport.receiving_provider} onChange={(e) => set('transport', { ...v.transport!, receiving_provider: e.target.value })} />
              </Field>
              <Field label={t('Dirección de recogida')}><input required maxLength={100} value={v.transport.pickup_address} onChange={(e) => set('transport', { ...v.transport!, pickup_address: e.target.value })} /></Field>
              <Field label={t('Dirección de destino')}><input required maxLength={100} value={v.transport.destination_address} onChange={(e) => set('transport', { ...v.transport!, destination_address: e.target.value })} /></Field>
            </div>
          </Section>
        )}

        {remission && v.remission && (
          <Section title={t('Remisión')}>
            <div className="fur-grid">
              <Field label={t('Ambulancia')}>
                <Select required value={v.remission.service_type} list={codes.ambulance_service} onChange={(x) => set('remission', { ...v.remission!, service_type: x as '1' })} />
              </Field>
              <Field label={t('Placa de la ambulancia')}><input required value={v.remission.ambulance_plate} onChange={(e) => set('remission', { ...v.remission!, ambulance_plate: e.target.value })} /></Field>
              <Field label={t('Habilitación del prestador que remite')}><input required inputMode="numeric" value={v.remission.referring_provider} onChange={(e) => set('remission', { ...v.remission!, referring_provider: e.target.value })} /></Field>
              <Field label={t('Habilitación del prestador que recibe')}><input required inputMode="numeric" value={v.remission.receiving_provider} onChange={(e) => set('remission', { ...v.remission!, receiving_provider: e.target.value })} /></Field>
              <Field label={t('Documento de quien recibe')}>
                <select value={v.remission.receiving_professional_document_type} onChange={(e) => set('remission', { ...v.remission!, receiving_professional_document_type: e.target.value })}>
                  {['CC', 'CE', 'CD', 'PA', 'PE', 'DE', 'PT'].map((d) => <option key={d}>{d}</option>)}
                </select>
              </Field>
              <Field label={t('Número')}><input required value={v.remission.receiving_professional_document_number} onChange={(e) => set('remission', { ...v.remission!, receiving_professional_document_number: e.target.value })} /></Field>
            </div>
          </Section>
        )}

        <ErrorBox error={save.error} />
        <div className="actions">
          <button type="submit" className="primary" disabled={save.isPending}>{t('Guardar')}</button>
        </div>
      </form>

      <aside className="fur-status" aria-label={t('Estado de la reclamación')}>
        {result ? (
          <>
            <p className="fur-payer"><span className="sub">{t('Se reclama a')}</span><strong>{payerLabel(result.payer)}</strong></p>
            <h2 className="flat">{t('Para radicar falta')}</h2>
            <ul>{result.missing.map((m) => <li key={m}>{m}</li>)}</ul>
            <p className="sub">{t('Guardado {when}', { when: formatDateTime(result.updated_at) })}</p>
          </>
        ) : (
          <p>{t('Aún no hay datos guardados. Al guardar verás a quién se reclama y qué falta para radicar.')}</p>
        )}
        <p className="sub">{t('Listas de la Circular ADRES 3 de 2026.')}</p>
      </aside>
    </div>
  )
}
