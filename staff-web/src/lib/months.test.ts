import { describe, expect, it } from 'vitest'
import { monthLabel, monthsSince } from './months'

describe('statement months', () => {
  it('names a month', () => {
    expect(monthLabel('2026-11')).toBe('November 2026')
  })

  it('lists the months since an account opened, newest first', () => {
    const now = new Date('2026-12-04T10:00:00Z')
    expect(monthsSince('2026-10-20T08:00:00Z', now)).toEqual(['2026-12', '2026-11', '2026-10'])
    expect(monthsSince('2026-12-01T08:00:00Z', now)).toEqual(['2026-12'])
    expect(monthsSince('2025-11-03T08:00:00Z', now)).toHaveLength(14)
    expect(monthsSince('2020-01-01T00:00:00Z', now, 6)).toHaveLength(6)
  })

  it('counts months in Dar es Salaam time', () => {
    // 22:30 UTC on 30 September is 1 October in EAT.
    expect(monthsSince('2026-09-30T22:30:00Z', new Date('2026-10-05T00:00:00Z'))).toEqual(['2026-10'])
  })
})
