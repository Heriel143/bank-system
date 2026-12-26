import { Tag } from 'antd'
import { label } from '../lib/format'

const colors: Record<string, string> = {
  active: 'green',
  open: 'green',
  posted: 'green',
  approve: 'green',
  approved: 'green',
  kyc_submitted: 'gold',
  pending_approval: 'gold',
  pending_review: 'gold',
  unpaid: 'red',
  skipped: 'default',
  dormant: 'purple',
  running: 'blue',
  succeeded: 'green',
  posting: 'blue',
  pending_kyc: 'blue',
  'request-info': 'blue',
  rejected: 'red',
  reject: 'red',
  failed: 'red',
  suspended: 'volcano',
  frozen: 'volcano',
  closed: 'default',
  disabled: 'default',
  low: 'green',
  medium: 'gold',
  high: 'red',
  submitted: 'blue',
  recommended: 'geekblue',
  declined: 'red',
  disbursed: 'green',
  cancelled: 'default',
  disbursing: 'blue',
  written_off: 'magenta',
  due: 'blue',
  overdue: 'red',
  paid: 'green',
  current: 'green',
  especially_mentioned: 'gold',
  substandard: 'orange',
  doubtful: 'volcano',
  loss: 'red',
}

export function StatusTag({ value }: { value?: string | null }) {
  if (!value) return null
  return <Tag color={colors[value] ?? 'default'}>{label(value)}</Tag>
}
