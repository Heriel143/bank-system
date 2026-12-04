import { describe, expect, it } from 'vitest'
import { asOfRFC3339, firstOfNextMonth } from './asOf'

describe('as-of times for jobs', () => {
  it('reads a datetime-local value as Dar es Salaam time', () => {
    expect(asOfRFC3339('2027-01-01T00:30')).toBe('2027-01-01T00:30:00+03:00')
    expect(asOfRFC3339('2027-01-01T00:30:15')).toBe('2027-01-01T00:30:15+03:00')
    expect(asOfRFC3339('')).toBeUndefined()
    expect(asOfRFC3339('tomorrow')).toBeUndefined()
  })

  it('suggests 00:30 on the 1st of next month, in EAT', () => {
    expect(firstOfNextMonth(new Date('2026-12-04T10:00:00Z'))).toBe('2027-01-01T00:30')
    expect(firstOfNextMonth(new Date('2026-11-15T10:00:00Z'))).toBe('2026-12-01T00:30')
    // 22:00 UTC on 30 November is already 1 December in Dar es Salaam.
    expect(firstOfNextMonth(new Date('2026-11-30T22:00:00Z'))).toBe('2027-01-01T00:30')
  })
})
