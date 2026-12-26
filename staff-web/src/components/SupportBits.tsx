import { Tag, Tooltip, Typography } from 'antd'
import type { CaseStatus } from '../api/types'
import { caseStatuses } from '../lib/support'

/** CaseStatusTag says where a case is: an open one is waiting for a person. */
export function CaseStatusTag({ status }: { status: CaseStatus }) {
  const s = caseStatuses.find((c) => c.value === status)
  return <Tag color={s?.color ?? 'default'}>{s?.label ?? status}</Tag>
}

/**
 * CustomerRef is who opened a case. The assistant keeps the customer's
 * sign-in ID, not core's customer ID, and core has no staff route to look a
 * customer up by it, so the portal can't name them yet: a short reference
 * tells one customer's cases from another's.
 */
export function CustomerRef({ id }: { id: string }) {
  return (
    <Tooltip title={`Customer sign-in ID ${id}`}>
      <Typography.Text>
        Customer <Typography.Text code>{id.slice(0, 8)}</Typography.Text>
      </Typography.Text>
    </Tooltip>
  )
}
