import { afterEach, describe, expect, it, vi } from 'vitest'
import { accessToken, end, isSignedIn, refresh, start } from './session'

const tokens = (n: number) => ({ access_token: `a${n}`, refresh_token: `r${n}`, expires_in: 900 })

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })

afterEach(async () => {
  await end(vi.fn<typeof fetch>().mockResolvedValue(new Response(null, { status: 204 })))
  vi.useRealTimers()
})

describe('sesión', () => {
  it('varias renovaciones simultáneas usan una sola petición', async () => {
    start(tokens(1))
    let resolve!: (r: Response) => void
    const send = vi.fn<typeof fetch>().mockReturnValue(new Promise((r) => (resolve = r)))
    const all = Promise.all([refresh(send), refresh(send), refresh(send)])
    resolve(json(tokens(2)))
    expect(await all).toEqual([true, true, true])
    expect(send).toHaveBeenCalledTimes(1)
    expect(JSON.parse(send.mock.calls[0]![1]!.body as string)).toEqual({ refresh_token: 'r1' })
    expect(accessToken()).toBe('a2')
  })

  it('si la renovación falla se cierra la sesión', async () => {
    start(tokens(1))
    expect(await refresh(vi.fn<typeof fetch>().mockResolvedValue(json({ title: 'x' }, 401)))).toBe(false)
    expect(isSignedIn()).toBe(false)
  })

  it('salir revoca en el servidor y borra los tokens', async () => {
    start(tokens(1))
    const send = vi.fn<typeof fetch>().mockResolvedValue(new Response(null, { status: 204 }))
    await end(send)
    expect(isSignedIn()).toBe(false)
    expect(send).toHaveBeenCalledWith('/v1/auth/logout', expect.objectContaining({ method: 'POST' }))
  })

  it('la inactividad cierra la sesión', () => {
    vi.useFakeTimers()
    start(tokens(1))
    vi.advanceTimersByTime(14 * 60_000)
    expect(isSignedIn()).toBe(true)
    vi.advanceTimersByTime(60_000 + 1)
    expect(isSignedIn()).toBe(false)
  })
})
