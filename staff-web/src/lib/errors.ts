import type { FormInstance } from 'antd'
import { ApiError } from '../api/client'

/**
 * codeMessages says, in the portal's words, what a refusal means. The API's
 * code is stable; its message is a fallback for codes not listed here.
 */
export const codeMessages: Record<string, string> = {
  // Loans: review.
  recommender_cannot_approve:
    'You recommended this loan, so someone else must approve or reject it: another loan officer, or a branch manager.',
  above_approval_limit: "This loan is above the product's approval limit: only a branch manager may approve or reject it.",
  invalid_application_status: 'This application has moved on since you opened it. Refresh to see where it is now.',
  customer_not_active: 'The customer is not active (KYC not approved, or suspended), so this loan cannot go ahead.',
  repayment_account_currency: "The repayment account must be in the loan's currency.",
  account_not_active: 'The repayment account is not active (frozen, dormant or closed).',
  // Loans: repayments.
  loan_not_active: 'This loan is not active: it is closed, written off or still being disbursed.',
  loan_busy: 'A payment on this loan is still being posted. Try again in a moment.',
  nothing_owed: 'Nothing is owed on this loan.',
  more_than_owed: "This is more than the loan's payoff amount. Take no more than the payoff.",
  payoff_amount: "The amount doesn't match what clears the loan today. Refresh the payoff and try again.",
  no_open_till: 'Open a TZS till first: cash at the counter goes through your till.',
  insufficient_funds: 'There is not enough money for this.',
  // Loans: write-off.
  not_loss: 'Only a loan classed as loss (over 360 days in arrears) can be written off.',
  no_write_off_proposal: 'A branch manager must propose the write-off first.',
  own_proposal: 'Someone other than the manager who proposed this write-off must confirm it.',
  // Support.
  case_closed: 'This case is closed: the customer is back with BOT Assistant. Your reply was not sent.',
  already_proposed: 'This write-off is already proposed: it is waiting for an admin to confirm it.',
}

export function errorMessage(err: unknown): string {
  if (err instanceof ApiError) return codeMessages[err.code] ?? err.message
  if (err instanceof Error) return err.message
  return 'Something went wrong'
}

/** errorCode is the API's code for a refusal, or undefined for anything else. */
export function errorCode(err: unknown): string | undefined {
  return err instanceof ApiError ? err.code : undefined
}

/**
 * applyFieldErrors puts the API's per-field problems beside the form's
 * fields, and says whether there were any. Field names are the API's.
 * byCode turns a field's stable code into the portal's words, where it has some.
 */
export function applyFieldErrors(
  form: FormInstance,
  err: unknown,
  rename: Record<string, string> = {},
  byCode: (field: string, code: string) => string | undefined = () => undefined,
): boolean {
  if (!(err instanceof ApiError) || Object.keys(err.fields).length === 0) return false
  const known = new Set(Object.keys(form.getFieldsValue(true)))
  const fields = Object.entries(err.fields)
    .map(([name, problem]) => {
      const code = err.fieldCodes[name]
      return { name: rename[name] ?? name, errors: [(code && byCode(name, code)) || problem] }
    })
    .filter((f) => known.has(f.name))
  form.setFields(fields)
  return fields.length > 0
}

/**
 * fieldErrors is the API's per-field problems for a form, in the portal's
 * words, keyed by the form's own field names (rename maps the API's), or
 * null when the refusal wasn't about fields.
 */
export function fieldErrors(
  err: unknown,
  rename: Record<string, string> = {},
  byCode: (field: string, code: string) => string | undefined = () => undefined,
): Record<string, string> | null {
  if (!(err instanceof ApiError) || Object.keys(err.fields).length === 0) return null
  const out: Record<string, string> = {}
  for (const [name, problem] of Object.entries(err.fields)) {
    const code = err.fieldCodes[name]
    out[rename[name] ?? name] = (code && byCode(name, code)) || problem
  }
  return out
}

/**
 * setServerErrors puts the API's per-field problems beside a react-hook-form
 * form's fields, and says whether any landed on a field the form has.
 */
export function setServerErrors<N extends string>(
  setError: (name: N, error: { type: string; message: string }) => void,
  names: readonly N[],
  err: unknown,
  rename: Record<string, string> = {},
  byCode?: (field: string, code: string) => string | undefined,
): boolean {
  const found = fieldErrors(err, rename, byCode)
  if (!found) return false
  let any = false
  for (const [name, message] of Object.entries(found)) {
    if ((names as readonly string[]).includes(name)) {
      setError(name as N, { type: 'server', message })
      any = true
    }
  }
  return any
}
