import type { ApiClient } from './client'
import type { Account, Charge, JobName, JobResult, JobRun, Statement, StatementFormat, Transfer } from './types'

const enc = encodeURIComponent

/** moneyApi is Phase 3's staff calls: transfer reviews, month-end, statements, dormancy and jobs. */
export function moneyApi(client: ApiClient) {
  return {
    /** Customer transfers held by the risk rules, for a reviewer. */
    transferReviews: () =>
      client.request<{ transfers: Transfer[] }>('/v1/staff/transfers/reviews').then((r) => r.transfers ?? []),
    approveTransfer: (id: string, reason = '') =>
      client.request<Transfer>(`/v1/staff/transfers/${enc(id)}/approve`, { method: 'POST', body: { reason } }),
    rejectTransfer: (id: string, reason: string) =>
      client.request<Transfer>(`/v1/staff/transfers/${enc(id)}/reject`, { method: 'POST', body: { reason } }),

    /** An account's interest and monthly fees, newest first. */
    accountCharges: (id: string) =>
      client.request<{ charges: Charge[] }>(`/v1/staff/accounts/${enc(id)}/charges`).then((r) => r.charges ?? []),
    statement: (id: string, month: string) =>
      client.request<Statement>(`/v1/staff/accounts/${enc(id)}/statement`, { query: { month, format: 'json' } }),
    /** A statement as a file: sent with the token, so fetched as a blob rather than linked. */
    statementFile: (id: string, month: string, format: StatementFormat) =>
      client.blob(`/v1/staff/accounts/${enc(id)}/statement`, { month, format }),

    dormantAccounts: () =>
      client.request<{ accounts: Account[] }>('/v1/staff/accounts/dormant').then((r) => r.accounts ?? []),
    reactivateAccount: (id: string, reason: string) =>
      client.request<Account>(`/v1/staff/accounts/${enc(id)}/reactivate`, { method: 'POST', body: { reason } }),

    jobRuns: () => client.request<{ runs: JobRun[] }>('/v1/staff/jobs').then((r) => r.runs ?? []),
    /** Runs a job now; asOf (RFC 3339) only in development, or the server answers 422 no_time_travel. */
    runJob: (name: JobName, asOf?: string) =>
      client.request<JobResult>(`/v1/staff/jobs/${enc(name)}/run`, {
        method: 'POST',
        body: asOf ? { as_of: asOf } : {},
      }),
  }
}
