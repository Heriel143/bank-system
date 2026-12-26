import type { Role } from '../api/types'

/** The side menu's sections, in order. */
export type NavGroup = 'top' | 'customers' | 'money' | 'loans' | 'admin'

export const navGroupLabels: Record<NavGroup, string> = {
  top: '',
  customers: 'Customers',
  money: 'Money',
  loans: 'Loans',
  admin: 'Admin',
}

/** A page in the side menu, and who sees it. */
export interface NavItem {
  key: string
  path: string
  label: string
  group: NavGroup
  /** Everyone when empty. */
  roles: Role[]
}

// In menu order: by section.
export const navItems: NavItem[] = [
  { key: 'dashboard', path: '/', label: 'Today', group: 'top', roles: [] },
  { key: 'kyc', path: '/kyc', label: 'KYC queue', group: 'customers', roles: ['kyc_officer', 'branch_manager', 'admin'] },
  { key: 'customers', path: '/customers', label: 'Customers', group: 'customers', roles: [] },
  { key: 'support', path: '/support', label: 'Support', group: 'customers', roles: ['branch_manager', 'admin'] },
  { key: 'teller', path: '/teller', label: 'Teller', group: 'money', roles: ['teller'] },
  { key: 'approvals', path: '/approvals', label: 'Approvals', group: 'money', roles: ['branch_manager'] },
  { key: 'transfers', path: '/transfers/reviews', label: 'Transfer reviews', group: 'money', roles: ['reviewer'] },
  { key: 'vaults', path: '/vaults', label: 'Vaults', group: 'money', roles: ['branch_manager', 'admin'] },
  { key: 'dormant', path: '/accounts/dormant', label: 'Dormant accounts', group: 'money', roles: ['branch_manager', 'admin'] },
  {
    key: 'loan-applications',
    path: '/loans/applications',
    label: 'Loan applications',
    group: 'loans',
    roles: ['loan_officer', 'branch_manager', 'admin'],
  },
  { key: 'loans', path: '/loans', label: 'Loans', group: 'loans', roles: ['loan_officer', 'branch_manager', 'admin', 'teller'] },
  { key: 'portfolio', path: '/loans/portfolio', label: 'Loan portfolio', group: 'loans', roles: ['loan_officer', 'branch_manager', 'admin'] },
  { key: 'staff', path: '/admin/staff', label: 'Staff', group: 'admin', roles: ['admin'] },
  { key: 'branches', path: '/admin/branches', label: 'Branches', group: 'admin', roles: ['admin'] },
  { key: 'jobs', path: '/admin/jobs', label: 'Jobs', group: 'admin', roles: ['admin'] },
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
