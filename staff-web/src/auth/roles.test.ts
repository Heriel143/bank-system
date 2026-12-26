import { describe, expect, it } from 'vitest'
import { can, navFor } from './roles'

const keys = (roles: Parameters<typeof navFor>[0]) => navFor(roles).map((i) => i.key)

describe('navFor', () => {
  it('gives a teller the counter, and nothing to manage', () => {
    expect(keys(['teller'])).toEqual(['dashboard', 'customers', 'teller', 'loans'])
  })

  it('gives a KYC officer the queue', () => {
    expect(keys(['kyc_officer'])).toEqual(['dashboard', 'kyc', 'customers'])
  })

  it('gives a branch manager approvals, dormant accounts and the vault', () => {
    expect(keys(['branch_manager'])).toEqual([
      'dashboard', 'kyc', 'customers', 'support', 'approvals', 'vaults', 'dormant', 'loan-applications', 'loans', 'portfolio',
    ])
  })

  it('gives an admin staff, branches and jobs, but no till', () => {
    expect(keys(['admin'])).toEqual([
      'dashboard', 'kyc', 'customers', 'support', 'vaults', 'dormant', 'loan-applications', 'loans', 'portfolio', 'staff', 'branches', 'jobs',
    ])
  })

  it('combines roles', () => {
    expect(keys(['kyc_officer', 'teller'])).toEqual(['dashboard', 'kyc', 'customers', 'teller', 'loans'])
  })

  it('gives a loan officer the applications, the loan book and the portfolio', () => {
    expect(keys(['loan_officer'])).toEqual(['dashboard', 'customers', 'loan-applications', 'loans', 'portfolio'])
  })

  it('gives a reviewer the transfer reviews', () => {
    expect(keys(['reviewer'])).toEqual(['dashboard', 'customers', 'transfers'])
  })
})

describe('can', () => {
  it('matches what the backend allows', () => {
    expect(can(['kyc_officer'], 'kyc.decide')).toBe(true)
    expect(can(['branch_manager'], 'kyc.decide')).toBe(false)
    expect(can(['teller'], 'account.open')).toBe(true)
    expect(can(['kyc_officer'], 'account.open')).toBe(false)
    expect(can(['teller'], 'cash.approve')).toBe(false)
    expect(can(['admin'], 'staff.manage')).toBe(true)
    expect(can(['reviewer'], 'transfer.review')).toBe(true)
    expect(can(['branch_manager'], 'transfer.review')).toBe(false)
    expect(can(['branch_manager'], 'account.reactivate')).toBe(true)
    expect(can(['admin'], 'account.reactivate')).toBe(false)
    expect(can(['admin'], 'jobs.run')).toBe(true)
    expect(can(['branch_manager'], 'jobs.run')).toBe(false)
  })

  it('matches the backend’s loan roles', () => {
    expect(can(['loan_officer'], 'loan.apply')).toBe(true)
    expect(can(['branch_manager'], 'loan.apply')).toBe(false)
    expect(can(['loan_officer'], 'loan.recommend')).toBe(true)
    expect(can(['branch_manager'], 'loan.recommend')).toBe(false)
    expect(can(['branch_manager'], 'loan.decide')).toBe(true)
    expect(can(['admin'], 'loan.decide')).toBe(false)
    expect(can(['teller'], 'loan.repay')).toBe(true)
    expect(can(['loan_officer'], 'loan.repay')).toBe(false)
    expect(can(['branch_manager'], 'loan.writeoff.propose')).toBe(true)
    expect(can(['admin'], 'loan.writeoff.propose')).toBe(false)
    expect(can(['admin'], 'loan.writeoff.confirm')).toBe(true)
    expect(can(['branch_manager'], 'loan.writeoff.confirm')).toBe(false)
  })
})
