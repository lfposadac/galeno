import { cloneElement, isValidElement, useId, type ReactElement, type ReactNode } from 'react'
import { ApiError } from '../api/client'
import { t } from '../i18n'

export function ErrorBox({ error }: { error: unknown }) {
  if (!error) return null
  const msg = error instanceof ApiError ? error.message : t('No se pudo completar la operación. Intenta de nuevo.')
  return (
    <p className="error" role="alert">
      {msg}
    </p>
  )
}

/**
 * Campo con etiqueta. La ayuda queda fuera del nombre accesible del control y
 * se asocia con aria-describedby: el lector de pantalla dice "Código" y luego
 * la ayuda, en vez de leer todo junto como si fuera la etiqueta.
 */
export function Field({ label, hint, children }: { label: string; hint?: string; children: ReactElement<{ 'aria-describedby'?: string }> }) {
  const id = useId()
  const control = hint && isValidElement(children) ? cloneElement(children, { 'aria-describedby': id }) : children
  return (
    <div className="field">
      <label>
        <span>{label}</span>
        {control}
      </label>
      {hint && <small id={id}>{hint}</small>}
    </div>
  )
}

export function PageHead({ title, actions }: { title: string; actions?: ReactNode }) {
  return (
    <div className="page-head">
      <h1>{title}</h1>
      {actions && <div className="actions">{actions}</div>}
    </div>
  )
}

export function Empty({ children }: { children: ReactNode }) {
  return <p className="empty">{children}</p>
}

export function Loading() {
  return (
    <p className="loading" aria-live="polite">
      {t('Cargando…')}
    </p>
  )
}

/** Un identificador largo (UUID) en corto, con el completo al pasar el cursor
 * y para lectores de pantalla. La bitácora solo guarda identificadores. */
export function ShortId({ id }: { id: string }) {
  return (
    <code className="short-id" title={id} aria-label={id}>
      {id.slice(0, 8)}
    </code>
  )
}
