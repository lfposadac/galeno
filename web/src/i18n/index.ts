import { useSyncExternalStore } from 'react'
import { en } from './en'

// Los textos se escriben en español dentro de t(); en.ts tiene su
// traducción. Una prueba falla si falta alguna.

export type Lang = 'es' | 'en'

let lang: Lang = typeof navigator !== 'undefined' && navigator.language.toLowerCase().startsWith('en') ? 'en' : 'es'
const listeners = new Set<() => void>()

export function setLang(l: Lang) {
  lang = l
  document.documentElement.lang = l
  for (const fn of listeners) fn()
}

export function currentLang(): Lang {
  return lang
}

/** Re-renderiza el componente cuando cambia el idioma. */
export function useLang(): Lang {
  return useSyncExternalStore(
    (fn) => {
      listeners.add(fn)
      return () => listeners.delete(fn)
    },
    () => lang,
  )
}

export function t(text: string, vars?: Record<string, string | number>): string {
  let out = lang === 'en' ? (en[text] ?? text) : text
  if (vars) for (const [k, v] of Object.entries(vars)) out = out.replaceAll(`{${k}}`, String(v))
  return out
}

export function formatDate(iso: string): string {
  // Las fechas sin hora (AAAA-MM-DD) son fechas civiles: sin zona horaria.
  const d = iso.length === 10 ? new Date(`${iso}T12:00:00`) : new Date(iso)
  return d.toLocaleDateString(lang === 'en' ? 'en-US' : 'es-CO', { year: 'numeric', month: 'short', day: 'numeric' })
}

// Las agendas son en hora de Colombia, se abran desde donde se abran.
export function formatTime(iso: string): string {
  return new Date(iso).toLocaleTimeString(lang === 'en' ? 'en-US' : 'es-CO', { hour: '2-digit', minute: '2-digit', timeZone: 'America/Bogota' })
}

/** Fecha civil de Colombia (AAAA-MM-DD) de un instante. */
export function bogotaDate(d: Date = new Date()): string {
  return d.toLocaleDateString('en-CA', { timeZone: 'America/Bogota' })
}

export function formatDateTime(iso: string): string {
  return new Date(iso).toLocaleString(lang === 'en' ? 'en-US' : 'es-CO', { dateStyle: 'medium', timeStyle: 'short' })
}
