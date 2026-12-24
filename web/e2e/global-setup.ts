import { ADMIN, ADMISSIONS, API } from './env'
import { totp } from './totp'

async function call<T>(path: string, body: unknown, token?: string): Promise<T> {
  const res = await fetch(API + path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', ...(token ? { Authorization: `Bearer ${token}` } : {}) },
    body: JSON.stringify(body),
  })
  if (!res.ok) throw new Error(`${path}: ${res.status} ${await res.text()}`)
  return (await res.json()) as T
}

// Entra como administración (configurando su segundo factor) y crea la
// cuenta de admisiones con su rol en la sede.
export default async function setup() {
  const login = await call<{ challenge: string; mfa_enrolled: boolean }>('/v1/auth/login', ADMIN)
  if (login.mfa_enrolled) throw new Error('la base de e2e debe estar recién creada (scripts/e2e-api.sh)')
  const { secret } = await call<{ secret: string }>('/v1/auth/mfa/setup', { challenge: login.challenge })
  const { access_token: token } = await call<{ access_token: string }>('/v1/auth/mfa/verify', {
    challenge: login.challenge,
    code: totp(secret),
  })
  const sites = (await (await fetch(`${API}/v1/sites`, { headers: { Authorization: `Bearer ${token}` } })).json()) as { id: string }[]
  const user = await call<{ id: string }>('/v1/users', { email: ADMISSIONS.email, full_name: ADMISSIONS.name, password: ADMISSIONS.password }, token)
  await call(`/v1/users/${user.id}/roles`, { role: 'admissions', site_id: sites[0]!.id }, token)
}
