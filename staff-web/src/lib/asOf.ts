/** The bank keeps Dar es Salaam time (EAT, UTC+3, no daylight saving). */
const EAT_OFFSET = '+03:00'

/** asOfRFC3339 turns a datetime-local value ("2027-01-01T00:30"), read as EAT, into RFC 3339. */
export function asOfRFC3339(local: string): string | undefined {
  const m = /^(\d{4}-\d{2}-\d{2})T(\d{2}:\d{2})(:\d{2})?$/.exec(local.trim())
  if (!m) return undefined
  return `${m[1]}T${m[2]}${m[3] ?? ':00'}${EAT_OFFSET}`
}

/** firstOfNextMonth is 00:30 EAT on the 1st of the month after now, as a datetime-local value: month-end's moment. */
export function firstOfNextMonth(now = new Date()): string {
  // Now in EAT, whatever the browser's zone.
  const eat = new Date(now.getTime() + 3 * 3600_000)
  let y = eat.getUTCFullYear()
  let m = eat.getUTCMonth() + 2 // 1-based, next month
  if (m > 12) {
    m = 1
    y++
  }
  return `${y}-${String(m).padStart(2, '0')}-01T00:30`
}
