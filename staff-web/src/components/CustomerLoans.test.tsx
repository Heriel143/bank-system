import { screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import type { Customer } from '../api/types'
import { application, loan, staff } from '../test/loanFixtures'
import { renderAs } from '../test/renderAs'
import { CustomerLoans } from './CustomerLoans'

vi.mock('../api', () => ({
  api: {
    customerLoans: vi.fn(async () => ({
      loans: [loan()],
      applications: [application({ id: 'la2', number: 'LA0000002', status: 'submitted' }), application({ status: 'disbursed' })],
    })),
  },
}))

const customer = { id: 'c1', first_name: 'Amina', last_name: 'Juma', status: 'active' } as Customer
const open = (roles: Parameters<typeof staff>[0], c = customer) =>
  renderAs(staff(roles), '/', '/', <CustomerLoans customer={c} />)

describe('a customer’s loans', () => {
  it('lets a loan officer apply, and lists loans and open applications', async () => {
    open(['loan_officer'])
    expect(await screen.findByRole('link', { name: 'LN0000001' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Apply for a loan' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'LA0000002' })).toBeInTheDocument()
    // The disbursed application shows as its loan.
    expect(screen.queryByText('LA0000001')).not.toBeInTheDocument()
  })

  it('offers no application to other roles, nor for a customer who is not active', async () => {
    open(['branch_manager'])
    expect(await screen.findByRole('link', { name: 'LN0000001' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Apply for a loan' })).not.toBeInTheDocument()
  })

  it('shows a teller the application number without a link they could not open', async () => {
    open(['teller'])
    expect(await screen.findByText('LA0000002')).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: 'LA0000002' })).not.toBeInTheDocument()
  })

  it('offers no application for a suspended customer', async () => {
    open(['loan_officer'], { ...customer, status: 'suspended' })
    expect(await screen.findByRole('link', { name: 'LN0000001' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Apply for a loan' })).not.toBeInTheDocument()
  })
})
