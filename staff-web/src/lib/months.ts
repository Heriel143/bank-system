const monthName = new Intl.DateTimeFormat('en-GB', { month: 'long', year: 'numeric', timeZone: 'UTC' })

/** monthLabel turns "2026-11" into "November 2026". */
export function monthLabel(month: string): string {
  const [y, m] = month.split('-').map(Number)
  if (!y || !m) return month
  return monthName.format(new Date(Date.UTC(y, m - 1, 1)))
}

/** monthsSince lists YYYY-MM from now back to the month of since (at most max), newest first, in EAT. */
export function monthsSince(since: string | undefined, now = new Date(), max = 24): string[] {
  const eat = (d: Date) => new Date(d.getTime() + 3 * 3600_000)
  const end = eat(now)
  const start = since ? eat(new Date(since)) : end
  let y = end.getUTCFullYear()
  let m = end.getUTCMonth()
  const out: string[] = []
  while (out.length < max) {
    out.push(`${y}-${String(m + 1).padStart(2, '0')}`)
    if (y < start.getUTCFullYear() || (y === start.getUTCFullYear() && m <= start.getUTCMonth())) break
    m--
    if (m < 0) {
      m = 11
      y--
    }
  }
  return out
}
