import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiClient, ApiError } from './client'
import { moneyApi } from './money'

interface Call {
  url: string
  method: string
  auth: string | null
  body: unknown
}

/** signedIn returns the money API on a client that's signed in to a fake gateway answering with answer. */
async function signedIn(answer: (url: string, method: string) => Response) {
  const calls: Call[] = []
  const fetchFn = vi.fn(async (input: RequestInfo | URL, init: RequestInit = {}) => {
    const url = String(input)
    if (url.endsWith('/v1/staff/auth/login')) {
      return Response.json({ access_token: 'tok', token_type: 'Bearer', expires_in: 900, refresh_token: 'r' })
    }
    const headers = (init.headers ?? {}) as Record<string, string>
    const method = init.method ?? 'GET'
    calls.push({ url, method, auth: headers.Authorization ?? null, body: init.body ? JSON.parse(String(init.body)) : undefined })
    return answer(url, method)
  })
  const client = new ApiClient({ baseUrl: 'http://gw', fetch: fetchFn as unknown as typeof fetch })
  await client.login('reviewer@bank.test', 'pw')
  return { api: moneyApi(client), calls }
}

describe('money API', () => {
  beforeEach(() => sessionStorage.clear())

  it('lists the transfers waiting for review', async () => {
    const t = { id: 't1', amount: 500_000_000, fee: 100_000, currency: 'TZS', risk_reasons: ['large_amount', 'new_recipient'] }
    const { api, calls } = await signedIn(() => Response.json({ transfers: [t] }))
    expect(await api.transferReviews()).toEqual([t])
    expect(calls[0]).toMatchObject({ url: 'http://gw/v1/staff/transfers/reviews', method: 'GET', auth: 'Bearer tok' })
  })

  it('treats a missing list as empty', async () => {
    const { api } = await signedIn(() => Response.json({ transfers: null }))
    expect(await api.transferReviews()).toEqual([])
  })

  it('approves and rejects a transfer with a reason', async () => {
    const { api, calls } = await signedIn(() => Response.json({ id: 't 1', status: 'posting' }))
    await api.approveTransfer('t 1')
    await api.rejectTransfer('t 1', 'Customer called: not theirs')
    expect(calls[0]).toMatchObject({ url: 'http://gw/v1/staff/transfers/t%201/approve', method: 'POST', body: { reason: '' } })
    expect(calls[1]).toMatchObject({
      url: 'http://gw/v1/staff/transfers/t%201/reject',
      method: 'POST',
      body: { reason: 'Customer called: not theirs' },
    })
  })

  it('reads an account’s charges', async () => {
    const charge = { id: 'c1', period: '2026-11', kind: 'monthly_fee', gross: 200_000, tax: 0, net: 200_000, status: 'unpaid' }
    const { api, calls } = await signedIn(() => Response.json({ charges: [charge] }))
    expect(await api.accountCharges('a1')).toEqual([charge])
    expect(calls[0].url).toBe('http://gw/v1/staff/accounts/a1/charges')
  })

  it('asks for a statement as JSON for the screen', async () => {
    const { api, calls } = await signedIn(() => Response.json({ month: '2026-11', lines: [] }))
    expect(await api.statement('a1', '2026-11')).toMatchObject({ month: '2026-11' })
    expect(calls[0].url).toBe('http://gw/v1/staff/accounts/a1/statement?month=2026-11&format=json')
  })

  it('downloads a statement file with the token', async () => {
    const pdf = new Uint8Array([0x25, 0x50, 0x44, 0x46]) // %PDF
    const { api, calls } = await signedIn(() => new Response(pdf, { headers: { 'Content-Type': 'application/pdf' } }))
    const blob = await api.statementFile('a1', '2026-11', 'pdf')
    expect(blob.type).toBe('application/pdf')
    expect(new Uint8Array(await blob.arrayBuffer())).toEqual(pdf)
    expect(calls[0]).toMatchObject({ url: 'http://gw/v1/staff/accounts/a1/statement?month=2026-11&format=pdf', auth: 'Bearer tok' })
  })

  it('lists dormant accounts and reactivates one', async () => {
    const { api, calls } = await signedIn((url) =>
      url.endsWith('/dormant') ? Response.json({ accounts: [{ id: 'a1' }] }) : Response.json({ id: 'a1', status: 'active' }),
    )
    expect(await api.dormantAccounts()).toEqual([{ id: 'a1' }])
    await api.reactivateAccount('a1', 'Customer visited the branch')
    expect(calls[1]).toMatchObject({
      url: 'http://gw/v1/staff/accounts/a1/reactivate',
      method: 'POST',
      body: { reason: 'Customer visited the branch' },
    })
  })

  it('lists job runs and runs a job now, or as of another moment', async () => {
    const { api, calls } = await signedIn((url) =>
      url.endsWith('/jobs') ? Response.json({ runs: [{ id: 1, job: 'month-end' }] }) : Response.json({ job: 'month-end', result: {} }),
    )
    expect(await api.jobRuns()).toEqual([{ id: 1, job: 'month-end' }])
    await api.runJob('dormancy')
    await api.runJob('month-end', '2027-01-01T00:30:00+03:00')
    expect(calls[1]).toMatchObject({ url: 'http://gw/v1/staff/jobs/dormancy/run', method: 'POST', body: {} })
    expect(calls[2]).toMatchObject({ url: 'http://gw/v1/staff/jobs/month-end/run', body: { as_of: '2027-01-01T00:30:00+03:00' } })
  })

  it('passes on the refusal to run as of another moment outside development', async () => {
    const { api } = await signedIn(() =>
      Response.json({ error: { code: 'no_time_travel', message: 'jobs run as of another moment only in development' } }, { status: 422 }),
    )
    const err = await api.runJob('month-end', '2027-01-01T00:30:00+03:00').catch((e) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect(err).toMatchObject({ status: 422, code: 'no_time_travel' })
  })
})
