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

// Phase 3: transfers, month-end, statements, jobs.

export type RiskReason = 'large_amount' | 'new_recipient' | 'new_wallet' | 'velocity_amount' | 'velocity_unknown'

export interface Transfer {
  id: string
  from_account_id: string
  from_account_number?: string
  to_account_id: string
  to_account_number?: string
  /** Masked, like "Amina J.". */
  to_name?: string
  amount: number
  fee: number
  currency: string
  note?: string
  status: 'pending_review' | 'posting' | 'posted' | 'rejected' | 'failed'
  /** Usually a RiskReason; the backend may add rules the portal doesn't know yet. */
  risk_reasons?: string[]
  decision_reason?: string
  failure_reason?: string
  reviewer_staff_id?: string
  created_at: string
  posted_at?: string
}

/** A month-end charge: interest paid (less tax), or a monthly fee. */
export interface Charge {
  id: string
  /** YYYY-MM */
  period: string
  kind: 'interest' | 'monthly_fee'
  gross: number
  tax: number
  net: number
  status: 'posting' | 'posted' | 'unpaid' | 'skipped' | 'failed'
  failure_reason?: string
  posted_at?: string
}

export interface StatementLine {
  description: string
  /** Signed: money in is positive. */
  amount: number
  balance: number
  at: string
}

export interface Statement {
  bank_name: string
  customer_name: string
  customer_number: string
  account_number: string
  product_name: string
  branch_name: string
  currency: string
  month: string
  from: string
  to: string
  opening: number
  money_in: number
  money_out: number
  closing: number
  lines: StatementLine[]
  truncated?: boolean
  generated_at: string
}

export type StatementFormat = 'pdf' | 'csv'

export type JobName = 'accrue-interest' | 'month-end' | 'dormancy' | 'loan-collections'

export interface JobRun {
  id: number
  job: string
  slot: string
  status: string
  summary?: Record<string, unknown>
  started_at: string
  finished_at?: string
}

export interface JobResult {
  job: string
  result: unknown
}

// Phase 4: loans.

export interface LoanProduct {
  id: string
  code: string
  name: string
  currency: string
  annual_rate_bps: number
  min_amount: number
  max_amount: number
  min_term_months: number
  max_term_months: number
  processing_fee_bps: number
  /** A month, on what's overdue. */
  penalty_bps: number
  grace_days: number
  /** Above it, only a branch manager approves. */
  approval_limit: number
}

export interface ScheduledInstalment {
  number: number
  /** RFC 3339, a business date. */
  due_date: string
  principal: number
  interest: number
  payment: number
  /** Principal still owed after it. */
  balance: number
}

export interface Quote {
  product: LoanProduct
  amount: number
  term_months: number
  instalment: number
  total_interest: number
  total_repaid: number
  /** Taken from the money disbursed. */
  fee: number
  net_disbursed: number
  schedule: ScheduledInstalment[]
}

export type ApplicationStatus =
  | 'submitted'
  | 'recommended'
  | 'declined'
  | 'approved'
  | 'rejected'
  | 'disbursed'
  | 'cancelled'

export interface LoanApplication {
  id: string
  number: string
  customer_id: string
  customer_name?: string
  customer_number?: string
  product: LoanProduct
  branch_id: string
  amount: number
  term_months: number
  purpose: string
  monthly_income: number
  repayment_account_id: string
  channel: string
  instalment: number
  existing_instalments: number
  affordable: boolean
  status: ApplicationStatus
  recommended_by?: string
  recommend_reason?: string
  recommended_at?: string
  decided_by?: string
  decision_reason?: string
  decided_at?: string
  /** Once disbursed. */
  loan_id?: string
  created_at: string
}

export type LoanStatus = 'disbursing' | 'active' | 'closed' | 'written_off' | 'failed'

export type LoanClass = 'current' | 'especially_mentioned' | 'substandard' | 'doubtful' | 'loss'

export interface InstalmentLine {
  number: number
  /** YYYY-MM-DD */
  due_date: string
  principal: number
  interest: number
  penalty: number
  payment: number
  paid_principal: number
  paid_interest: number
  paid_penalty: number
  owed: number
  status: 'due' | 'overdue' | 'paid'
}

export interface LoanPosting {
  id: string
  kind: 'disbursement' | 'interest' | 'penalty' | 'repayment' | 'provision' | 'write_off'
  amount: number
  /** For a repayment: auto, app or branch. */
  source: string
  instalment?: number
  status: string
  failure_reason?: string
  created_at: string
  posted_at?: string
}

export interface Loan {
  id: string
  number: string
  application_id: string
  customer_id: string
  customer_name?: string
  customer_number?: string
  branch_id: string
  product: LoanProduct
  principal: number
  fee: number
  annual_rate_bps: number
  term_months: number
  instalment: number
  repayment_account_id: string
  status: LoanStatus
  days_in_arrears: number
  classification: LoanClass
  /** What the ledger says is owed now. */
  outstanding: number
  principal_outstanding: number
  /** Charged and unpaid. */
  overdue: number
  next_due?: InstalmentLine
  schedule?: InstalmentLine[]
  postings?: LoanPosting[]
  disbursed_at?: string
  closed_at?: string
  write_off_proposed_by?: string
  written_off_at?: string
}

export interface CustomerLoans {
  applications: LoanApplication[]
  loans: Loan[]
}

export interface Payoff {
  loan_id: string
  /** YYYY-MM-DD */
  as_of: string
  overdue: number
  principal_outstanding: number
  accrued_interest: number
  amount: number
}

export interface Repayment extends LoanPosting {
  allocation?: { lines?: { number: number; penalty?: number; interest?: number; principal?: number }[]; prepay?: number }
}

export interface ClassBook {
  classification: LoanClass
  loans: number
  outstanding: number
  provision_bps: number
  provision: number
}

export interface Portfolio {
  branch_id?: string
  classes: ClassBook[]
  loans: number
  outstanding: number
  provision: number
  par30: number
  par30_bps: number
  /** In the books: head office only. */
  allowance?: number
  provisioned_for?: string
}

export interface LoanApplicationRequest {
  product_id: string
  amount: number
  term_months: number
  purpose: string
  monthly_income: number
  repayment_account_id: string
}

// Support: cases a customer opened from BOT's chat (Phase 5e's assistant service).

export type CaseStatus = 'open' | 'answered' | 'closed'
export type ChatRole = 'customer' | 'assistant' | 'staff' | 'system'

/** Something BOT Assistant showed in the chat: core's own JSON for a loan, card, payment, transaction or account. */
export interface ChatCard {
  kind: 'loan' | 'card' | 'payment' | 'transaction' | 'account' | string
  id: string
  data: Record<string, unknown>
}

/** A button BOT Assistant suggested; the app opens its own screen for it. */
export interface ChatAction {
  kind: string
  target?: string
}

export interface ChatMessage {
  id: string
  role: ChatRole
  text: string
  cards: ChatCard[] | null
  actions: ChatAction[] | null
  /** The member of staff who replied, for role staff. */
  staff_name?: string
  at: string
}

export interface SupportCase {
  id: string
  conversation_id: string
  customer_id: string
  status: CaseStatus
  subject: string
  opened_at: string
  updated_at: string
  closed_at: string | null
  /** "customer", or the ID of the member of staff who closed it. */
  closed_by?: string
  locale?: string
  /** The whole chat: on one case only. */
  messages?: ChatMessage[]
}
