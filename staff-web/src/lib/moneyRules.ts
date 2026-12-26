import { parseMoney } from './money'

/**
 * moneyCheck checks a typed amount, as text, for react-hook-form: true, or
 * what's wrong. The form keeps the text; the page turns it into minor units
 * with parseMoney on submit.
 */
export function moneyCheck(currency: string, opts: { allowZero?: boolean } = {}) {
  return (value: string | undefined): true | string => {
    if (!value?.trim()) return 'Enter an amount'
    const minor = parseMoney(value, currency)
    if (minor === null) return 'Enter an amount like 150,000.00'
    if (minor === 0 && !opts.allowZero) return 'The amount must be more than zero'
    return true
  }
}
