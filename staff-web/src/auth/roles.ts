import type { Role } from '../api/types'

/** A page in the side menu, and who sees it. */
export interface NavItem {
  key: string
  path: string
  label: string
  /** Everyone when empty. */
  roles: Role[]
}

export const navItems: NavItem[] = [
  { key: 'dashboard', path: '/', label: 'Dashboard', roles: [] },
  { key: 'kyc', path: '/kyc', label: 'KYC queue', roles: ['kyc_officer', 'branch_manager', 'admin'] },
  { key: 'customers', path: '/customers', label: 'Customers', roles: [] },
  { key: 'teller', path: '/teller', label: 'Teller', roles: ['teller'] },
  { key: 'approvals', path: '/approvals', label: 'Approvals', roles: ['branch_manager'] },
  {
    key: 'loan-applications',
    path: '/loans/applications',
    label: 'Loan applications',
    roles: ['loan_officer', 'branch_manager', 'admin'],
  },
  { key: 'loans', path: '/loans', label: 'Loans', roles: ['loan_officer', 'branch_manager', 'admin', 'teller'] },
  { key: 'portfolio', path: '/loans/portfolio', label: 'Loan portfolio', roles: ['loan_officer', 'branch_manager', 'admin'] },
  { key: 'transfers', path: '/transfers/reviews', label: 'Transfer reviews', roles: ['reviewer'] },
  { key: 'dormant', path: '/accounts/dormant', label: 'Dormant accounts', roles: ['branch_manager', 'admin'] },
  { key: 'support', path: '/support', label: 'Support', roles: ['branch_manager', 'admin'] },
  { key: 'vaults', path: '/vaults', label: 'Vaults', roles: ['branch_manager', 'admin'] },
  { key: 'staff', path: '/admin/staff', label: 'Staff', roles: ['admin'] },
  { key: 'branches', path: '/admin/branches', label: 'Branches', roles: ['admin'] },
  { key: 'jobs', path: '/admin/jobs', label: 'Jobs', roles: ['admin'] },
]

/** What a role may do, as the backend checks it: the portal only hides what would be refused. */
export const permissions = {
  'kyc.decide': ['kyc_officer'],
  'documents.view': ['kyc_officer', 'branch_manager', 'admin'],
  'customer.suspend': ['branch_manager', 'admin'],
  'account.open': ['teller', 'branch_manager'],
  'account.change': ['branch_manager'],
  'cash.handle': ['teller'],
  'cash.approve': ['branch_manager'],
  'vault.manage': ['branch_manager', 'admin'],
  'staff.manage': ['admin'],
  'branches.manage': ['admin'],
  'transfer.review': ['reviewer'],
  'account.reactivate': ['branch_manager'],
  'jobs.run': ['admin'],
  'loan.applications': ['loan_officer', 'branch_manager', 'admin'],
  'loan.apply': ['loan_officer'],
  'loan.recommend': ['loan_officer'],
  'loan.decide': ['loan_officer', 'branch_manager'],
  'loan.disburse': ['loan_officer', 'branch_manager'],
  'loan.repay': ['teller'],
  'loan.writeoff.propose': ['branch_manager'],
  'loan.writeoff.confirm': ['admin'],
  'support.answer': ['branch_manager', 'admin'],
} satisfies Record<string, Role[]>

export type Permission = keyof typeof permissions

export function hasAnyRole(mine: readonly Role[], allowed: readonly Role[]): boolean {
  return allowed.length === 0 || allowed.some((r) => mine.includes(r))
}

export function can(mine: readonly Role[], permission: Permission): boolean {
  return hasAnyRole(mine, permissions[permission])
}

/** navFor is the side menu for someone with these roles. */
export function navFor(mine: readonly Role[]): NavItem[] {
  return navItems.filter((item) => hasAnyRole(mine, item.roles))
}

export const roleLabels: Record<Role, string> = {
  admin: 'Admin',
  branch_manager: 'Branch manager',
  teller: 'Teller',
  kyc_officer: 'KYC officer',
  loan_officer: 'Loan officer',
  reviewer: 'Reviewer',
}
