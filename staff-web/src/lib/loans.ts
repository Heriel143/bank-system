import type { LoanApplication, LoanClass, Role } from '../api/types'
import { hasAnyRole, permissions } from '../auth/roles'

/** The Bank of Tanzania's classes, worst last, with the days behind that put a loan in each. */
export const loanClasses: { value: LoanClass; label: string; days: string; color: string }[] = [
  { value: 'current', label: 'Current', days: '0–30 days', color: 'green' },
  { value: 'especially_mentioned', label: 'Especially mentioned', days: '31–90 days', color: 'gold' },
  { value: 'substandard', label: 'Substandard', days: '91–180 days', color: 'orange' },
  { value: 'doubtful', label: 'Doubtful', days: '181–360 days', color: 'volcano' },
  { value: 'loss', label: 'Loss', days: 'over 360 days', color: 'red' },
]

export function classInfo(value: string) {
  return loanClasses.find((c) => c.value === value) ?? { value, label: value, days: '', color: 'default' }
}

/** formatBps(1800) is "18%"; (150) is "1.5%". */
export function formatBps(bps: number): string {
  return `${Number((bps / 100).toFixed(2))}%`
}

/** What a member of staff may do with an application now, and why not where the rules forbid it. */
export interface ApplicationActions {
  recommend: boolean
  decline: boolean
  approve: boolean
  reject: boolean
  disburse: boolean
  /** Why this person may not approve or reject a recommended application, when their role otherwise could. */
  blocked?: 'recommender' | 'above_limit'
}

/**
 * applicationActions mirrors the backend's maker-checker rules: a loan
 * officer recommends or declines what's submitted; another officer or a
 * branch manager approves or rejects what's recommended (above the
 * product's approval limit, only a branch manager; the recommender never);
 * either disburses what's approved.
 */
export function applicationActions(me: { id: string; roles: readonly Role[] }, app: LoanApplication): ApplicationActions {
  const none: ApplicationActions = { recommend: false, decline: false, approve: false, reject: false, disburse: false }
  switch (app.status) {
    case 'submitted': {
      const may = hasAnyRole(me.roles, permissions['loan.recommend'])
      return { ...none, recommend: may, decline: may }
    }
    case 'recommended': {
      if (!hasAnyRole(me.roles, permissions['loan.decide'])) return none
      if (app.recommended_by === me.id) return { ...none, blocked: 'recommender' }
      if (app.amount > app.product.approval_limit && !me.roles.includes('branch_manager')) {
        return { ...none, blocked: 'above_limit' }
      }
      return { ...none, approve: true, reject: true }
    }
    case 'approved':
      return { ...none, disburse: hasAnyRole(me.roles, permissions['loan.disburse']) }
    default:
      return none
  }
}

/** aboveLimit says whether only a branch manager may approve this application. */
export function aboveLimit(app: Pick<LoanApplication, 'amount' | 'product'>): boolean {
  return app.amount > app.product.approval_limit
}

/** affordability is the share of monthly income the customer's instalments would take, with the new one. */
export function affordabilityPercent(app: Pick<LoanApplication, 'instalment' | 'existing_instalments' | 'monthly_income'>): number | null {
  if (app.monthly_income <= 0) return null
  return Math.round(((app.instalment + app.existing_instalments) * 100) / app.monthly_income)
}

/** The share of income above which the backend flags an application for the officer. */
export const AFFORDABILITY_PERCENT = 40
