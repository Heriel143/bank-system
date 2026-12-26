import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../api/client'
import type { LoanApplication } from '../api/types'
import { application, staff } from '../test/loanFixtures'
import { renderAs } from '../test/renderAs'
import { LoanApplicationPage } from './LoanApplicationPage'

const state = vi.hoisted(() => ({ app: null as unknown as LoanApplication }))
const reviewLoan = vi.hoisted(() => vi.fn())

vi.mock('../api', () => ({
  api: {
    loanApplication: vi.fn(async () => state.app),
    reviewLoan,
    disburseLoan: vi.fn(),
    loanQuote: vi.fn(async () => ({ instalment: 2_750_400, total_interest: 3_004_800, total_repaid: 33_004_800, fee: 300_000, net_disbursed: 29_700_000, schedule: [] })),
    customer: vi.fn(async () => ({ customer: { id: 'c1', first_name: 'Amina', last_name: 'Juma', customer_number: 'C0000001', status: 'active', phone: '', occupation: 'Teacher' }, documents: [], reviews: [] })),
    customerAccounts: vi.fn(async () => [{ id: 'a1', account_number: '0010000000017', currency: 'TZS', status: 'active', balance: 100, branch_id: 'b1', product: { name: 'Savings' } }]),
  },
}))
vi.mock('../lib/hooks', () => ({
  useBranches: () => ({ data: [], branchName: () => 'Main Branch' }),
  useStaffNames: () => ({ staffName: (id?: string) => (id === 'officer' ? 'Neema Officer' : '—') }),
}))

const open = (me = staff(['loan_officer'])) => renderAs(me, '/loans/applications/:id', '/loans/applications/la1', <LoanApplicationPage />)
const button = (name: string) => screen.queryByRole('button', { name })

describe('the application page', () => {
  beforeEach(() => {
    reviewLoan.mockReset()
  })

  it('shows a loan officer recommend and decline on a submitted application, with the quote and the repayment account', async () => {
    state.app = application({ status: 'submitted' })
    open()
    expect(await screen.findByRole('button', { name: 'Recommend' })).toBeInTheDocument()
    expect(button('Decline')).toBeInTheDocument()
    expect(button('Approve')).not.toBeInTheDocument()
    expect(await screen.findByText('Repays the loan')).toBeInTheDocument()
    expect(await screen.findByText('TSh 297,000.00')).toBeInTheDocument() // reaches the account
  })

  it('shows a branch manager no recommend button', async () => {
    state.app = application({ status: 'submitted' })
    open(staff(['branch_manager']))
    expect(await screen.findByText('LA0000001')).toBeInTheDocument()
    expect(button('Recommend')).not.toBeInTheDocument()
  })

  it('tells the recommender someone else must approve, and offers no approve button', async () => {
    state.app = application({ status: 'recommended', recommended_by: 's-me', recommended_at: '2026-12-02T09:00:00Z' })
    open()
    expect(await screen.findByText(/You recommended this loan, so someone else/)).toBeInTheDocument()
    expect(button('Approve')).not.toBeInTheDocument()
    expect(button('Reject')).not.toBeInTheDocument()
  })

  it('leaves a loan above the limit to a manager', async () => {
    state.app = application({ status: 'recommended', recommended_by: 'officer', amount: 60_000_000 })
    open()
    expect(await screen.findByText(/waiting for a branch manager/)).toBeInTheDocument()
    expect(screen.getByText(/Recommended by Neema Officer/)).toBeInTheDocument()
    expect(button('Approve')).not.toBeInTheDocument()
  })

  it('lets a manager approve a loan above the limit', async () => {
    state.app = application({ status: 'recommended', recommended_by: 'officer', amount: 60_000_000 })
    reviewLoan.mockResolvedValue({ ...state.app, status: 'approved' })
    open(staff(['branch_manager']))
    await userEvent.click(await screen.findByRole('button', { name: 'Approve' }))
    await screen.findByRole('dialog')
    await userEvent.click(screen.getAllByRole('button', { name: 'Approve' }).at(-1)!)
    expect(reviewLoan).toHaveBeenCalledWith('la1', 'approve', '')
  })

  it('flags an application over the affordability limit', async () => {
    state.app = application({ status: 'submitted', affordable: false, instalment: 40_000_000, monthly_income: 80_000_000 })
    open()
    expect(await screen.findByText(/would take 50% of their monthly income/)).toBeInTheDocument()
  })

  it('needs a reason to decline, and shows the rule refusal in the portal’s words', async () => {
    state.app = application({ status: 'submitted' })
    reviewLoan.mockRejectedValue(new ApiError(422, 'invalid_application_status', 'server words'))
    open()
    await userEvent.click(await screen.findByRole('button', { name: 'Decline' }))
    const dialog = await screen.findByRole('dialog')
    await userEvent.click(screen.getAllByRole('button', { name: 'Decline' }).at(-1)!)
    expect(await screen.findByText('Give a reason')).toBeInTheDocument()
    expect(reviewLoan).not.toHaveBeenCalled()
    await userEvent.type(dialog.querySelector('textarea')!, 'Income not proven')
    await userEvent.click(screen.getAllByRole('button', { name: 'Decline' }).at(-1)!)
    expect(reviewLoan).toHaveBeenCalledWith('la1', 'decline', 'Income not proven')
    expect(await screen.findByText(/moved on since you opened it/)).toBeInTheDocument()
  })
})
