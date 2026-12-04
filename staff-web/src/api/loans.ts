import type { ApiClient } from './client'
import type {
  ApplicationStatus,
  CustomerLoans,
  Loan,
  LoanApplication,
  LoanApplicationRequest,
  LoanProduct,
  Payoff,
  Portfolio,
  Quote,
  Repayment,
} from './types'

const enc = encodeURIComponent

export type ReviewStep = 'recommend' | 'decline' | 'approve' | 'reject'

export interface LoanFilter {
  status?: string
  classification?: string
  branch?: string
}

/** loansApi is Phase 4's staff calls: applications and their review, the loan book, repayments and write-offs. */
export function loansApi(client: ApiClient) {
  return {
    loanProducts: () =>
      client.request<{ products: LoanProduct[] }>('/v1/staff/loans/products').then((r) => r.products ?? []),
    loanQuote: (product: string, amount: number, term: number) =>
      client.request<Quote>('/v1/staff/loans/quote', { query: { product, amount, term } }),

    loanApplications: (status?: ApplicationStatus | '') =>
      client
        .request<{ applications: LoanApplication[] }>('/v1/staff/loan-applications', { query: { status } })
        .then((r) => r.applications ?? []),
    loanApplication: (id: string) => client.request<LoanApplication>(`/v1/staff/loan-applications/${enc(id)}`),
    /** A step of review; decline and reject need a reason. */
    reviewLoan: (id: string, step: ReviewStep, reason = '') =>
      client.request<LoanApplication>(`/v1/staff/loan-applications/${enc(id)}/${step}`, {
        method: 'POST',
        body: { reason },
      }),
    /** Disburses an approved application: active at once (201), or on its way to the ledger (202). */
    disburseLoan: (id: string) =>
      client.request<Loan>(`/v1/staff/loan-applications/${enc(id)}/disburse`, { method: 'POST', body: { reason: '' } }),

    applyForCustomer: (customerId: string, body: LoanApplicationRequest) =>
      client.request<LoanApplication>(`/v1/staff/customers/${enc(customerId)}/loans/applications`, {
        method: 'POST',
        body,
      }),
    customerLoans: (customerId: string) =>
      client.request<CustomerLoans>(`/v1/staff/customers/${enc(customerId)}/loans`).then((r) => ({
        applications: r.applications ?? [],
        loans: r.loans ?? [],
      })),

    loans: (filter: LoanFilter = {}) =>
      client.request<{ loans: Loan[] }>('/v1/staff/loans', { query: { ...filter } }).then((r) => r.loans ?? []),
    loan: (id: string) => client.request<Loan>(`/v1/staff/loans/${enc(id)}`),
    loanPayoff: (id: string) => client.request<Payoff>(`/v1/staff/loans/${enc(id)}/payoff`),
    /** Cash at the counter, through the teller's open till. */
    repayLoan: async (id: string, amount: number) => {
      const { status, data } = await client.requestWithStatus<Repayment>(`/v1/staff/loans/${enc(id)}/repayments`, {
        method: 'POST',
        body: { amount },
      })
      return { pending: status === 202 || data.status !== 'posted', repayment: data }
    },
    proposeWriteOff: (id: string, reason: string) =>
      client.request<Loan>(`/v1/staff/loans/${enc(id)}/write-off`, { method: 'POST', body: { reason } }),
    confirmWriteOff: (id: string) =>
      client.request<Loan>(`/v1/staff/loans/${enc(id)}/write-off/confirm`, { method: 'POST' }),

    loanPortfolio: (branch?: string) => client.request<Portfolio>('/v1/staff/loans/portfolio', { query: { branch } }),
  }
}
