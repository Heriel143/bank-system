import { Typography } from 'antd'
import { formatMoney } from '../lib/money'

export function Money({ amount, currency, signed }: { amount?: number | null; currency: string; signed?: boolean }) {
  if (amount === undefined || amount === null) return <Typography.Text type="secondary">—</Typography.Text>
  const type = signed ? (amount < 0 ? 'danger' : amount > 0 ? 'success' : undefined) : undefined
  return (
    <Typography.Text type={type} style={{ fontVariantNumeric: 'tabular-nums', whiteSpace: 'nowrap' }}>
      {signed && amount > 0 ? '+' : ''}
      {formatMoney(amount, currency)}
    </Typography.Text>
  )
}
