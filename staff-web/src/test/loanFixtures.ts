import type { Loan, LoanApplication, LoanProduct, Role, Staff } from '../api/types'

export const salary: LoanProduct = {
  id: 'p-salary', code: 'SALARY', name: 'Salary Loan', currency: 'TZS', annual_rate_bps: 1800,
  min_amount: 10_000_000, max_amount: 1_000_000_000, min_term_months: 3, max_term_months: 36,
  processing_fee_bps: 100, penalty_bps: 200, grace_days: 3, approval_limit: 50_000_000,
}

export function application(over: Partial<LoanApplication> = {}): LoanApplication {
  return {
    id: 'la1', number: 'LA0000001', customer_id: 'c1', customer_name: 'Amina Juma', customer_number: 'C0000001',
    product: salary, branch_id: 'b1', amount: 30_000_000, term_months: 12, purpose: 'School fees',
    monthly_income: 80_000_000, repayment_account_id: 'a1', channel: 'app', instalment: 2_750_400,
    existing_instalments: 0, affordable: true, status: 'submitted', created_at: '2026-12-01T09:00:00Z',
    ...over,
  }
}

export function loan(over: Partial<Loan> = {}): Loan {
  return {
    id: 'l1', number: 'LN0000001', application_id: 'la1', customer_id: 'c1', customer_name: 'Amina Juma',
    customer_number: 'C0000001', branch_id: 'b1', product: salary, principal: 30_000_000, fee: 300_000,
    annual_rate_bps: 1800, term_months: 3, instalment: 10_300_000, repayment_account_id: 'a1', status: 'active',
    days_in_arrears: 5, classification: 'current', outstanding: 20_500_000, principal_outstanding: 20_000_000,
    overdue: 10_500_000,
    schedule: [
      { number: 1, due_date: '2026-11-04', principal: 9_850_000, interest: 450_000, penalty: 0, payment: 10_300_000,
        paid_principal: 9_850_000, paid_interest: 450_000, paid_penalty: 0, owed: 0, status: 'paid' },
      { number: 2, due_date: '2026-12-01', principal: 10_000_000, interest: 300_000, penalty: 200_000, payment: 10_500_000,
        paid_principal: 0, paid_interest: 0, paid_penalty: 0, owed: 10_500_000, status: 'overdue' },
      { number: 3, due_date: '2027-01-04', principal: 10_150_000, interest: 150_000, penalty: 0, payment: 10_300_000,
        paid_principal: 0, paid_interest: 0, paid_penalty: 0, owed: 10_300_000, status: 'due' },
    ],
    postings: [
      { id: 'p1', kind: 'disbursement', amount: 30_000_000, source: '', status: 'posted', created_at: '2026-10-04T09:00:00Z' },
      { id: 'p2', kind: 'penalty', amount: 200_000, source: '', instalment: 2, status: 'posted', created_at: '2026-12-04T06:00:00Z' },
    ],
    disbursed_at: '2026-10-04T09:00:00Z',
    ...over,
  }
}

export function staff(roles: Role[], id = 's-me'): Staff {
  return {
    id, email: 'me@bank.test', full_name: 'Me', roles, branch_id: roles.includes('admin') ? null : 'b1',
    status: 'active', must_change_password: false, created_at: '', updated_at: '',
  }
}
