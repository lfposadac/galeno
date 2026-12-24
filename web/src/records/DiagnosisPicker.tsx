import { useQuery } from '@tanstack/react-query'
import { useDeferredValue, useId, useState } from 'react'
import { api, siteHeader, unwrap, type Schemas } from '../api/client'
import { useAuth } from '../auth/AuthContext'
import { t } from '../i18n'
import { diagnosisType } from './sections'

type Diagnosis = Schemas['Diagnosis']

/** Busca en la tabla CIE-10 y arma la lista de diagnósticos de la nota. */
export function DiagnosisPicker({ value, onChange }: { value: Diagnosis[]; onChange: (d: Diagnosis[]) => void }) {
  const { site } = useAuth()
  const [q, setQ] = useState('')
  const deferred = useDeferredValue(q.trim())
  const listId = useId()
  const results = useQuery({
    queryKey: ['icd10', site, deferred],
    enabled: deferred.length >= 2,
    staleTime: Infinity,
    queryFn: async () => unwrap(await api.GET('/v1/reference/icd10', { params: { header: siteHeader(), query: { q: deferred } } })),
  })
  const add = (d: Diagnosis) => {
    if (value.some((x) => x.code === d.code)) return
    const role = value.some((x) => x.role === 'principal') ? 'related' : 'principal'
    onChange([...value, { code: d.code, description: d.description, role, type: 'presumptive' }])
    setQ('')
  }
  const update = (code: string, patch: Partial<Diagnosis>) =>
    onChange(
      value.map((d) => {
        if (d.code === code) return { ...d, ...patch }
        // Un solo principal: al elegir otro, el anterior pasa a relacionado.
        if (patch.role === 'principal' && d.role === 'principal') return { ...d, role: 'related' }
        return d
      }),
    )

  return (
    <fieldset className="diagnoses">
      <legend>{t('Diagnósticos CIE-10')}</legend>
      {value.length > 0 && (
        <ul className="picked">
          {value.map((d) => (
            <li key={d.code}>
              <strong>{d.code}</strong> {d.description}
              <label>
                <span className="sr-only">{t('Rol de {code}', { code: d.code })}</span>
                <select value={d.role} onChange={(e) => update(d.code, { role: e.target.value as Diagnosis['role'] })}>
                  <option value="principal">{t('Principal')}</option>
                  <option value="related">{t('Relacionado')}</option>
                </select>
              </label>
              <label>
                <span className="sr-only">{t('Tipo de {code}', { code: d.code })}</span>
                <select value={d.type} onChange={(e) => update(d.code, { type: e.target.value as Diagnosis['type'] })}>
                  {(['presumptive', 'confirmed_new', 'confirmed_repeat'] as const).map((x) => (
                    <option key={x} value={x}>
                      {diagnosisType(x)}
                    </option>
                  ))}
                </select>
              </label>
              <button type="button" className="link" onClick={() => onChange(value.filter((x) => x.code !== d.code))}>
                {t('Quitar')}
              </button>
            </li>
          ))}
        </ul>
      )}
      <div className="field">
        <label>
          <span>{t('Buscar diagnóstico')}</span>
          <input value={q} onChange={(e) => setQ(e.target.value)} aria-controls={listId} placeholder={t('Código o descripción')} />
        </label>
      </div>
      <ul id={listId} className="options" aria-live="polite">
        {results.data?.map((d) => (
          <li key={d.code}>
            <button type="button" onClick={() => add(d)} disabled={value.some((x) => x.code === d.code)}>
              <strong>{d.code}</strong> {d.description}
            </button>
          </li>
        ))}
        {deferred.length >= 2 && results.data?.length === 0 && <li className="hint">{t('Sin resultados.')}</li>}
      </ul>
    </fieldset>
  )
}
