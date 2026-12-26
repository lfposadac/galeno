// La sesión vive solo en memoria: al recargar la página o cerrar la pestaña
// hay que volver a entrar con contraseña y segundo factor. Es lo esperable en
// un sistema con historias clínicas (docs/threat-model.md).

export interface Tokens {
  access_token: string
  refresh_token: string
  expires_in: number
}

import { send as transport } from './transport'

type Listener = () => void

/** Minutos sin actividad tras los que se cierra la sesión. */
export const IDLE_MINUTES = 15

let tokens: Tokens | null = null
let refreshing: Promise<boolean> | null = null
let idleTimer: ReturnType<typeof setTimeout> | undefined
const listeners = new Set<Listener>()

export function accessToken(): string | null {
  return tokens?.access_token ?? null
}

export function isSignedIn(): boolean {
  return tokens !== null
}

export function start(t: Tokens): void {
  tokens = t
  touch()
  emit()
}

/** Registra actividad del usuario y reinicia el cierre por inactividad. */
export function touch(): void {
  if (!tokens) return
  clearTimeout(idleTimer)
  idleTimer = setTimeout(() => void end(), IDLE_MINUTES * 60_000)
}

export function onChange(l: Listener): () => void {
  listeners.add(l)
  return () => listeners.delete(l)
}

function emit() {
  for (const l of listeners) l()
}

/**
 * Renueva el access token. Varias peticiones que fallan a la vez comparten
 * una sola renovación: el refresh token rota y un segundo uso cerraría la
 * sesión (detección de reutilización en el servidor).
 */
export function refresh(send: typeof fetch = transport): Promise<boolean> {
  if (!tokens) return Promise.resolve(false)
  refreshing ??= (async () => {
    try {
      const res = await send('/v1/auth/refresh', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ refresh_token: tokens?.refresh_token }),
      })
      if (!res.ok) {
        clear()
        return false
      }
      tokens = (await res.json()) as Tokens
      return true
    } catch {
      return false
    } finally {
      refreshing = null
    }
  })()
  return refreshing
}

function clear() {
  tokens = null
  clearTimeout(idleTimer)
  emit()
}

/** Cierra la sesión en el servidor (revoca la familia) y en memoria. */
export async function end(send: typeof fetch = transport): Promise<void> {
  const current = tokens
  clear()
  if (!current) return
  try {
    await send('/v1/auth/logout', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ refresh_token: current.refresh_token }),
    })
  } catch {
    // El token caduca solo; la sesión local ya se cerró.
  }
}
