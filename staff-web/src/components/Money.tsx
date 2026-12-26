import { formatMoney } from '../lib/money'
import { cn } from '../lib/utils'

/** Money is an amount in its currency; signed shows money in green and out in red. */
export function Money({ amount, currency, signed }: { amount?: number | null; currency: string; signed?: boolean }) {
  if (amount === undefined || amount === null) return <span className="text-muted-foreground">—</span>
  const tone = signed ? (amount < 0 ? 'text-destructive' : amount > 0 ? 'text-money-in' : undefined) : undefined
  return (
    <span className={cn('tabular whitespace-nowrap', tone)}>
      {signed && amount > 0 ? '+' : ''}
      {formatMoney(amount, currency)}
    </span>
  )
}
