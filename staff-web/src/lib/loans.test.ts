import { describe, expect, it } from 'vitest'
import { application } from '../test/loanFixtures'
import { affordabilityPercent, applicationActions, formatBps } from './loans'

const officer = { id: 'officer', roles: ['loan_officer' as const] }
const otherOfficer = { id: 'officer2', roles: ['loan_officer' as const] }
const manager = { id: 'manager', roles: ['branch_manager' as const] }
const admin = { id: 'admin', roles: ['admin' as const] }

describe('applicationActions (maker-checker)', () => {
  it('lets a loan officer recommend or decline what is submitted, and nobody else', () => {
    const app = application({ status: 'submitted' })
    expect(applicationActions(officer, app)).toMatchObject({ recommend: true, decline: true, approve: false })
    expect(applicationActions(manager, app)).toMatchObject({ recommend: false, decline: false })
    expect(applicationActions(admin, app)).toMatchObject({ recommend: false, decline: false })
  })

  it('never lets the recommender approve or reject', () => {
    const app = application({ status: 'recommended', recommended_by: 'officer' })
    expect(applicationActions(officer, app)).toMatchObject({ approve: false, reject: false, blocked: 'recommender' })
    expect(applicationActions(otherOfficer, app)).toMatchObject({ approve: true, reject: true })
  })

  it('leaves loans above the approval limit to a branch manager', () => {
    const app = application({ status: 'recommended', recommended_by: 'officer', amount: 60_000_000 })
    expect(applicationActions(otherOfficer, app)).toMatchObject({ approve: false, blocked: 'above_limit' })
    expect(applicationActions(manager, app)).toMatchObject({ approve: true, reject: true })
    // At the limit, an officer may still approve.
    expect(applicationActions(otherOfficer, application({ status: 'recommended', amount: 50_000_000 }))).toMatchObject({ approve: true })
  })

  it('lets an admin read but not decide', () => {
    const acts = applicationActions(admin, application({ status: 'recommended' }))
    expect(acts.approve).toBe(false)
    expect(acts.blocked).toBeUndefined()
    expect(applicationActions(admin, application({ status: 'approved' }))).toMatchObject({ disburse: false })
  })

  it('lets an officer or a manager disburse what is approved', () => {
    const app = application({ status: 'approved' })
    expect(applicationActions(officer, app).disburse).toBe(true)
    expect(applicationActions(manager, app).disburse).toBe(true)
  })

  it('offers nothing on a finished application', () => {
    for (const status of ['declined', 'rejected', 'disbursed', 'cancelled'] as const) {
      expect(Object.values(applicationActions(manager, application({ status }))).some(Boolean)).toBe(false)
    }
  })
})

describe('loan figures', () => {
  it('formats basis points as a percentage', () => {
    expect(formatBps(1800)).toBe('18%')
    expect(formatBps(150)).toBe('1.5%')
    expect(formatBps(1234)).toBe('12.34%')
  })

  it('works out the share of income instalments take', () => {
    expect(affordabilityPercent({ instalment: 30_000, existing_instalments: 10_000, monthly_income: 100_000 })).toBe(40)
    expect(affordabilityPercent({ instalment: 1, existing_instalments: 0, monthly_income: 0 })).toBeNull()
  })
})
