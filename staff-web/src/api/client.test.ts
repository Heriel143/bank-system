import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiClient, ApiError, REFRESH_KEY } from './client'

type Handler = (url: string, init: RequestInit) => Response | Promise<Response>

function json(status: number, body?: unknown): Response {
  return new Response(body === undefined ? null : JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

function tokens(n: number, expiresIn = 900) {
  return { access_token: `access-${n}`, token_type: 'Bearer', expires_in: expiresIn, refresh_token: `refresh-${n}` }
}

/** fakeGateway records requests and answers them with handler. */
function fakeGateway(handler: Handler) {
  const calls: { url: string; method: string; auth: string | null; body: unknown }[] = []
  const fetchFn = vi.fn(async (input: RequestInfo | URL, init: RequestInit = {}) => {
    const url = String(input)
    const headers = (init.headers ?? {}) as Record<string, string>
    calls.push({
      url,
      method: init.method ?? 'GET',
      auth: headers.Authorization ?? null,
      body: init.body ? JSON.parse(String(init.body)) : undefined,
    })
    return handler(url, init)
  })
  return { calls, fetch: fetchFn as unknown as typeof fetch }
}

describe('ApiClient', () => {
  beforeEach(() => sessionStorage.clear())
  afterEach(() => vi.useRealTimers())

  it('keeps the refresh token in sessionStorage and the access token only in memory', async () => {
    const gw = fakeGateway((url) => (url.endsWith('/login') ? json(200, tokens(1)) : json(200, { ok: true })))
    const client = new ApiClient({ baseUrl: 'http://gw', fetch: gw.fetch })
    await client.login('teller@bank.test', 'pw')
    expect(sessionStorage.getItem(REFRESH_KEY)).toBe('refresh-1')
    expect(JSON.stringify(sessionStorage)).not.toContain('access-1')
    await client.request('/v1/staff/dashboard')
    expect(gw.calls[1]).toMatchObject({ url: 'http://gw/v1/staff/dashboard', auth: 'Bearer access-1' })
  })

  it('turns the gateway error envelope into an ApiError', async () => {
    const gw = fakeGateway(() =>
      json(422, { error: { code: 'password_change_required', message: 'change your password first' } }),
    )
    const client = new ApiClient({ fetch: gw.fetch })
    const err = await client.login('new@bank.test', 'temporary').catch((e) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect(err).toMatchObject({ status: 422, code: 'password_change_required', message: 'change your password first' })
    expect(sessionStorage.getItem(REFRESH_KEY)).toBeNull()
  })

  it('keeps per-field problems', async () => {
    const gw = fakeGateway((url) =>
      url.endsWith('/login')
        ? json(200, tokens(1))
        : json(400, { error: { code: 'validation_failed', message: 'invalid', fields: { amount: 'must be more than zero' } } }),
    )
    const client = new ApiClient({ fetch: gw.fetch })
    await client.login('t@bank.test', 'pw')
    const err = (await client.request('/v1/staff/cash/deposit', { method: 'POST', body: {} }).catch((e) => e)) as ApiError
    expect(err.fields).toEqual({ amount: 'must be more than zero' })
  })

  it('refreshes once on a 401 and retries with the new token', async () => {
    let refreshed = 0
    const gw = fakeGateway((url, init) => {
      if (url.endsWith('/login')) return json(200, tokens(1))
      if (url.endsWith('/refresh')) return json(200, tokens(2 + refreshed++))
      const auth = (init.headers as Record<string, string>).Authorization
      return auth === 'Bearer access-1' ? json(401, { error: { code: 'unauthorized', message: 'expired' } }) : json(200, { n: 1 })
    })
    const client = new ApiClient({ fetch: gw.fetch })
    await client.login('t@bank.test', 'pw')
    await expect(client.request('/v1/staff/tills')).resolves.toEqual({ n: 1 })
    expect(refreshed).toBe(1)
    expect(gw.calls.find((c) => c.url.endsWith('/refresh'))?.body).toEqual({ refresh_token: 'refresh-1' })
    expect(sessionStorage.getItem(REFRESH_KEY)).toBe('refresh-2')
  })

  it('spends the rotating refresh token once when many requests need it together', async () => {
    let refreshes = 0
    const gw = fakeGateway(async (url, init) => {
      if (url.endsWith('/login')) return json(200, tokens(1))
      if (url.endsWith('/refresh')) {
        refreshes++
        await new Promise((r) => setTimeout(r, 5))
        return json(200, tokens(2))
      }
      const auth = (init.headers as Record<string, string>).Authorization
      return auth === 'Bearer access-2' ? json(200, { ok: true }) : json(401, { error: { code: 'unauthorized', message: 'x' } })
    })
    const client = new ApiClient({ fetch: gw.fetch })
    await client.login('t@bank.test', 'pw')
    const results = await Promise.all([1, 2, 3, 4].map(() => client.request('/v1/staff/approvals')))
    expect(results).toHaveLength(4)
    expect(refreshes).toBe(1)
  })

  it('ends the session when the refresh token is refused', async () => {
    const gw = fakeGateway((url) => {
      if (url.endsWith('/login')) return json(200, tokens(1))
      if (url.endsWith('/refresh')) return json(401, { error: { code: 'invalid_token', message: 'revoked' } })
      return json(401, { error: { code: 'unauthorized', message: 'expired' } })
    })
    const client = new ApiClient({ fetch: gw.fetch })
    const ended = vi.fn()
    client.onSessionEnded(ended)
    await client.login('t@bank.test', 'pw')
    const err = await client.request('/v1/staff/dashboard').catch((e) => e)
    expect(err).toMatchObject({ status: 401, code: 'session_ended' })
    expect(ended).toHaveBeenCalled()
    expect(sessionStorage.getItem(REFRESH_KEY)).toBeNull()
    expect(client.hasSession).toBe(false)
  })

  it('renews the access token shortly before it expires', async () => {
    vi.useFakeTimers()
    let refreshes = 0
    const gw = fakeGateway((url) => {
      if (url.endsWith('/login')) return json(200, tokens(1, 900))
      if (url.endsWith('/refresh')) return json(200, tokens(2 + refreshes++, 900))
      return json(200, {})
    })
    const client = new ApiClient({ fetch: gw.fetch })
    await client.login('t@bank.test', 'pw')
    await vi.advanceTimersByTimeAsync(839_000)
    expect(refreshes).toBe(0)
    await vi.advanceTimersByTimeAsync(2_000) // 15 minutes less one
    expect(refreshes).toBe(1)
    await client.request('/v1/staff/dashboard')
    expect(gw.calls.at(-1)?.auth).toBe('Bearer access-2')
  })

  it('restores a session after a reload from the stored refresh token', async () => {
    sessionStorage.setItem(REFRESH_KEY, 'refresh-7')
    const gw = fakeGateway((url) => (url.endsWith('/refresh') ? json(200, tokens(8)) : json(200, { id: 'me' })))
    const client = new ApiClient({ fetch: gw.fetch })
    expect(client.hasSession).toBe(true)
    await expect(client.restore()).resolves.toBe(true)
    await client.request('/v1/staff/auth/me')
    expect(gw.calls.at(-1)?.auth).toBe('Bearer access-8')
  })

  it('reports the status, so a 202 can say the movement waits for approval', async () => {
    const gw = fakeGateway((url) =>
      url.endsWith('/login') ? json(200, tokens(1)) : json(202, { id: 'c1', status: 'pending_approval' }),
    )
    const client = new ApiClient({ fetch: gw.fetch })
    await client.login('t@bank.test', 'pw')
    const res = await client.requestWithStatus('/v1/staff/cash/withdrawal', { method: 'POST', body: { amount: 1 } })
    expect(res).toEqual({ status: 202, data: { id: 'c1', status: 'pending_approval' } })
  })

  it('logs out: revokes the refresh token and forgets both', async () => {
    const gw = fakeGateway((url) => (url.endsWith('/login') ? json(200, tokens(1)) : json(204)))
    const client = new ApiClient({ fetch: gw.fetch })
    await client.login('t@bank.test', 'pw')
    await client.logout()
    expect(gw.calls.at(-1)).toMatchObject({ url: '/v1/staff/auth/logout', body: { refresh_token: 'refresh-1' } })
    expect(sessionStorage.getItem(REFRESH_KEY)).toBeNull()
    expect(client.hasSession).toBe(false)
  })

  it('leaves out empty query parameters', async () => {
    const gw = fakeGateway((url) => (url.endsWith('/login') ? json(200, tokens(1)) : json(200, { customers: [] })))
    const client = new ApiClient({ fetch: gw.fetch })
    await client.login('t@bank.test', 'pw')
    await client.request('/v1/staff/customers', { query: { q: '0754 123', status: '', cursor: undefined } })
    expect(gw.calls.at(-1)?.url).toBe('/v1/staff/customers?q=0754+123')
  })
})
