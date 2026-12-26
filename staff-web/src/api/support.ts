import type { ApiClient } from './client'
import type { CaseStatus, SupportCase } from './types'

const enc = encodeURIComponent

/** supportApi is Phase 5e's staff calls: the cases customers open from BOT's chat, read, answered and closed. */
export function supportApi(client: ApiClient) {
  return {
    /** The queue: open first, then answered, then closed, oldest first within each. */
    supportCases: (status?: CaseStatus | '', limit = 100) =>
      client
        .request<{ cases: SupportCase[] | null }>('/v1/staff/support/cases', { query: { status: status || undefined, limit } })
        .then((r) => r.cases ?? []),
    /** One case with the whole chat. The backend records who read it. */
    supportCase: (id: string) => client.request<SupportCase>(`/v1/staff/support/cases/${enc(id)}`),
    /** A reply lands in the customer's chat, signed with your first name; the case becomes answered. */
    replyToCase: (id: string, text: string) =>
      client.request<SupportCase>(`/v1/staff/support/cases/${enc(id)}/replies`, { method: 'POST', body: { text } }),
    /** Closing hands the chat back to BOT Assistant. */
    closeCase: (id: string) => client.request<SupportCase>(`/v1/staff/support/cases/${enc(id)}/close`, { method: 'POST' }),
  }
}
