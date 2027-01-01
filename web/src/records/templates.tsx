import { useQuery } from '@tanstack/react-query'
import { api, siteHeader, unwrap, type Schemas } from '../api/client'
import { useAuth } from '../auth/AuthContext'
import { t } from '../i18n'
import { Field } from '../ui/ui'

export type Template = Schemas['Template']
export type TemplateField = Schemas['TemplateField']
export type TemplateRef = Schemas['TemplateRef']

export function useTemplates(kind: string) {
  const { site } = useAuth()
  return useQuery({
    queryKey: ['templates', site, kind],
    staleTime: 5 * 60_000,
    // La epicrisis no tiene modelos por especialidad.
    enabled: kind !== 'epicrisis',
    queryFn: async () => unwrap(await api.GET('/v1/templates', { params: { header: siteHeader(), query: { kind: kind as 'consultation' } } })),
  })
}

export function useTemplateVersion(ref: TemplateRef | null | undefined) {
  const { site } = useAuth()
  return useQuery({
    queryKey: ['template', site, ref?.code, ref?.version],
    enabled: !!ref,
    staleTime: Infinity,
    queryFn: async () =>
      unwrap(await api.GET('/v1/templates/{code}/versions/{version}', {
        params: { header: siteHeader(), path: { code: ref!.code, version: ref!.version } },
      })),
  })
}

const num = (v: string | undefined) => (v === undefined || v.trim() === '' ? NaN : Number(v.replace(',', '.')))

/** Vista previa de una fórmula; el valor que cuenta lo calcula el servidor. */
export function preview(f: TemplateField, values: Record<string, string>): string {
  const [a, b] = (f.inputs ?? []).map((k) => num(values[k]))
  if (a === undefined || b === undefined || Number.isNaN(a) || Number.isNaN(b)) return ''
  if (f.formula === 'bmi' && b > 0) return (Math.round((a / (b / 100) ** 2) * 10) / 10).toFixed(1)
  if (f.formula === 'map') return String(Math.round((a + 2 * b) / 3))
  return ''
}

/** Campos del modelo de historia, con su tipo, obligatoriedad, listas y fórmulas. */
export function TemplateFieldsForm({ template, values, onChange }: { template: Template; values: Record<string, string>; onChange: (v: Record<string, string>) => void }) {
  const set = (k: string, v: string) => onChange({ ...values, [k]: v })
  return (
    <fieldset className="template-fields">
      <legend>{template.name}</legend>
      <div className="row cols-3">
        {template.fields.map((f) => {
          const label = f.unit ? `${f.label} (${f.unit})` : f.label
          if (f.type === 'computed')
            return (
              <Field key={f.key} label={label} hint={t('Lo calcula el sistema')}>
                <output className="computed">{preview(f, values) || '—'}</output>
              </Field>
            )
          if (f.type === 'select')
            return (
              <Field key={f.key} label={label}>
                <select required={f.required} value={values[f.key] ?? ''} onChange={(e) => set(f.key, e.target.value)}>
                  <option value="">{f.required ? t('Elige…') : '—'}</option>
                  {(f.options ?? []).map((o) => <option key={o} value={o}>{o}</option>)}
                </select>
              </Field>
            )
          return (
            <Field key={f.key} label={label}>
              <input type={f.type === 'date' ? 'date' : 'text'} inputMode={f.type === 'number' ? 'decimal' : undefined} required={f.required}
                value={values[f.key] ?? ''} onChange={(e) => set(f.key, e.target.value)} maxLength={f.type === 'text' ? 2000 : 20} />
            </Field>
          )
        })}
      </div>
    </fieldset>
  )
}

/** Valores de los campos de una nota, con los nombres de la versión del modelo con que se escribió. */
export function TemplateFieldsView({ template: ref, fields }: { template: TemplateRef; fields: Record<string, string> }) {
  const tpl = useTemplateVersion(ref)
  if (!tpl.data) return null
  return (
    <dl className="template-view">
      {tpl.data.fields.filter((f) => fields[f.key] !== undefined).map((f) => (
        <div key={f.key}>
          <dt>{f.label}</dt>
          <dd>{fields[f.key]}{f.unit ? ` ${f.unit}` : ''}</dd>
        </div>
      ))}
    </dl>
  )
}
