// The gateway's JSON, as the backend's handlers write it.

export type Role = 'admin' | 'branch_manager' | 'teller' | 'kyc_officer' | 'loan_officer' | 'reviewer'

export const allRoles: Role[] = ['admin', 'branch_manager', 'teller', 'kyc_officer', 'loan_officer', 'reviewer']

export interface Tokens {
  access_token: string
  token_type: string
  expires_in: number
  refresh_token: string
}

export interface Staff {
  id: string
  email: string
  full_name: string
  roles: Role[]
  branch_id: string | null
  status: string
  must_change_password: boolean
  created_at: string
  updated_at: string
}

export interface Branch {
  id: string
  code: string
  name: string
  region: string
  district: string
  address: string
  phone: string
  status: string
  created_at: string
  updated_at: string
}

export interface BranchDetails {
  name: string
  region: string
  district: string
  address: string
  phone: string
}

export type CustomerStatus = 'pending_kyc' | 'kyc_submitted' | 'active' | 'rejected' | 'suspended' | 'closed'

export interface Customer {
  id: string
  customer_number: string
  user_id: string
  first_name: string
  middle_name: string
  last_name: string
  date_of_birth: string
  gender: string
  phone: string
  nationality: string
  nida_number?: string
  region: string
  district: string
  street: string
  occupation: string
  home_branch_id: string
  status: CustomerStatus
  risk_rating?: string
  kyc_submitted_at?: string
  created_at: string
  updated_at: string
}

export interface CustomerPage {
  customers: Customer[]
  next_cursor?: string
}

export interface KycDocument {
  id: string
  doc_type: string
  content_type: string
  size_bytes: number
  sha256: string
  uploaded_at: string
}

export interface Review {
  id: string
  decision: string
  reason?: string
  risk_rating?: string
  reviewer_staff_id: string
  decided_at: string
}

export interface CustomerView {
  customer: Customer
  documents: KycDocument[]
  reviews: Review[]
}

export interface Product {
  id: string
  code: string
  name: string
  type: string
  currency: string
  min_balance: number
  daily_withdrawal_limit: number
  interest_rate_bps: number
}

export interface Account {
  id: string
  account_number: string
  customer_id: string
  product: Product
  branch_id: string
  currency: string
  status: string
  balance?: number
  opened_channel: string
  opened_at: string
  closed_at?: string
}

export interface Entry {
  id: number
  description: string
  direction: 'credit' | 'debit'
  amount: number
  currency: string
  at: string
}

export interface EntryPage {
  entries: Entry[]
  next_cursor?: string
}

export type CashKind =
  | 'deposit'
  | 'withdrawal'
  | 'vault_to_till'
  | 'till_to_vault'
  | 'vault_cash_in'
  | 'till_shortage'
  | 'till_overage'

export interface CashTransaction {
  id: string
  kind: CashKind
  branch_id: string
  account_id?: string
  /** In the approvals list. */
  account_number?: string
  till_id?: string
  amount: number
  currency: string
  status: 'pending_approval' | 'posting' | 'posted' | 'rejected' | 'failed'
  note?: string
  failure_reason?: string
  maker_staff_id: string
  checker_staff_id?: string
  created_at: string
  posted_at?: string
}

export interface Till {
  id: string
  teller_staff_id: string
  branch_id: string
  currency: string
  status: string
  balance?: number
  opened_at: string
  counted_amount?: number
  expected_amount?: number
  variance?: number
  closed_at?: string
}

export interface Vault {
  branch_id: string
  currency: string
  balance: number
}

export interface Dashboard {
  kyc_waiting: number
  approvals_waiting: number
  active_customers: number
  open_accounts: number
  open_tills: number
}
