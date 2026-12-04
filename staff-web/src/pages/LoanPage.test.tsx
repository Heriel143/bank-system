import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../api/client'
import type { Loan } from '../api/types'
import { loan, staff } from '../test/loanFixtures'
import { renderAs } from '../test/renderAs'
import { LoanPage } from './LoanPage'

const state = vi.hoisted(() => ({ loan: null as unknown as Loan }))
const repayLoan = vi.hoisted(() => vi.fn())
const proposeWriteOff = vi.hoisted(() => vi.fn())

vi.mock('../api', () => ({
  api: {
    loan: vi.fn(async () => state.loan),
    loanPayoff: vi.fn(async () => ({ loan_id: 'l1', as_of: '2026-12-04', overdue: 10_500_000, principal_outstanding: 10_150_000, accrued_interest: 15_000, amount: 20_665_000 })),
    account: vi.fn(async () => ({ id: 'a1', account_number: '0010000000017' })),
    customer: vi.fn(async () => ({ customer: { id: 'c1', first_name: 'Amina', last_name: 'Juma', customer_number: 'C0000001' }, documents: [], reviews: [] })),
    repayLoan,
    proposeWriteOff,
    confirmWriteOff: vi.fn(),
  },
}))
vi.mock('../lib/hooks', () => ({
  useBranches: () => ({ data: [], branchName: () => 'Main Branch' }),
  useStaffNames: () => ({ staffName: () => 'Baraka Manager' }),
}))

const open = (roles: Parameters<typeof staff>[0]) => renderAs(staff(roles), '/loans/:id', '/loans/l1', <LoanPage />)

describe('the loan page', () => {
  beforeEach(() => {
    repayLoan.mockReset()
    state.loan = loan()
  })

  it('shows the schedule with paid, overdue and due instalments, penalties and the payoff', async () => {
    open(['loan_officer'])
    const overdue = (await screen.findAllByText('Overdue')).map((el) => el.closest('tr')).find(Boolean)!
    expect(within(overdue).getByText('TSh 2,000.00')).toBeInTheDocument() // the penalty
    expect(screen.getAllByText('Paid').length).toBeGreaterThan(1) // the column, and instalment 1
    expect(screen.getAllByText('Due').length).toBeGreaterThan(0)
    expect(await screen.findByText('TSh 206,650.00')).toBeInTheDocument() // clears the loan
    expect(screen.getByText('0010000000017')).toBeInTheDocument()
  })

  it('offers a repayment only to a teller', async () => {
    open(['loan_officer'])
    expect(await screen.findByText('LN0000001')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Take repayment' })).not.toBeInTheDocument()
    expect(screen.getByText('Application')).toBeInTheDocument()
  })

  it('does not link a teller to the application, which they may not open', async () => {
    open(['teller'])
    expect(await screen.findByRole('button', { name: 'Take repayment' })).toBeInTheDocument()
    expect(screen.queryByText('Application')).not.toBeInTheDocument()
  })

  it('lets a teller take cash, refusing more than the payoff', async () => {
    repayLoan.mockResolvedValue({ pending: false, repayment: { amount: 10_500_000, status: 'posted' } })
    open(['teller'])
    await userEvent.click(await screen.findByRole('button', { name: 'Take repayment' }))
    const amount = await screen.findByLabelText('Amount received')
    await userEvent.type(amount, '300000')
    await userEvent.click(screen.getAllByRole('button', { name: 'Take repayment' }).at(-1)!)
    expect(await screen.findByText(/No more than the payoff/)).toBeInTheDocument()
    expect(repayLoan).not.toHaveBeenCalled()
    await userEvent.click(screen.getByRole('button', { name: 'Overdue' }))
    await userEvent.click(screen.getAllByRole('button', { name: 'Take repayment' }).at(-1)!)
    expect(repayLoan).toHaveBeenCalledWith('l1', 10_500_000)
    expect(await screen.findByText('Repaid TSh 105,000.00')).toBeInTheDocument()
  })

  it('says to open a till when the teller has none', async () => {
    repayLoan.mockRejectedValue(new ApiError(422, 'no_open_till', 'open a till in this currency first'))
    open(['teller'])
    await userEvent.click(await screen.findByRole('button', { name: 'Take repayment' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Overdue' }))
    await userEvent.click(screen.getAllByRole('button', { name: 'Take repayment' }).at(-1)!)
    expect(await screen.findByText(/Open a TZS till first/)).toBeInTheDocument()
  })

  it('lets a branch manager propose writing off a loss loan', async () => {
    state.loan = loan({ classification: 'loss', days_in_arrears: 400 })
    proposeWriteOff.mockResolvedValue(state.loan)
    open(['branch_manager'])
    await userEvent.click(await screen.findByRole('button', { name: 'Propose write-off' }))
    await userEvent.type(await screen.findByLabelText('Reason'), 'Every effort made')
    await userEvent.click(screen.getAllByRole('button', { name: 'Propose write-off' }).at(-1)!)
    expect(proposeWriteOff).toHaveBeenCalledWith('l1', 'Every effort made')
  })

  it('offers no write-off on a loan that is not loss', async () => {
    open(['branch_manager'])
    expect(await screen.findByText('LN0000001')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Propose write-off' })).not.toBeInTheDocument()
  })

  it('lets an admin confirm a proposed write-off, and shows a manager it is waiting', async () => {
    state.loan = loan({ classification: 'loss', write_off_proposed_by: 'm1' })
    const { unmount } = open(['admin'])
    expect(await screen.findByRole('button', { name: 'Confirm write-off' })).toBeInTheDocument()
    unmount()
    open(['branch_manager'])
    expect(await screen.findByText(/proposed by Baraka Manager: waiting for an admin/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Confirm write-off' })).not.toBeInTheDocument()
  })
})
