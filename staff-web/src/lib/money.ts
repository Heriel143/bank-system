// Money is always an integer number of minor units: TSh 1.00 is 100.

const decimalsByCurrency: Record<string, number> = { TZS: 2, USD: 2 }
const prefixByCurrency: Record<string, string> = { TZS: 'TSh' }

export function decimals(currency: string): number {
  return decimalsByCurrency[currency] ?? 2
}

/** formatMoney(125000000, 'TZS') is "TSh 1,250,000.00"; (2000, 'USD') is "USD 20.00". */
export function formatMoney(minor: number, currency: string): string {
  const d = decimals(currency)
  const negative = minor < 0
  const digits = Math.abs(Math.trunc(minor)).toString().padStart(d + 1, '0')
  const whole = digits.slice(0, digits.length - d).replace(/\B(?=(\d{3})+(?!\d))/g, ',')
  const fraction = d > 0 ? '.' + digits.slice(digits.length - d) : ''
  const prefix = prefixByCurrency[currency] ?? currency
  return `${negative ? '-' : ''}${prefix} ${whole}${fraction}`
}

/**
 * parseMoney reads what a person typed, "1,250,000.50", into minor units,
 * without floating point. It returns null for anything that isn't an amount.
 */
export function parseMoney(text: string, currency: string): number | null {
  const d = decimals(currency)
  const cleaned = text.replace(/[,\s]/g, '')
  const match = /^(\d+)(?:\.(\d*))?$/.exec(cleaned)
  if (!match) return null
  const fraction = match[2] ?? ''
  if (fraction.length > d) return null
  const minor = Number(match[1] + fraction.padEnd(d, '0'))
  return Number.isSafeInteger(minor) ? minor : null
}
