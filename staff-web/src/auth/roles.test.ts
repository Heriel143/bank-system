import { describe, expect, it } from 'vitest'
import { can, navFor } from './roles'

const keys = (roles: Parameters<typeof navFor>[0]) => navFor(roles).map((i) => i.key)

describe('navFor', () => {
  it('gives a teller the counter, and nothing to manage', () => {
    expect(keys(['teller'])).toEqual(['dashboard', 'customers', 'teller'])
  })

  it('gives a KYC officer the queue', () => {
    expect(keys(['kyc_officer'])).toEqual(['dashboard', 'kyc', 'customers'])
  })

  it('gives a branch manager approvals and the vault', () => {
    expect(keys(['branch_manager'])).toEqual(['dashboard', 'kyc', 'customers', 'approvals', 'vaults'])
  })

  it('gives an admin staff and branches, but no till', () => {
    expect(keys(['admin'])).toEqual(['dashboard', 'kyc', 'customers', 'vaults', 'staff', 'branches'])
  })

  it('combines roles', () => {
    expect(keys(['kyc_officer', 'teller'])).toEqual(['dashboard', 'kyc', 'customers', 'teller'])
  })

  it('gives a reviewer only what everyone has', () => {
    expect(keys(['reviewer'])).toEqual(['dashboard', 'customers'])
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
  })
})
