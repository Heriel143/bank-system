const dateTime = new Intl.DateTimeFormat('en-GB', { dateStyle: 'medium', timeStyle: 'short' })
const dateOnly = new Intl.DateTimeFormat('en-GB', { dateStyle: 'medium' })

export function formatDateTime(iso?: string | null): string {
  return iso ? dateTime.format(new Date(iso)) : '—'
}

export function formatDate(iso?: string | null): string {
  return iso ? dateOnly.format(new Date(iso)) : '—'
}

/** humanize turns "kyc_submitted" into "Kyc submitted"; labels below cover the usual ones. */
export function humanize(value: string): string {
  const s = value.replace(/[_-]/g, ' ')
  return s.charAt(0).toUpperCase() + s.slice(1)
}

export const labels: Record<string, string> = {
  pending_kyc: 'Pending KYC',
  kyc_submitted: 'KYC submitted',
  pending_approval: 'Waiting for approval',
  vault_to_till: 'Float (vault → till)',
  till_to_vault: 'Return (till → vault)',
  vault_cash_in: 'Vault cash-in',
  till_shortage: 'Till shortage',
  till_overage: 'Till overage',
  national_id: 'National ID',
  driving_licence: 'Driving licence',
  proof_of_address: 'Proof of address',
  'request-info': 'More information requested',
  request_info: 'More information requested',
  pending_review: 'Waiting for review',
  monthly_fee: 'Monthly fee',
  'accrue-interest': 'Accrue interest',
  'month-end': 'Month-end',
  'loan-collections': 'Loan collections',
  written_off: 'Written off',
  write_off: 'Write-off',
  especially_mentioned: 'Especially mentioned',
  branch: 'At the branch',
  app: 'In the app',
  auto: 'Collected automatically',
}

export function label(value: string): string {
  return labels[value] ?? humanize(value)
}

export function fullName(c: { first_name: string; middle_name?: string; last_name: string }): string {
  return [c.first_name, c.middle_name, c.last_name].filter(Boolean).join(' ')
}
