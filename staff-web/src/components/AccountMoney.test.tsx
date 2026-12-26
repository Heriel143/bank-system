import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { App as AntApp } from 'antd'
import { describe, expect, it, vi } from 'vitest'
import type { Account, Charge } from '../api/types'
import { AccountMoney } from './AccountMoney'
import { Toaster } from '../components/ui/sonner'
import { TooltipProvider } from '../components/ui/tooltip'

const charges: Charge[] = [
  { id: 'c2', period: '2026-11', kind: 'monthly_fee', gross: 200_000, tax: 0, net: 200_000, status: 'unpaid', failure_reason: 'insufficient funds' },
  { id: 'c1', period: '2026-11', kind: 'interest', gross: 10_000, tax: 1_000, net: 9_000, status: 'posted', posted_at: '2026-12-01T00:30:00+03:00' },
]

vi.mock('../api', () => ({
  api: {
    accountCharges: vi.fn(async () => charges),
    statement: vi.fn(async (_id: string, month: string) => ({
      month, currency: 'TZS', opening: 0, money_in: 500_000, money_out: 0, closing: 500_000,
      product_name: 'Savings Account', branch_name: 'Main Branch', generated_at: '2026-12-04T10:00:00Z',
      lines: [{ description: 'Cash deposit at Main Branch', amount: 500_000, balance: 500_000, at: '2026-12-02T09:00:00Z' }],
    })),
    statementFile: vi.fn(),
  },
}))

const account = {
  id: 'a1', account_number: '0010000000017', currency: 'TZS', status: 'active', opened_at: '2026-10-10T09:00:00Z',
  product: { name: 'Savings Account' },
} as Account

function renderPanel() {
  return render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <AntApp>
        <TooltipProvider>
        <AccountMoney accounts={[account]} />
        <Toaster />
        </TooltipProvider>
      </AntApp>
    </QueryClientProvider>,
  )
}

describe('statements, interest and fees', () => {
  it('shows this month’s statement on screen', async () => {
    renderPanel()
    expect(await screen.findByText('Cash deposit at Main Branch')).toBeInTheDocument()
    expect(screen.getAllByText('TSh 5,000.00').length).toBeGreaterThan(0)
  })

  it('flags an unpaid monthly fee', async () => {
    renderPanel()
    await userEvent.click(screen.getByRole('tab', { name: 'Interest and fees' }))
    expect(await screen.findByText(/1 monthly fee unpaid/)).toBeInTheDocument()
    const unpaidRow = screen.getByText('Unpaid').closest('tr')!
    expect(within(unpaidRow).getByText('Monthly fee')).toBeInTheDocument()
    // Interest shows its withholding tax.
    const interestRow = screen.getByText('Interest').closest('tr')!
    expect(within(interestRow).getByText('TSh 10.00')).toBeInTheDocument()
  })
})
