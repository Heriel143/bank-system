import type { CaseStatus } from '../api/types'
import { caseStatuses } from '../lib/support'
import { WithTip } from './kit'
import { Pill, type Tone } from './StatusTag'

const tone: Record<string, Tone> = { gold: 'wait', blue: 'info', default: 'neutral' }

/** CaseStatusTag says where a case is: an open one is waiting for a person. */
export function CaseStatusTag({ status }: { status: CaseStatus }) {
  const s = caseStatuses.find((c) => c.value === status)
  return <Pill tone={tone[s?.color ?? 'default'] ?? 'neutral'}>{s?.label ?? status}</Pill>
}

/**
 * CustomerRef is who opened a case. The assistant keeps the customer's
 * sign-in ID, not core's customer ID, and core has no staff route to look a
 * customer up by it, so the portal can't name them yet: a short reference
 * tells one customer's cases from another's.
 */
export function CustomerRef({ id }: { id: string }) {
  return (
    <WithTip tip={`Customer sign-in ID ${id}`}>
      Customer <code className="rounded bg-muted px-1.5 py-0.5 text-[12px]">{id.slice(0, 8)}</code>
    </WithTip>
  )
}
