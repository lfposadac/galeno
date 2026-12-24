import type { ReactNode } from 'react'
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

export function Field({ label, hint, children }: { label: string; hint?: string; children: ReactNode }) {
  return (
    <label className="field">
      <span>{label}</span>
      {children}
      {hint && <small>{hint}</small>}
    </label>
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
