import { describe, expect, it } from 'vitest'
import { formatMoney, parseMoney } from './money'

describe('formatMoney', () => {
  it('writes shillings as TSh with thousands and two decimals', () => {
    expect(formatMoney(125000000, 'TZS')).toBe('TSh 1,250,000.00')
    expect(formatMoney(5, 'TZS')).toBe('TSh 0.05')
    expect(formatMoney(0, 'TZS')).toBe('TSh 0.00')
  })

  it('writes dollars with their code', () => {
    expect(formatMoney(2000, 'USD')).toBe('USD 20.00')
  })

  it('puts the sign in front', () => {
    expect(formatMoney(-100000, 'TZS')).toBe('-TSh 1,000.00')
  })
})

describe('parseMoney', () => {
  it('reads what people type into minor units, without floating point', () => {
    expect(parseMoney('1,250,000.50', 'TZS')).toBe(125000050)
    expect(parseMoney('0.1', 'TZS')).toBe(10)
    expect(parseMoney('19.99', 'USD')).toBe(1999)
    expect(parseMoney(' 6 000 000 ', 'TZS')).toBe(600000000)
  })

  it('refuses anything that is not an amount', () => {
    expect(parseMoney('', 'TZS')).toBeNull()
    expect(parseMoney('abc', 'TZS')).toBeNull()
    expect(parseMoney('-5', 'TZS')).toBeNull()
    expect(parseMoney('1.234', 'TZS')).toBeNull()
    expect(parseMoney('1e5', 'TZS')).toBeNull()
  })
})
