import { formatMoney, parseMoney } from '../lib/money'
import { cn } from '../lib/utils'

/** MoneyInput takes an amount as text, and shows it formatted as typed. */
export function MoneyInput({
  currency,
  value,
  onChange,
  onBlur,
  autoFocus,
  id,
  name,
  invalid,
  describedBy,
}: {
  currency: string
  value?: string
  onChange?: (v: string) => void
  onBlur?: () => void
  autoFocus?: boolean
  /** Its Field's id, so the label points at the input. */
  id?: string
  name?: string
  invalid?: boolean
  describedBy?: string
}) {
  const minor = value ? parseMoney(value, currency) : null
  return (
    <div
      className={cn(
        'flex h-10 items-center gap-2 rounded-md border border-input bg-card px-3 focus-within:border-ring focus-within:ring-[3px] focus-within:ring-ring/50',
        invalid && 'border-destructive',
      )}
    >
      <span className="text-sm font-semibold text-muted-foreground">{currency === 'TZS' ? 'TSh' : currency}</span>
      <input
        id={id}
        name={name}
        autoFocus={autoFocus}
        inputMode="decimal"
        placeholder="0.00"
        autoComplete="off"
        value={value ?? ''}
        onChange={(e) => onChange?.(e.target.value)}
        onBlur={onBlur}
        aria-invalid={invalid || undefined}
        aria-describedby={describedBy}
        className="h-full min-w-0 flex-1 bg-transparent text-base tabular outline-none"
      />
      {minor !== null && minor > 0 && <span className="text-xs whitespace-nowrap text-muted-foreground">{formatMoney(minor, currency)}</span>}
    </div>
  )
}
