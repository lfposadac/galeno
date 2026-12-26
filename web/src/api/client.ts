import createClient from 'openapi-fetch'
import type { components, paths } from './schema'
import { accessToken, refresh, touch } from './session'
import { send } from './transport'

export type Schemas = components['schemas']

let site = ''

/** Sede en la que actúa el usuario; viaja en X-Site-ID. */
export function setSite(id: string) {
  site = id
}

export function siteHeader(): { 'X-Site-ID': string } {
  return { 'X-Site-ID': site }
}

const withToken = (req: Request) => {
  const r = req.clone()
  const t = accessToken()
  if (t) r.headers.set('Authorization', `Bearer ${t}`)
  return r
}

/** fetch con el token, que renueva una vez ante un 401 y reintenta. */
export async function authedFetch(input: Request): Promise<Response> {
  touch()
  const original = input.clone()
  const res = await send(withToken(input))
  if (res.status !== 401 || input.url.includes('/v1/auth/') || !accessToken()) return res
  if (!(await refresh())) return res
  return send(withToken(original))
}

export const api = createClient<paths>({ baseUrl: '', fetch: authedFetch })

/** Problema RFC 9457 que devuelve la API. */
export interface Problem {
  title: string
  detail?: string
  status?: number
}

/** Convierte la respuesta de error en una excepción con el mensaje de la API. */
export class ApiError extends Error {
  constructor(
    public status: number,
    public problem: Problem,
  ) {
    super(problem.detail ? `${problem.title}: ${problem.detail}` : problem.title)
  }
}

export function unwrap<T>(r: { data?: T; error?: unknown; response: Response }): T {
  if (r.error !== undefined || r.data === undefined) {
    const p = (r.error ?? { title: 'Error' }) as Problem
    throw new ApiError(r.response.status, p)
  }
  return r.data
}

/** Para respuestas sin cuerpo (204). */
export function ok(r: { error?: unknown; response: Response }): void {
  if (!r.response.ok) throw new ApiError(r.response.status, (r.error ?? { title: 'Error' }) as Problem)
}
