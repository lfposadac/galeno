import { useQuery } from '@tanstack/react-query'
import { useDeferredValue, useId, useState } from 'react'
import { useAuth } from '../auth/AuthContext'
import { t } from '../i18n'

export type Option = { code: string; label: string }

/**
 * Buscador de un código en un catálogo (CUPS, CIE-10, medicamentos). Muestra
 * hasta 8 resultados como botones; elegir uno fija el valor.
 */
export function CodeSearch(props: {
  label: string
  catalog: string
  search: (q: string) => Promise<Option[]>
  value: Option | null
  onChange: (o: Option | null) => void
}) {
  const { site } = useAuth()
  const [q, setQ] = useState('')
  const deferred = useDeferredValue(q.trim())
  const id = useId()
  const results = useQuery({
    queryKey: [props.catalog, site, deferred],
    enabled: deferred.length >= 2 && !props.value,
    staleTime: Infinity,
    queryFn: () => props.search(deferred),
  })
  if (props.value) {
    return (
      <div className="field">
        <span className="label-like">{props.label}</span>
        <div className="chosen">
          <span>
            <strong>{props.value.code}</strong> {props.value.label}
          </span>
          <button type="button" className="link" onClick={() => props.onChange(null)}>
            {t('Cambiar')}
          </button>
        </div>
      </div>
    )
  }
  return (
    <div className="field code-search">
      <label htmlFor={id}>
        <span>{props.label}</span>
      </label>
      <input id={id} value={q} onChange={(e) => setQ(e.target.value)} autoComplete="off" placeholder={t('Escribe al menos 2 letras o el código')} />
      {results.data && results.data.length > 0 && (
        <ul className="results" aria-label={t('Resultados')}>
          {results.data.slice(0, 8).map((o) => (
            <li key={o.code}>
              <button type="button" className="link" onClick={() => { props.onChange(o); setQ('') }}>
                <strong>{o.code}</strong> {o.label}
              </button>
            </li>
          ))}
        </ul>
      )}
      {results.data?.length === 0 && <p className="hint">{t('Sin resultados.')}</p>}
    </div>
  )
}
