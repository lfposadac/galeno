import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { api, siteHeader, unwrap } from '../api/client'
import { useAuth } from '../auth/AuthContext'
import { formatDateTime, t } from '../i18n'
import type { components } from '../api/schema'
import { ErrorBox, Field } from '../ui/ui'

type Vitals = components['schemas']['TriageVitals']
type Triage = components['schemas']['Triage']

export const ROMAN = ['', 'I', 'II', 'III', 'IV', 'V']

/** Qué significa cada categoría (Res. 5596 de 2015, art. 5), en una línea. */
export const levelMeaning = (level: number) =>
  [
    '',
    t('Riesgo vital inmediato: atención inmediata'),
    t('Puede deteriorarse rápido: hasta 30 minutos'),
    t('Necesita estudios o tratamiento, estable'),
    t('Sin riesgo de deterioro a corto plazo'),
    t('Problema agudo o crónico sin urgencia'),
  ][level] ?? ''

/** La categoría siempre se escribe; el color solo la refuerza. */
export function Level({ level }: { level: number | null }) {
  if (level === null) return <span className="triage none">{t('Sin clasificar')}</span>
  return (
    <span className={`triage l${level}`} title={levelMeaning(level)}>
      {t('Triage {n}', { n: ROMAN[level] ?? String(level) })}
    </span>
  )
}

const VITALS: [keyof Vitals, string, string][] = [
  ['heart_rate', 'FC', 'lpm'],
  ['resp_rate', 'FR', 'rpm'],
  ['systolic_mmhg', 'PAS', 'mmHg'],
  ['diastolic_mmhg', 'PAD', 'mmHg'],
  ['temperature_c', 'T', '°C'],
  ['spo2', 'SatO2', '%'],
  ['pain', 'Dolor', '/10'],
  ['glasgow', 'Glasgow', '/15'],
]

export const vitalsText = (v: Vitals) =>
  VITALS.filter(([k]) => v[k] != null)
    .map(([k, label, unit]) => `${label} ${String(v[k]).replace('.', ',')} ${unit}`)
    .join(' · ')

const fields: { key: keyof Vitals; label: () => string; step?: string }[] = [
  { key: 'heart_rate', label: () => t('Frecuencia cardiaca (lpm)') },
  { key: 'resp_rate', label: () => t('Frecuencia respiratoria (rpm)') },
  { key: 'systolic_mmhg', label: () => t('Presión sistólica (mmHg)') },
  { key: 'diastolic_mmhg', label: () => t('Presión diastólica (mmHg)') },
  { key: 'temperature_c', label: () => t('Temperatura (°C)'), step: '0.1' },
  { key: 'spo2', label: () => t('Saturación de oxígeno (%)') },
  { key: 'pain', label: () => t('Dolor (0 a 10)') },
  { key: 'glasgow', label: () => t('Glasgow (3 a 15)') },
]

/** Formulario de triage: categoría, motivo y signos vitales opcionales. */
export function TriageForm({ encounterId, previous, onDone }: { encounterId: string; previous?: number | null; onDone: () => void }) {
  const client = useQueryClient()
  const [level, setLevel] = useState<number | null>(null)
  const [reason, setReason] = useState('')
  const [vitals, setVitals] = useState<Record<string, string>>({})
  const save = useMutation({
    mutationFn: async () => {
      const v: Vitals = {}
      for (const f of fields) {
        const raw = vitals[f.key]?.trim().replace(',', '.')
        if (raw) v[f.key] = Number(raw)
      }
      return unwrap(await api.POST('/v1/encounters/{id}/triage', {
        params: { header: siteHeader(), path: { id: encounterId } },
        body: { level: level ?? 0, reason, vitals: v },
      }))
    },
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: ['emergency'] })
      void client.invalidateQueries({ queryKey: ['triage', encounterId] })
      void client.invalidateQueries({ queryKey: ['encounter'] })
      onDone()
    },
  })

  return (
    <form className="triage-form" onSubmit={(ev) => { ev.preventDefault(); save.mutate() }}>
      <fieldset className="levels">
        <legend>{previous ? t('Nueva categoría (antes {n})', { n: ROMAN[previous] ?? '' }) : t('Categoría')}</legend>
        {[1, 2, 3, 4, 5].map((n) => (
          <label key={n} className={`level-option l${n}`}>
            <input type="radio" name={`level-${encounterId}`} required checked={level === n} onChange={() => setLevel(n)} />
            <strong>{ROMAN[n]}</strong>
            <span>{levelMeaning(n)}</span>
          </label>
        ))}
      </fieldset>
      <Field label={t('Motivo de consulta')} hint={t('En palabras del paciente o del acompañante')}>
        <textarea required minLength={3} maxLength={500} rows={2} value={reason} onChange={(ev) => setReason(ev.target.value)} />
      </Field>
      <fieldset className="vitals">
        <legend>{t('Signos vitales')}</legend>
        {fields.map((f) => (
          <Field key={f.key} label={f.label()}>
            <input inputMode="decimal" type="number" step={f.step ?? '1'} value={vitals[f.key] ?? ''}
              onChange={(ev) => setVitals({ ...vitals, [f.key]: ev.target.value })} />
          </Field>
        ))}
      </fieldset>
      <ErrorBox error={save.error} />
      <div className="actions">
        <button type="submit" className="primary" disabled={save.isPending}>
          {previous ? t('Reclasificar') : t('Clasificar')}
        </button>
        <button type="button" onClick={onDone}>
          {t('Cancelar')}
        </button>
      </div>
    </form>
  )
}

/** Triage de una atención de urgencias en su página: historia, reclasificación e inicio de la consulta. */
export function TriagePanel({ encounterId, open, attendedAt }: { encounterId: string; open: boolean; attendedAt: string | null }) {
  const { site, can } = useAuth()
  const client = useQueryClient()
  const [editing, setEditing] = useState(false)
  const history = useQuery({
    queryKey: ['triage', encounterId, site],
    enabled: can('clinical.read'),
    queryFn: async () => unwrap(await api.GET('/v1/encounters/{id}/triage', { params: { header: siteHeader(), path: { id: encounterId } } })),
  })
  const attend = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/encounters/{id}/attend', { params: { header: siteHeader(), path: { id: encounterId } } })),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: ['encounter'] })
      void client.invalidateQueries({ queryKey: ['emergency'] })
    },
  })
  const list: Triage[] = history.data ?? []
  const current = list[0]
  const waiting = open && !attendedAt

  return (
    <div className="panel">
      <div className="panel-head">
        <h2 className="flat">{t('Triage')}</h2>
        <div className="actions">
          {waiting && current && can('emergency.triage') && !editing && (
            <button type="button" onClick={() => setEditing(true)}>
              {t('Reclasificar')}
            </button>
          )}
          {waiting && current && can('clinical.write') && (
            <button type="button" className="primary" disabled={attend.isPending} onClick={() => attend.mutate()}>
              {t('Iniciar consulta médica')}
            </button>
          )}
        </div>
      </div>
      {attendedAt && <p>{t('Consulta médica desde {when}.', { when: formatDateTime(attendedAt) })}</p>}
      <ErrorBox error={history.error ?? attend.error} />
      {editing && <TriageForm encounterId={encounterId} previous={current?.level} onDone={() => setEditing(false)} />}
      {!editing && waiting && !current && can('emergency.triage') && <TriageForm encounterId={encounterId} onDone={() => undefined} />}
      {list.length === 0 && !history.isPending && !(waiting && can('emergency.triage')) && <p>{t('Aún sin clasificar.')}</p>}
      {list.length > 0 && (
        <ol className="triage-history">
          {list.map((x, i) => (
            <li key={x.id} className={i === 0 ? 'current' : 'past'}>
              <Level level={x.level} /> <span>{formatDateTime(x.classified_at)} · {x.classified_by_name}</span>
              {i > 0 && <span className="hint"> {t('(reemplazada)')}</span>}
              <p>{x.reason}</p>
              {vitalsText(x.vitals) && <p className="vitals-line">{vitalsText(x.vitals)}</p>}
            </li>
          ))}
        </ol>
      )}
    </div>
  )
}
