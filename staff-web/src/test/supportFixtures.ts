import type { ChatMessage, SupportCase } from '../api/types'

export function supportCase(over: Partial<SupportCase> = {}): SupportCase {
  return {
    id: 'sc1', conversation_id: 'cv1', customer_id: 'c1', status: 'open', subject: 'When is my next instalment?',
    opened_at: '2026-12-20T09:00:00Z', updated_at: '2026-12-20T09:05:00Z', closed_at: null,
    ...over,
  }
}

export function message(over: Partial<ChatMessage> = {}): ChatMessage {
  return { id: 'm1', role: 'customer', text: 'Hello', cards: [], actions: [], at: '2026-12-20T09:00:00Z', ...over }
}

/** A chat as the backend keeps it: a question, BOT's answer with a loan card, the hand-over, a person's reply. */
export const transcript: ChatMessage[] = [
  message({ id: 'm1', role: 'customer', text: 'When is my next loan instalment?' }),
  message({
    id: 'm2', role: 'assistant', text: 'Your next instalment is TSh 91,679.99.',
    cards: [{ kind: 'loan', id: 'l1', data: { number: 'LN0000006', product: { name: 'Salary Loan' }, instalment: 9_167_999, currency: 'TZS', status: 'active' } }],
    actions: [{ kind: 'pay_loan', target: 'l1' }],
  }),
  message({ id: 'm3', role: 'system', text: 'You asked for a person. Someone from Kilele Bank will answer here.' }),
  message({ id: 'm4', role: 'staff', text: 'Hello Amina, it is due on the 4th.', staff_name: 'Amani Mushi' }),
]
