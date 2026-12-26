import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../api/client'
import type { SupportCase } from '../api/types'
import { staff } from '../test/loanFixtures'
import { renderAs } from '../test/renderAs'
import { supportCase, transcript } from '../test/supportFixtures'
import { SupportCasePage } from './SupportCasePage'

const state = vi.hoisted(() => ({ case: null as unknown as SupportCase }))
const api = vi.hoisted(() => ({
  supportCase: vi.fn(),
  replyToCase: vi.fn(),
  closeCase: vi.fn(),
}))

vi.mock('../api', () => ({ api }))
vi.mock('../lib/hooks', () => ({
  useStaffNames: () => ({ staffName: (id?: string) => (id === 's-amani' ? 'Amani Mushi' : '—') }),
}))

const open = () => renderAs(staff(['branch_manager']), '/support/:id', '/support/sc1', <SupportCasePage />)
const bubble = (text: string) => screen.getByText(text, { exact: false }).closest('[data-role]') as HTMLElement

describe('a support case', () => {
  beforeEach(() => {
    state.case = supportCase({ messages: transcript })
    api.supportCase.mockReset().mockImplementation(async () => state.case)
    api.replyToCase.mockReset()
    api.closeCase.mockReset()
  })

  it('shows the whole chat: the customer on the right, BOT and staff on the left, notes centred', async () => {
    open()
    expect(await screen.findByText('When is my next loan instalment?')).toBeInTheDocument()
    expect(bubble('When is my next loan instalment?')).toHaveAttribute('data-role', 'customer')
    expect(bubble('When is my next loan instalment?')).toHaveStyle({ alignItems: 'flex-end' })
    expect(bubble('Your next instalment')).toHaveStyle({ alignItems: 'flex-start' })
    expect(bubble('Hello Amina, it is due')).toHaveStyle({ alignItems: 'flex-start' })
    expect(screen.getByText(/Amani Mushi \(staff\)/)).toBeInTheDocument()
    expect(bubble('You asked for a person')).toHaveAttribute('data-role', 'system')
    expect(bubble('You asked for a person')).toHaveStyle({ textAlign: 'center' })
    // BOT's loan card links to the loan, and its button is named.
    expect(screen.getByRole('link', { name: 'Salary Loan · LN0000006' })).toHaveAttribute('href', '/loans/l1')
    expect(screen.getByText('Button: Pay the loan')).toBeInTheDocument()
    expect(api.supportCase).toHaveBeenCalledTimes(1) // each read is audited: read once
  })

  it('sends a reply, clears the box and reads the case again', async () => {
    api.replyToCase.mockResolvedValue({ ...state.case, status: 'answered' })
    open()
    const box = await screen.findByRole('textbox', { name: 'Reply' })
    expect(screen.getByRole('button', { name: 'Send reply' })).toBeDisabled()
    await userEvent.type(box, '  You can repay early from the loan screen.  ')
    state.case = supportCase({ status: 'answered', messages: [...transcript] })
    await userEvent.click(screen.getByRole('button', { name: 'Send reply' }))
    expect(api.replyToCase).toHaveBeenCalledWith('sc1', 'You can repay early from the loan screen.')
    expect(await screen.findByText('Sent: it is in the customer’s chat')).toBeInTheDocument()
    expect(box).toHaveValue('')
    expect(api.supportCase).toHaveBeenCalledTimes(2)
    expect(await screen.findByText('Answered')).toBeInTheDocument()
  })

  it('keeps the reply and explains when the case closed meanwhile', async () => {
    api.replyToCase.mockRejectedValue(new ApiError(409, 'case_closed', 'this case is closed'))
    open()
    await userEvent.type(await screen.findByRole('textbox', { name: 'Reply' }), 'Hello')
    state.case = supportCase({ status: 'closed', closed_by: 'customer', closed_at: '2026-12-20T10:00:00Z', messages: transcript })
    await userEvent.click(screen.getByRole('button', { name: 'Send reply' }))
    expect(await screen.findByText(/Your reply was not sent/)).toBeInTheDocument()
    expect(await screen.findByText('This case is closed')).toBeInTheDocument()
    expect(screen.getByText(/by the customer/)).toBeInTheDocument()
  })

  it('closes the case only after a confirm', async () => {
    api.closeCase.mockResolvedValue({ ...state.case, status: 'closed' })
    open()
    await userEvent.click(await screen.findByRole('button', { name: 'Close case' }))
    expect(api.closeCase).not.toHaveBeenCalled()
    const confirm = await screen.findByRole('alertdialog')
    state.case = supportCase({ status: 'closed', closed_by: 's-amani', closed_at: '2026-12-20T10:00:00Z', messages: transcript })
    await userEvent.click(within(confirm).getByRole('button', { name: 'Close case' }))
    expect(api.closeCase).toHaveBeenCalledWith('sc1')
    expect(await screen.findByText(/by Amani Mushi/)).toBeInTheDocument()
    expect(screen.queryByRole('textbox', { name: 'Reply' })).not.toBeInTheDocument()
  })
})
