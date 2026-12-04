import type { Tokens } from './types'

/** ApiError is the gateway's {"error": {code, message, fields}}, with the HTTP status. */
export class ApiError extends Error {
  readonly status: number
  readonly code: string
  readonly fields: Record<string, string>
  /** Stable reasons for the fields that have one, like {"amount": "out_of_range"}. */
  readonly fieldCodes: Record<string, string>

  constructor(
    status: number,
    code: string,
    message: string,
    fields: Record<string, string> = {},
    fieldCodes: Record<string, string> = {},
  ) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
    this.fields = fields
    this.fieldCodes = fieldCodes
  }
}

export const REFRESH_KEY = 'kilele.staff.refresh'

/** Refresh this long before the access token runs out. */
const REFRESH_EARLY_MS = 60_000

type Query = Record<string, string | number | undefined | null>

export interface RequestOptions {
  method?: string
  body?: unknown
  query?: Query
  /** false for the routes that take no token: login, password change. */
  auth?: boolean
}

export interface ClientOptions {
  /** Where the gateway is: '' for the page's own origin (Vite's proxy). */
  baseUrl?: string
  fetch?: typeof fetch
  storage?: Storage
}

/**
 * ApiClient talks to the gateway as a member of staff. The access token lives
 * only in memory; the refresh token in sessionStorage, so a reload keeps the
 * session but a closed tab ends it. The access token is renewed shortly before
 * it expires, and once more if a request is refused with 401. Refreshes are
 * shared: however many requests need one at the same moment, the rotating
 * refresh token is spent once.
 */
export class ApiClient {
  private readonly baseUrl: string
  private readonly fetchFn: typeof fetch
  private readonly storage: Storage
  private access: string | null = null
  private refreshing: Promise<string | null> | null = null
  private timer: ReturnType<typeof setTimeout> | null = null
  private listeners = new Set<() => void>()

  constructor(opts: ClientOptions = {}) {
    this.baseUrl = (opts.baseUrl ?? '').replace(/\/$/, '')
    this.fetchFn = opts.fetch ?? ((...args) => globalThis.fetch(...args))
    this.storage = opts.storage ?? sessionStorage
  }

  /** onSessionEnded calls fn when the session can't be renewed any more. */
  onSessionEnded(fn: () => void): () => void {
    this.listeners.add(fn)
    return () => this.listeners.delete(fn)
  }

  get hasSession(): boolean {
    return this.access !== null || this.storage.getItem(REFRESH_KEY) !== null
  }

  async login(email: string, password: string): Promise<void> {
    const tokens = await this.send<Tokens>('/v1/staff/auth/login', {
      method: 'POST',
      body: { email, password },
      auth: false,
    })
    this.keep(tokens)
  }

  async changePassword(email: string, currentPassword: string, newPassword: string): Promise<void> {
    await this.send('/v1/staff/auth/password', {
      method: 'POST',
      body: { email, current_password: currentPassword, new_password: newPassword },
      auth: false,
    })
  }

  /** logout revokes the refresh token, and forgets both tokens whatever happens. */
  async logout(): Promise<void> {
    const refresh = this.storage.getItem(REFRESH_KEY)
    this.forget()
    if (refresh) {
      try {
        await this.send('/v1/staff/auth/logout', { method: 'POST', body: { refresh_token: refresh }, auth: false })
      } catch {
        // The token is gone from here; it will expire on its own.
      }
    }
  }

  /** restore renews the access token from a stored refresh token, after a reload. */
  async restore(): Promise<boolean> {
    if (this.access) return true
    if (!this.storage.getItem(REFRESH_KEY)) return false
    return (await this.refresh()) !== null
  }

  /** request sends a JSON request and returns the JSON answer (undefined for 204). */
  async request<T>(path: string, opts: RequestOptions = {}): Promise<T> {
    return (await this.requestWithStatus<T>(path, opts)).data
  }

  /** requestWithStatus is request, with the status too: a cash movement answers 201 or 202. */
  async requestWithStatus<T>(path: string, opts: RequestOptions = {}): Promise<{ status: number; data: T }> {
    const res = await this.authorized(path, opts)
    return { status: res.status, data: await readBody<T>(res) }
  }

  /** blob fetches a file with the token: documents shown in the page, statements to save. */
  async blob(path: string, query?: Query): Promise<Blob> {
    const res = await this.authorized(path, { query })
    return res.blob()
  }

  private async authorized(path: string, opts: RequestOptions): Promise<Response> {
    if (opts.auth === false) return this.raw(path, opts, null)
    let token = this.access ?? (await this.refresh())
    if (!token) throw this.ended()
    let res = await this.raw(path, opts, token)
    if (res.status === 401) {
      token = await this.refresh(token)
      if (!token) throw this.ended()
      res = await this.raw(path, opts, token)
    }
    if (!res.ok) throw await toError(res)
    return res
  }

  private async send<T>(path: string, opts: RequestOptions): Promise<T> {
    const res = await this.raw(path, opts, null)
    if (!res.ok) throw await toError(res)
    return readBody<T>(res)
  }

  private raw(path: string, opts: RequestOptions, token: string | null): Promise<Response> {
    const headers: Record<string, string> = { Accept: 'application/json' }
    if (token) headers.Authorization = `Bearer ${token}`
    let body: string | undefined
    if (opts.body !== undefined) {
      headers['Content-Type'] = 'application/json'
      body = JSON.stringify(opts.body)
    }
    return this.fetchFn(this.baseUrl + path + queryString(opts.query), {
      method: opts.method ?? 'GET',
      headers,
      body,
    })
  }

  /**
   * refresh trades the refresh token for new tokens, once however many
   * callers ask together. stale is the access token a caller saw refused: if
   * another refresh has replaced it meanwhile, the new one is returned as is.
   */
  private refresh(stale?: string): Promise<string | null> {
    if (stale && this.access && this.access !== stale) return Promise.resolve(this.access)
    if (!this.refreshing) {
      this.refreshing = this.doRefresh().finally(() => {
        this.refreshing = null
      })
    }
    return this.refreshing
  }

  private async doRefresh(): Promise<string | null> {
    const refresh = this.storage.getItem(REFRESH_KEY)
    if (!refresh) {
      this.access = null
      return null
    }
    try {
      const tokens = await this.send<Tokens>('/v1/staff/auth/refresh', {
        method: 'POST',
        body: { refresh_token: refresh },
        auth: false,
      })
      this.keep(tokens)
      return tokens.access_token
    } catch (err) {
      // Refused: the session is over. Anything else (the network) may pass.
      if (err instanceof ApiError && err.status >= 400 && err.status < 500 && err.status !== 429) {
        this.forget()
        return null
      }
      throw err
    }
  }

  private keep(tokens: Tokens): void {
    this.access = tokens.access_token
    this.storage.setItem(REFRESH_KEY, tokens.refresh_token)
    if (this.timer) clearTimeout(this.timer)
    const delay = Math.max(tokens.expires_in * 1000 - REFRESH_EARLY_MS, 5_000)
    this.timer = setTimeout(() => {
      this.refresh().then(
        (token) => {
          if (!token) this.listeners.forEach((fn) => fn())
        },
        () => {
          // Offline for now: the next request refreshes on its 401.
        },
      )
    }, delay)
  }

  private forget(): void {
    this.access = null
    this.storage.removeItem(REFRESH_KEY)
    if (this.timer) clearTimeout(this.timer)
    this.timer = null
  }

  private ended(): ApiError {
    this.listeners.forEach((fn) => fn())
    return new ApiError(401, 'session_ended', 'Your session has ended. Please sign in again.')
  }
}

function queryString(query?: Query): string {
  if (!query) return ''
  const params = new URLSearchParams()
  for (const [k, v] of Object.entries(query)) {
    if (v !== undefined && v !== null && v !== '') params.set(k, String(v))
  }
  const s = params.toString()
  return s ? `?${s}` : ''
}

async function readBody<T>(res: Response): Promise<T> {
  if (res.status === 204) return undefined as T
  const text = await res.text()
  return (text ? JSON.parse(text) : undefined) as T
}

async function toError(res: Response): Promise<ApiError> {
  try {
    const body = (await res.json()) as {
      error?: { code?: string; message?: string; fields?: Record<string, string>; field_codes?: Record<string, string> }
    }
    if (body.error) {
      const e = body.error
      return new ApiError(res.status, e.code ?? 'error', e.message ?? res.statusText, e.fields, e.field_codes)
    }
  } catch {
    // Not JSON: a proxy's page, say.
  }
  return new ApiError(res.status, 'http_' + res.status, res.statusText || `Request failed (${res.status})`)
}
