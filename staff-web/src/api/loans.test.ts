import { beforeEach, describe, expect, it, vi } from 'vitest'
import { codeMessages, errorMessage } from '../lib/errors'
import { ApiClient, ApiError } from './client'
import { loansApi } from './loans'

interface Call { url: string; method: string; body: unknown }

async function signedIn(answer: (url: string, method: string) => Response) {
  const calls: Call[] = []
  const fetchFn = vi.fn(async (input: RequestInfo | URL, init: RequestInit = {}) => {
    const url = String(input)
    if (url.endsWith('/v1/staff/auth/login')) {
      return Response.json({ access_token: 'tok', token_type: 'Bearer', expires_in: 900, refresh_token: 'r' })
    }
    const method = init.method ?? 'GET'
    calls.push({ url, method, body: init.body ? JSON.parse(String(init.body)) : undefined })
    return answer(url, method)
  })
  const client = new ApiClient({ baseUrl: 'http://gw', fetch: fetchFn as unknown as typeof fetch })
  await client.login('loans@bank.test', 'pw')
  return { api: loansApi(client), calls }
}

describe('loans API', () => {
  beforeEach(() => sessionStorage.clear())

  it('asks for a quote in minor units', async () => {
    const { api, calls } = await signedIn(() => Response.json({ instalment: 9_167_999 }))
    await api.loanQuote('p1', 100_000_000, 12)
    expect(calls[0].url).toBe('http://gw/v1/staff/loans/quote?product=p1&amount=100000000&term=12')
  })

  it('lists applications by status, and treats a missing list as empty', async () => {
    const { api, calls } = await signedIn(() => Response.json({ applications: null }))
    expect(await api.loanApplications('recommended')).toEqual([])
    expect(calls[0].url).toBe('http://gw/v1/staff/loan-applications?status=recommended')
  })

  it('sends each review step with its reason', async () => {
    const { api, calls } = await signedIn(() => Response.json({ id: 'la1' }))
    await api.reviewLoan('la1', 'recommend', 'Payslips checked')
    await api.reviewLoan('la1', 'reject', 'Too much debt')
    await api.disburseLoan('la1')
    expect(calls[0]).toMatchObject({ url: 'http://gw/v1/staff/loan-applications/la1/recommend', method: 'POST', body: { reason: 'Payslips checked' } })
    expect(calls[1]).toMatchObject({ url: 'http://gw/v1/staff/loan-applications/la1/reject', body: { reason: 'Too much debt' } })
    expect(calls[2]).toMatchObject({ url: 'http://gw/v1/staff/loan-applications/la1/disburse', method: 'POST' })
  })

  it('applies for a customer at the branch', async () => {
    const { api, calls } = await signedIn(() => Response.json({ id: 'la2' }, { status: 201 }))
    const body = { product_id: 'p1', amount: 1, term_months: 3, purpose: 'Stock', monthly_income: 2, repayment_account_id: 'a1' }
    await api.applyForCustomer('c1', body)
    expect(calls[0]).toMatchObject({ url: 'http://gw/v1/staff/customers/c1/loans/applications', method: 'POST', body })
  })

  it('filters the loan book, leaving out empty filters', async () => {
    const { api, calls } = await signedIn(() => Response.json({ loans: [] }))
    await api.loans({ status: 'active', classification: '', branch: 'b1' })
    expect(calls[0].url).toBe('http://gw/v1/staff/loans?status=active&branch=b1')
  })

  it('says whether a counter repayment posted or is on its way', async () => {
    let status = 201
    const { api, calls } = await signedIn(() =>
      Response.json({ id: 'r1', status: status === 201 ? 'posted' : 'posting', amount: 5 }, { status }),
    )
    expect((await api.repayLoan('l1', 5)).pending).toBe(false)
    status = 202
    expect((await api.repayLoan('l1', 5)).pending).toBe(true)
    expect(calls[0]).toMatchObject({ url: 'http://gw/v1/staff/loans/l1/repayments', body: { amount: 5 } })
  })

  it('proposes and confirms a write-off', async () => {
    const { api, calls } = await signedIn(() => Response.json({ id: 'l1' }))
    await api.proposeWriteOff('l1', 'Over a year behind')
    await api.confirmWriteOff('l1')
    expect(calls[0]).toMatchObject({ url: 'http://gw/v1/staff/loans/l1/write-off', body: { reason: 'Over a year behind' } })
    expect(calls[1]).toMatchObject({ url: 'http://gw/v1/staff/loans/l1/write-off/confirm', method: 'POST' })
  })

  it('reads the portfolio for a branch', async () => {
    const { api, calls } = await signedIn(() => Response.json({ classes: [] }))
    await api.loanPortfolio('b1')
    await api.loanPortfolio()
    expect(calls.map((c) => c.url)).toEqual(['http://gw/v1/staff/loans/portfolio?branch=b1', 'http://gw/v1/staff/loans/portfolio'])
  })

  it('keeps field codes, and words rule codes in the portal’s terms', async () => {
    const { api } = await signedIn((url) =>
      url.includes('quote')
        ? Response.json(
            { error: { code: 'validation_failed', message: 'invalid', fields: { amount: 'must be between…' }, field_codes: { amount: 'out_of_range' } } },
            { status: 400 },
          )
        : Response.json({ error: { code: 'recommender_cannot_approve', message: 'server words' } }, { status: 422 }),
    )
    const v = await api.loanQuote('p1', 1, 1).catch((e) => e)
    expect(v).toBeInstanceOf(ApiError)
    expect(v.fieldCodes).toEqual({ amount: 'out_of_range' })
    const r = await api.reviewLoan('la1', 'approve').catch((e) => e)
    expect(errorMessage(r)).toBe(codeMessages.recommender_cannot_approve)
  })

  it('has words for every loan rule the API names', () => {
    for (const code of [
      'recommender_cannot_approve', 'above_approval_limit', 'invalid_application_status', 'customer_not_active',
      'repayment_account_currency', 'account_not_active', 'loan_not_active', 'loan_busy', 'nothing_owed', 'more_than_owed',
      'payoff_amount', 'not_loss', 'no_write_off_proposal', 'own_proposal', 'already_proposed', 'no_open_till', 'insufficient_funds',
    ]) {
      expect(codeMessages[code], code).toBeTruthy()
    }
  })
})
