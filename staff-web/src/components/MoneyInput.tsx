import { Input } from 'antd'
import { formatMoney, parseMoney } from '../lib/money'

/** MoneyInput takes an amount as text, and shows it formatted as typed. */
export function MoneyInput({
  currency,
  value,
  onChange,
  autoFocus,
  id,
}: {
  currency: string
  value?: string
  onChange?: (v: string) => void
  autoFocus?: boolean
  /** Form.Item passes it, so its label points at the input. */
  id?: string
}) {
  const minor = value ? parseMoney(value, currency) : null
  return (
    <Input
      id={id}
      autoFocus={autoFocus}
      inputMode="decimal"
      prefix={currency === 'TZS' ? 'TSh' : currency}
      placeholder="0.00"
      value={value}
      onChange={(e) => onChange?.(e.target.value)}
      suffix={minor !== null && minor > 0 ? <span style={{ color: '#8c8c8c' }}>{formatMoney(minor, currency)}</span> : null}
    />
  )
}
