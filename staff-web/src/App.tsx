import { lazy, Suspense, type ComponentType, type ReactNode } from 'react'
import { Route, Routes } from 'react-router'
import { FullPageSpin, RequireAuth, RequireRole } from './auth/guards'
import { navItems } from './auth/roles'

// Everything below loads when it's first needed: the sign-in page doesn't
// wait for the teller screen, nor the teller for the admin's.
const page = <P extends object, K extends string>(load: () => Promise<Record<K, ComponentType<P>>>, name: K) =>
  lazy(() => load().then((m) => ({ default: m[name] })))

const AppLayout = page(() => import('./components/AppLayout'), 'AppLayout')
const LoginPage = page(() => import('./pages/LoginPage'), 'LoginPage')
const ChangePasswordPage = page(() => import('./pages/ChangePasswordPage'), 'ChangePasswordPage')
const NotFound = page(() => import('./pages/StatusPages'), 'NotFound')
const AccountPage = page(() => import('./pages/AccountPage'), 'AccountPage')
const ApprovalsPage = page(() => import('./pages/ApprovalsPage'), 'ApprovalsPage')
const BranchesPage = page(() => import('./pages/BranchesPage'), 'BranchesPage')
const CustomerPage = page(() => import('./pages/CustomerPage'), 'CustomerPage')
const CustomersPage = page(() => import('./pages/CustomersPage'), 'CustomersPage')
const DashboardPage = page(() => import('./pages/DashboardPage'), 'DashboardPage')
const DormantAccountsPage = page(() => import('./pages/DormantAccountsPage'), 'DormantAccountsPage')
const JobsPage = page(() => import('./pages/JobsPage'), 'JobsPage')
const LoanApplicationPage = page(() => import('./pages/LoanApplicationPage'), 'LoanApplicationPage')
const LoanApplicationsPage = page(() => import('./pages/LoanApplicationsPage'), 'LoanApplicationsPage')
const LoanPage = page(() => import('./pages/LoanPage'), 'LoanPage')
const LoanPortfolioPage = page(() => import('./pages/LoanPortfolioPage'), 'LoanPortfolioPage')
const LoansPage = page(() => import('./pages/LoansPage'), 'LoansPage')
const KycQueuePage = page(() => import('./pages/KycQueuePage'), 'KycQueuePage')
const StaffPage = page(() => import('./pages/StaffPage'), 'StaffPage')
const SupportCasePage = page(() => import('./pages/SupportCasePage'), 'SupportCasePage')
const SupportQueuePage = page(() => import('./pages/SupportQueuePage'), 'SupportQueuePage')
const TellerPage = page(() => import('./pages/TellerPage'), 'TellerPage')
const TransferReviewsPage = page(() => import('./pages/TransferReviewsPage'), 'TransferReviewsPage')
const VaultsPage = page(() => import('./pages/VaultsPage'), 'VaultsPage')

/** only guards a page with the roles its menu item has. */
function only(key: string, element: ReactNode) {
  const item = navItems.find((i) => i.key === key)!
  return <RequireRole roles={item.roles}>{element}</RequireRole>
}

export function AppRoutes() {
  return (
    <Suspense fallback={<FullPageSpin />}>
      <Routes>
        <Route path="/login" element={<LoginPage />} />
        <Route path="/change-password" element={<ChangePasswordPage />} />
        <Route
          element={
            <RequireAuth>
              <AppLayout />
            </RequireAuth>
          }
        >
          <Route index element={<DashboardPage />} />
          <Route path="kyc" element={only('kyc', <KycQueuePage />)} />
          <Route path="kyc/:id" element={only('kyc', <CustomerPage review />)} />
          <Route path="customers" element={<CustomersPage />} />
          <Route path="customers/:id" element={<CustomerPage />} />
          <Route path="accounts/dormant" element={only('dormant', <DormantAccountsPage />)} />
          <Route path="accounts/:id" element={<AccountPage />} />
          <Route path="teller" element={only('teller', <TellerPage />)} />
          <Route path="approvals" element={only('approvals', <ApprovalsPage />)} />
          <Route path="loans" element={only('loans', <LoansPage />)} />
          <Route path="loans/portfolio" element={only('portfolio', <LoanPortfolioPage />)} />
          <Route path="loans/applications" element={only('loan-applications', <LoanApplicationsPage />)} />
          <Route path="loans/applications/:id" element={only('loan-applications', <LoanApplicationPage />)} />
          <Route path="loans/:id" element={<LoanPage />} />
          <Route path="transfers/reviews" element={only('transfers', <TransferReviewsPage />)} />
          <Route path="support" element={only('support', <SupportQueuePage />)} />
          <Route path="support/:id" element={only('support', <SupportCasePage />)} />
          <Route path="vaults" element={only('vaults', <VaultsPage />)} />
          <Route path="admin/staff" element={only('staff', <StaffPage />)} />
          <Route path="admin/branches" element={only('branches', <BranchesPage />)} />
          <Route path="admin/jobs" element={only('jobs', <JobsPage />)} />
          <Route path="*" element={<NotFound />} />
        </Route>
      </Routes>
    </Suspense>
  )
}
