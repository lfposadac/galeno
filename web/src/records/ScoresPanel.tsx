import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { api, siteHeader, unwrap, type Schemas } from '../api/client'
import { useAuth } from '../auth/AuthContext'
import { formatDateTime, t } from '../i18n'
import { ErrorBox, Field } from '../ui/ui'

type Assessment = Schemas['Assessment']
type Scale = 'sofa' | 'apache2'

const scaleLabel = (s: string) => ({ sofa: 'SOFA', apache2: 'APACHE II' })[s] ?? s

const componentLabel = (k: string) =>
  ({
    respiration: t('Respiratorio'), coagulation: t('Coagulación'), liver: t('Hígado'), cardiovascular: t('Cardiovascular'),
    cns: t('Sistema nervioso'), renal: t('Renal'), temperature: t('Temperatura'), map: t('Presión arterial media'),
    heart_rate: t('Frecuencia cardiaca'), respiratory_rate: t('Frecuencia respiratoria'), oxygenation: t('Oxigenación'),
    acid_base: t('pH o bicarbonato'), sodium: t('Sodio'), potassium: t('Potasio'), creatinine: t('Creatinina'),
    hematocrit: t('Hematocrito'), wbc: t('Leucocitos'), gcs: t('Glasgow'), age: t('Edad'), chronic_health: t('Salud crónica'),
  })[k] ?? k

const source = (s: Scale) =>
  s === 'sofa' ? 'Vincent JL et al. Intensive Care Med. 1996;22:707-10' : 'Knaus WA et al. Crit Care Med. 1985;13:818-29'

// Escalas de riesgo de la atención. El servidor calcula el puntaje con la
// tabla publicada; aquí solo se envían los valores medidos.
export function ScoresPanel({ encounterId, writable }: { encounterId: string; writable: boolean }) {
  const { site } = useAuth()
  const list = useQuery({
    queryKey: ['assessments', site, encounterId],
    queryFn: async () => unwrap(await api.GET('/v1/encounters/{id}/assessments', { params: { header: siteHeader(), path: { id: encounterId } } })),
  })
  const [form, setForm] = useState<{ scale: Scale; fix?: Assessment } | null>(null)
  const current = (list.data ?? []).filter((a) => a.superseded_by === null)
  const latest = (s: Scale) => current.find((a) => a.scale === s)

  return (
    <div className="panel">
      <div className="panel-head">
        <h2 className="flat">{t('Escalas de riesgo')}</h2>
        {writable && !form && (
          <div className="actions">
            <button type="button" onClick={() => setForm({ scale: 'sofa' })}>{t('Registrar SOFA')}</button>
            <button type="button" onClick={() => setForm({ scale: 'apache2' })}>{t('Registrar APACHE II')}</button>
          </div>
        )}
      </div>
      <ErrorBox error={list.error} />
      {form && <ScoreForm key={`${form.scale}-${form.fix?.id ?? 'new'}`} encounterId={encounterId} scale={form.scale} fix={form.fix} onDone={() => setForm(null)} />}
      {!list.isPending && current.length === 0 && !form && <p>{t('Aún no hay escalas registradas.')}</p>}
      <div className="scores">
        {(['sofa', 'apache2'] as Scale[]).map((s) => {
          const a = latest(s)
          if (!a) return null
          const history = current.filter((x) => x.scale === s)
          return (
            <section key={s} className="score" aria-label={scaleLabel(s)}>
              <header>
                <h3 className="flat">{scaleLabel(s)}</h3>
                <p className="score-total"><strong>{a.total}</strong> {t('puntos')}</p>
                <p className="sub">{t('Medida {when} por {name}', { when: formatDateTime(a.measured_at), name: a.recorded_by_name })}</p>
                {a.correction_reason && <p className="sub">{t('Corregida: {why}', { why: a.correction_reason })}</p>}
              </header>
              <table className="score-parts">
                <tbody>
                  {Object.entries(a.components).sort(([, x], [, y]) => y - x).map(([k, v]) => (
                    <tr key={k} className={v === 0 ? 'zero' : undefined}><th scope="row">{componentLabel(k)}</th><td>{v}</td></tr>
                  ))}
                </tbody>
              </table>
              {history.length > 1 && (
                <p className="sub">
                  {t('Anteriores: {list}', { list: history.slice(1, 6).map((h) => `${h.total} (${formatDateTime(h.measured_at)})`).join(' · ') })}
                </p>
              )}
              <p className="sub">{t('Tabla: {src}', { src: source(s) })}</p>
              {writable && !form && (
                <button type="button" className="link" onClick={() => setForm({ scale: s, fix: a })}>{t('Corregir')}</button>
              )}
            </section>
          )
        })}
      </div>
    </div>
  )
}

type FieldDef = { key: string; label: string; unit?: string; step?: string; optional?: boolean }

const sofaFields = (): FieldDef[] => [
  { key: 'pao2_mmhg', label: 'PaO2', unit: 'mmHg' },
  { key: 'fio2', label: 'FiO2', unit: '0,21 – 1', step: '0.01' },
  { key: 'platelets_k_ul', label: t('Plaquetas'), unit: '× 10³/µL' },
  { key: 'bilirubin_mg_dl', label: t('Bilirrubina'), unit: 'mg/dL', step: '0.1' },
  { key: 'map_mmhg', label: t('Presión arterial media'), unit: 'mmHg' },
  { key: 'dopamine_ug_kg_min', label: t('Dopamina'), unit: 'µg/kg/min', step: '0.01', optional: true },
  { key: 'dobutamine_ug_kg_min', label: t('Dobutamina'), unit: 'µg/kg/min', step: '0.01', optional: true },
  { key: 'epinephrine_ug_kg_min', label: t('Epinefrina'), unit: 'µg/kg/min', step: '0.01', optional: true },
  { key: 'norepinephrine_ug_kg_min', label: t('Norepinefrina'), unit: 'µg/kg/min', step: '0.01', optional: true },
  { key: 'gcs', label: t('Glasgow'), unit: '3 – 15', step: '1' },
  { key: 'creatinine_mg_dl', label: t('Creatinina'), unit: 'mg/dL', step: '0.1' },
  { key: 'urine_output_ml_day', label: t('Diuresis'), unit: 'mL/día', optional: true },
]

const apacheFields = (fio2: number): FieldDef[] => [
  { key: 'temperature_c', label: t('Temperatura'), unit: '°C', step: '0.1' },
  { key: 'map_mmhg', label: t('Presión arterial media'), unit: 'mmHg' },
  { key: 'heart_rate', label: t('Frecuencia cardiaca'), unit: t('por minuto') },
  { key: 'respiratory_rate', label: t('Frecuencia respiratoria'), unit: t('por minuto') },
  { key: 'fio2', label: 'FiO2', unit: '0,21 – 1', step: '0.01' },
  fio2 >= 0.5 ? { key: 'aado2_mmhg', label: t('Gradiente A-aDO2'), unit: 'mmHg' } : { key: 'pao2_mmhg', label: 'PaO2', unit: 'mmHg' },
  { key: 'sodium_mmol_l', label: t('Sodio'), unit: 'mmol/L' },
  { key: 'potassium_mmol_l', label: t('Potasio'), unit: 'mmol/L', step: '0.1' },
  { key: 'creatinine_mg_dl', label: t('Creatinina'), unit: 'mg/dL', step: '0.1' },
  { key: 'hematocrit_pct', label: t('Hematocrito'), unit: '%', step: '0.1' },
  { key: 'wbc_k_ul', label: t('Leucocitos'), unit: '× 10³/µL', step: '0.1' },
  { key: 'gcs', label: t('Glasgow'), unit: '3 – 15', step: '1' },
]

const localInput = (d: Date) => new Date(d.getTime() - d.getTimezoneOffset() * 60_000).toISOString().slice(0, 16)

function ScoreForm({ encounterId, scale, fix, onDone }: { encounterId: string; scale: Scale; fix?: Assessment; onDone: () => void }) {
  const client = useQueryClient()
  const prev = (fix?.inputs ?? {}) as Record<string, unknown>
  const [values, setValues] = useState<Record<string, string>>(
    Object.fromEntries(Object.entries(prev).filter(([, v]) => typeof v === 'number').map(([k, v]) => [k, String(v)])),
  )
  const [support, setSupport] = useState(prev.respiratory_support === true)
  const [arf, setArf] = useState(prev.acute_renal_failure === true)
  const [acid, setAcid] = useState<'ph' | 'hco3'>(prev.hco3_mmol_l != null ? 'hco3' : 'ph')
  const [chronic, setChronic] = useState(typeof prev.chronic_health === 'string' ? prev.chronic_health : 'none')
  const [when, setWhen] = useState(localInput(fix ? new Date(fix.measured_at) : new Date()))
  const [reason, setReason] = useState('')
  const fio2 = Number(values.fio2 ?? '0')
  const fields = scale === 'sofa' ? sofaFields() : [
    ...apacheFields(fio2),
    acid === 'ph' ? { key: 'arterial_ph', label: t('pH arterial'), step: '0.01' } : { key: 'hco3_mmol_l', label: t('Bicarbonato sérico'), unit: 'mmol/L', step: '0.1' },
  ]

  const save = useMutation({
    mutationFn: async () => {
      const n = (k: string) => (values[k] ?? '').trim() === '' ? undefined : Number(values[k])
      const picked = Object.fromEntries(fields.map((f) => [f.key, n(f.key)]).filter(([, v]) => v !== undefined))
      const body: Schemas['AssessmentInput'] = scale === 'sofa'
        ? { scale, measured_at: new Date(when).toISOString(), sofa: { ...(picked as Schemas['SOFAInput']), respiratory_support: support } }
        : { scale, measured_at: new Date(when).toISOString(), apache2: { ...(picked as Schemas['ApacheIIInput']), acute_renal_failure: arf,
            chronic_health: chronic as 'none' } }
      if (fix) Object.assign(body, { supersedes: fix.id, correction_reason: reason })
      return unwrap(await api.POST('/v1/encounters/{id}/assessments', { params: { header: siteHeader(), path: { id: encounterId } }, body }))
    },
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: ['assessments'] })
      onDone()
    },
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    save.mutate()
  }
  return (
    <form className="score-form" onSubmit={submit} aria-label={scaleLabel(scale)}>
      <h3 className="flat">{fix ? t('Corregir {scale}', { scale: scaleLabel(scale) }) : t('Registrar {scale}', { scale: scaleLabel(scale) })}</h3>
      <p className="hint">
        {scale === 'sofa'
          ? t('Usa el valor más alterado del periodo. Los vasopresores cuentan si se dieron por al menos una hora.')
          : t('Usa el peor valor de las primeras 24 horas en la unidad. La edad se toma de la fecha de nacimiento.')}
      </p>
      <Field label={t('Fecha y hora de la medición')}>
        <input type="datetime-local" required value={when} max={localInput(new Date())} onChange={(e) => setWhen(e.target.value)} />
      </Field>
      <div className="score-grid">
        {fields.map((f) => (
          <Field key={f.key} label={f.unit ? `${f.label} (${f.unit})` : f.label}>
            <input type="number" inputMode="decimal" step={f.step ?? 'any'} required={!f.optional} value={values[f.key] ?? ''}
              onChange={(e) => setValues((v) => ({ ...v, [f.key]: e.target.value }))} />
          </Field>
        ))}
      </div>
      {scale === 'sofa' ? (
        <label className="check"><input type="checkbox" checked={support} onChange={(e) => setSupport(e.target.checked)} /> {t('Con soporte ventilatorio')}</label>
      ) : (
        <div className="row">
          <fieldset className="choice">
            <legend>{t('Equilibrio ácido-base')}</legend>
            <label><input type="radio" name="acid" checked={acid === 'ph'} onChange={() => setAcid('ph')} /> {t('pH arterial')}</label>
            <label><input type="radio" name="acid" checked={acid === 'hco3'} onChange={() => setAcid('hco3')} /> {t('Bicarbonato, sin gases')}</label>
          </fieldset>
          <Field label={t('Insuficiencia orgánica grave o inmunosupresión')}>
            <select value={chronic} onChange={(e) => setChronic(e.target.value)}>
              <option value="none">{t('No')}</option>
              <option value="nonoperative">{t('Sí, no operado o posoperatorio urgente')}</option>
              <option value="elective">{t('Sí, posoperatorio programado')}</option>
            </select>
          </Field>
        </div>
      )}
      {scale === 'apache2' && (
        <label className="check"><input type="checkbox" checked={arf} onChange={(e) => setArf(e.target.checked)} /> {t('Falla renal aguda')}</label>
      )}
      {fix && (
        <Field label={t('Motivo de la corrección')}>
          <input required minLength={10} maxLength={500} value={reason} onChange={(e) => setReason(e.target.value)} />
        </Field>
      )}
      <p className="hint">{t('El puntaje lo calcula el servidor al guardar.')}</p>
      <div className="actions">
        <button type="submit" className="primary" disabled={save.isPending}>{fix ? t('Guardar corrección') : t('Calcular y guardar')}</button>
        <button type="button" onClick={onDone}>{t('Cancelar')}</button>
      </div>
      <ErrorBox error={save.error} />
    </form>
  )
}
