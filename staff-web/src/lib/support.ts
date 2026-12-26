import type { CaseStatus } from '../api/types'

/** A support case's statuses, in the queue's order, in the portal's words: an open case is waiting for a person. */
export const caseStatuses: { value: CaseStatus; label: string; color: string }[] = [
  { value: 'open', label: 'Waiting', color: 'gold' },
  { value: 'answered', label: 'Answered', color: 'blue' },
  { value: 'closed', label: 'Closed', color: 'default' },
]
