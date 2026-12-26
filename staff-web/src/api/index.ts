import { ApiClient } from './client'
import { loansApi } from './loans'
import { moneyApi } from './money'
import { supportApi } from './support'
import type {
  Account,
  Branch,
  BranchDetails,
  CashTransaction,
  Customer,
  CustomerPage,
  CustomerView,
  Dashboard,
  EntryPage,
  Product,
  Role,
  Staff,
  Till,
  Vault,
} from './types'

export { ApiClient, ApiError } from './client'

export const client = new ApiClient({ baseUrl: import.meta.env.VITE_API_URL ?? '' })

const enc = encodeURIComponent

export type KycAction = 'approve' | 'reject' | 'request-info'
export type RiskRating = 'low' | 'medium' | 'high'

/** A cash movement: posted at once (201), or waiting for a manager (202). */
export interface CashResult {
  pending: boolean
  transaction: CashTransaction
}

async function cash(path: string, body: unknown): Promise<CashResult> {
  const { status, data } = await client.requestWithStatus<CashTransaction>(path, { method: 'POST', body })
  return { pending: status === 202 || data.status === 'pending_approval', transaction: data }
}

export const api = {
  ...moneyApi(client),
  ...loansApi(client),
  ...supportApi(client),

  me: () => client.request<Staff>('/v1/staff/auth/me'),
  dashboard: () => client.request<Dashboard>('/v1/staff/dashboard'),

  branches: () => client.request<{ branches: Branch[] }>('/v1/staff/branches').then((r) => r.branches),
  createBranch: (body: BranchDetails & { code: string }) =>
    client.request<Branch>('/v1/staff/branches', { method: 'POST', body }),
  updateBranch: (id: string, body: BranchDetails & { status: string }) =>
    client.request<Branch>(`/v1/staff/branches/${enc(id)}`, { method: 'PATCH', body }),

  customers: (params: { status?: string; q?: string; cursor?: string; limit?: number }) =>
    client.request<CustomerPage>('/v1/staff/customers', { query: params }),
  customer: (id: string) => client.request<CustomerView>(`/v1/staff/customers/${enc(id)}`),
  documentBlob: (customerId: string, docId: string) =>
    client.blob(`/v1/staff/customers/${enc(customerId)}/documents/${enc(docId)}`),
  decideKyc: (id: string, action: KycAction, body: { reason?: string; risk_rating?: RiskRating }) =>
    client.request<Customer>(`/v1/staff/customers/${enc(id)}/kyc/${action}`, { method: 'POST', body }),
  setCustomerStatus: (id: string, change: 'suspend' | 'reactivate', reason: string) =>
    client.request<Customer>(`/v1/staff/customers/${enc(id)}/${change}`, { method: 'POST', body: { reason } }),

  products: () => client.request<{ products: Product[] }>('/v1/staff/products').then((r) => r.products),
  customerAccounts: (id: string) =>
    client.request<{ accounts: Account[] }>(`/v1/staff/customers/${enc(id)}/accounts`).then((r) => r.accounts),
  openAccount: (customerId: string, productId: string) =>
    client.request<Account>(`/v1/staff/customers/${enc(customerId)}/accounts`, {
      method: 'POST',
      body: { product_id: productId },
    }),
  accountByNumber: (number: string) => client.request<Account>('/v1/staff/accounts', { query: { number } }),
  account: (id: string) => client.request<Account>(`/v1/staff/accounts/${enc(id)}`),
  accountHistory: (id: string, cursor?: string) =>
    client.request<EntryPage>(`/v1/staff/accounts/${enc(id)}/transactions`, { query: { cursor, limit: 20 } }),
  changeAccount: (id: string, change: 'freeze' | 'unfreeze' | 'close', reason: string) =>
    client.request<Account>(`/v1/staff/accounts/${enc(id)}/${change}`, { method: 'POST', body: { reason } }),

  tills: () => client.request<{ tills: Till[] }>('/v1/staff/tills').then((r) => r.tills),
  closedTills: () => client.request<{ tills: Till[] }>('/v1/staff/tills/closed').then((r) => r.tills),
  openTill: (currency: string) => client.request<Till>('/v1/staff/tills', { method: 'POST', body: { currency } }),
  requestFloat: (currency: string, amount: number, note: string) =>
    client.request<CashTransaction>('/v1/staff/tills/float', { method: 'POST', body: { currency, amount, note } }),
  returnCash: (currency: string, amount: number, note: string) =>
    client.request<CashTransaction>('/v1/staff/tills/return', { method: 'POST', body: { currency, amount, note } }),
  closeTill: (id: string, countedAmount: number) =>
    client.request<Till>(`/v1/staff/tills/${enc(id)}/close`, {
      method: 'POST',
      body: { counted_amount: countedAmount },
    }),
  tillTransactions: (id: string) =>
    client
      .request<{ transactions: CashTransaction[] }>(`/v1/staff/tills/${enc(id)}/transactions`)
      .then((r) => r.transactions),
  deposit: (accountId: string, amount: number, note: string) =>
    cash('/v1/staff/cash/deposit', { account_id: accountId, amount, note }),
  withdraw: (accountId: string, amount: number, note: string) =>
    cash('/v1/staff/cash/withdrawal', { account_id: accountId, amount, note }),

  approvals: () =>
    client.request<{ approvals: CashTransaction[] }>('/v1/staff/approvals').then((r) => r.approvals),
  approve: (id: string) => client.request<CashTransaction>(`/v1/staff/approvals/${enc(id)}/approve`, { method: 'POST' }),
  reject: (id: string, reason: string) =>
    client.request<CashTransaction>(`/v1/staff/approvals/${enc(id)}/reject`, { method: 'POST', body: { reason } }),

  vaults: () => client.request<{ vaults: Vault[] }>('/v1/staff/vaults').then((r) => r.vaults),
  vaultCashIn: (branchId: string, currency: string, amount: number, note: string) =>
    client.request<CashTransaction>('/v1/staff/vaults/cash-in', {
      method: 'POST',
      body: { branch_id: branchId, currency, amount, note },
    }),

  /** Every member of staff's name, for showing who did what. */
  directory: () =>
    client.request<{ staff: { id: string; full_name: string }[] }>('/v1/staff/directory').then((r) => r.staff),
  staff: () => client.request<{ staff: Staff[] }>('/v1/staff/users').then((r) => r.staff),
  createStaff: (body: { email: string; full_name: string; roles: Role[]; branch_id: string | null }) =>
    client.request<{ staff: Staff; temporary_password: string }>('/v1/staff/users', { method: 'POST', body }),
  updateStaff: (id: string, body: { roles?: Role[]; branch_id?: string | null; status?: string }) =>
    client.request<Staff>(`/v1/staff/users/${enc(id)}`, { method: 'PATCH', body }),
  resetStaffPassword: (id: string) =>
    client.request<{ temporary_password: string }>(`/v1/staff/users/${enc(id)}/reset-password`, { method: 'POST' }),
}
