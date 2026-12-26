import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { staff } from '../test/loanFixtures'
import { renderAs } from '../test/renderAs'
import { supportCase } from '../test/supportFixtures'
import { SupportQueuePage } from './SupportQueuePage'

const supportCases = vi.hoisted(() => vi.fn())

vi.mock('../api', () => ({
  api: {
    supportCases,
  },
}))

const open = (path = '/support') => renderAs(staff(['branch_manager']), '/support', path, <SupportQueuePage />)

describe('the support queue', () => {
  beforeEach(() => {
    supportCases.mockReset()
    supportCases.mockResolvedValue([
      supportCase({ id: 'sc1', status: 'open', subject: 'When is my next instalment?' }),
      supportCase({ id: 'sc2', status: 'answered', subject: 'Card declined abroad' }),
      supportCase({ id: 'sc3', status: 'closed', subject: 'Statement for the embassy' }),
    ])
  })

  it('lists every case as the backend orders it, waiting first, with the customer and a way in', async () => {
    open()
    const first = (await screen.findByText('When is my next instalment?')).closest('tr')!
    expect(supportCases).toHaveBeenCalledWith('')
    const rows = screen.getAllByRole('row').slice(1)
    expect(rows.map((r) => within(r).getAllByRole('cell')[0].textContent)).toEqual([
      'When is my next instalment?', 'Card declined abroad', 'Statement for the embassy',
    ])
    expect(within(first).getByText('Waiting')).toBeInTheDocument()
    expect(within(first).getByText('c1')).toBeInTheDocument() // the customer's reference
    expect(within(first).getByRole('link', { name: 'When is my next instalment?' })).toHaveAttribute('href', '/support/sc1')
    expect(within(rows[2]).getByRole('link', { name: 'View' })).toHaveAttribute('href', '/support/sc3')
  })

  it('filters by status with the chips', async () => {
    open()
    await screen.findByText('When is my next instalment?')
    await userEvent.click(within(screen.getByRole('group', { name: 'Filter by status' })).getByText('Answered'))
    expect(supportCases).toHaveBeenLastCalledWith('answered')
  })

  it('starts on the status in the address', async () => {
    supportCases.mockResolvedValue([])
    open('/support?status=open')
    expect(await screen.findByText('Nobody is waiting for a person.')).toBeInTheDocument()
    expect(supportCases).toHaveBeenCalledWith('open')
  })
})
