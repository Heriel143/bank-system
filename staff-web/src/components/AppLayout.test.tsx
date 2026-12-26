import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { App as AntApp } from 'antd'
import { render, screen, within } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router'
import { describe, expect, it, vi } from 'vitest'
import type { Role, Staff } from '../api/types'
import { AuthContext } from '../auth/context'
import { RequireRole } from '../auth/guards'
import { AppLayout } from './AppLayout'
import { Toaster } from '../components/ui/sonner'
import { TooltipProvider } from '../components/ui/tooltip'

vi.mock('../lib/hooks', () => ({
  useBranches: () => ({ data: [], branchName: (id?: string | null) => (id ? 'Main Branch' : 'Head office') }),
}))

function staff(roles: Role[]): Staff {
  return {
    id: 's1',
    email: 'x@bank.test',
    full_name: 'Zawadi Kimaro',
    roles,
    branch_id: roles.includes('admin') ? null : 'b1',
    status: 'active',
    must_change_password: false,
    created_at: '',
    updated_at: '',
  }
}

function renderAs(roles: Role[], path = '/') {
  const auth = { status: 'signedIn' as const, me: staff(roles), login: vi.fn(), logout: vi.fn() }
  return render(
    <QueryClientProvider client={new QueryClient()}>
      <AntApp>
        <TooltipProvider>
        <AuthContext.Provider value={auth}>
          <MemoryRouter initialEntries={[path]}>
            <Routes>
              <Route element={<AppLayout />}>
                <Route index element={<p>home</p>} />
                <Route path="approvals" element={<RequireRole roles={['branch_manager']}><p>approvals page</p></RequireRole>} />
              </Route>
            </Routes>
          </MemoryRouter>
        </AuthContext.Provider>
        <Toaster />
        </TooltipProvider>
      </AntApp>
    </QueryClientProvider>,
  )
}

const menuLabels = () =>
  within(screen.getByRole('navigation', { name: 'Main' }))
    .getAllByRole('link')
    .map((el) => el.textContent)

describe('navigation by role', () => {
  it('shows a teller the teller page and hides the managers’ pages', () => {
    renderAs(['teller'])
    expect(menuLabels()).toEqual(['Today', 'Customers', 'Teller', 'Loans'])
    expect(screen.getByText('Main Branch')).toBeInTheDocument()
  })

  it('shows an admin staff and branches', () => {
    renderAs(['admin'])
    expect(menuLabels()).toEqual([
      'Today', 'KYC queue', 'Customers', 'Support', 'Vaults', 'Dormant accounts',
      'Loan applications', 'Loans', 'Loan portfolio', 'Staff', 'Branches', 'Jobs',
    ])
    expect(screen.getByText('Head office')).toBeInTheDocument()
  })

  it('shows a reviewer the transfer reviews and nothing of the branch', () => {
    renderAs(['reviewer'])
    expect(menuLabels()).toEqual(['Today', 'Customers', 'Transfer reviews'])
  })

  it('shows a branch manager approvals and dormant accounts, but not jobs', () => {
    renderAs(['branch_manager'])
    expect(menuLabels()).toEqual([
      'Today', 'KYC queue', 'Customers', 'Support', 'Approvals', 'Vaults', 'Dormant accounts', 'Loan applications', 'Loans', 'Loan portfolio',
    ])
  })

  it('shows a loan officer the loan pages', () => {
    renderAs(['loan_officer'])
    expect(menuLabels()).toEqual(['Today', 'Customers', 'Loan applications', 'Loans', 'Loan portfolio'])
  })

  it('refuses a page to a role it is not for', async () => {
    renderAs(['teller'], '/approvals')
    expect(await screen.findByText('Not for your role')).toBeInTheDocument()
    expect(screen.queryByText('approvals page')).not.toBeInTheDocument()
  })

  it('shows the page to the role it is for', () => {
    renderAs(['branch_manager'], '/approvals')
    expect(screen.getByText('approvals page')).toBeInTheDocument()
  })
})
