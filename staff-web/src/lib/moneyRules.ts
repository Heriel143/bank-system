import type { FormItemProps } from 'antd'
import { parseMoney } from './money'

/**
 * moneyRules checks a typed amount, as text: the form keeps the text, and
 * the page turns it into minor units with parseMoney on submit.
 */
export function moneyRules(currency: string, opts: { allowZero?: boolean } = {}): FormItemProps['rules'] {
  return [
    { required: true, message: 'Enter an amount' },
    {
      validator: (_, value: string) => {
        if (!value) return Promise.resolve()
        const minor = parseMoney(value, currency)
        if (minor === null) return Promise.reject(new Error('Enter an amount like 150,000.00'))
        if (minor === 0 && !opts.allowZero) return Promise.reject(new Error('The amount must be more than zero'))
        return Promise.resolve()
      },
    },
  ]
}

/** moneyCheck is moneyRules for react-hook-form: true, or what's wrong. */
export function moneyCheck(currency: string, opts: { allowZero?: boolean } = {}) {
  return (value: string | undefined): true | string => {
    if (!value?.trim()) return 'Enter an amount'
    const minor = parseMoney(value, currency)
    if (minor === null) return 'Enter an amount like 150,000.00'
    if (minor === 0 && !opts.allowZero) return 'The amount must be more than zero'
    return true
  }
}
