import { beforeEach, describe, expect, it, vi } from 'vitest'
import { errorMessage } from '../lib/errors'
import { ApiClient, ApiError } from './client'
import { supportApi } from './support'

interface Call { url: string; method: string; body: unknown }

async function signedIn(answer: () => Response) {
  const calls: Call[] = []
  const fetchFn = vi.fn(async (input: RequestInfo | URL, init: RequestInit = {}) => {
    const url = String(input)
    if (url.endsWith('/v1/staff/auth/login')) {
      return Response.json({ access_token: 'tok', token_type: 'Bearer', expires_in: 900, refresh_token: 'r' })
    }
    calls.push({ url, method: init.method ?? 'GET', body: init.body ? JSON.parse(String(init.body)) : undefined })
    return answer()
  })
  const client = new ApiClient({ baseUrl: 'http://gw', fetch: fetchFn as unknown as typeof fetch })
  await client.login('manager@bank.test', 'pw')
  return { api: supportApi(client), calls }
}

describe('support API', () => {
  beforeEach(() => sessionStorage.clear())

  it('lists the whole queue with no status, and one status when asked', async () => {
    const { api, calls } = await signedIn(() => Response.json({ cases: null }))
    expect(await api.supportCases('')).toEqual([])
    await api.supportCases('answered')
    expect(calls.map((c) => c.url)).toEqual([
      'http://gw/v1/staff/support/cases?limit=100',
      'http://gw/v1/staff/support/cases?status=answered&limit=100',
    ])
  })

  it('replies with the text, and closes with a POST', async () => {
    const { api, calls } = await signedIn(() => Response.json({ id: 'sc1', status: 'answered' }))
    await api.replyToCase('sc1', 'Hello Amina')
    await api.closeCase('sc1')
    expect(calls).toEqual([
      { url: 'http://gw/v1/staff/support/cases/sc1/replies', method: 'POST', body: { text: 'Hello Amina' } },
      { url: 'http://gw/v1/staff/support/cases/sc1/close', method: 'POST', body: undefined },
    ])
  })

  it('says a closed case in the portal’s words', async () => {
    const { api } = await signedIn(() =>
      Response.json({ error: { code: 'case_closed', message: 'this case is closed' } }, { status: 409 }),
    )
    const err = await api.replyToCase('sc1', 'Hi').catch((e: unknown) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect((err as ApiError).status).toBe(409)
    expect(errorMessage(err)).toMatch(/Your reply was not sent/)
  })
})
