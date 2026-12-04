import { Button, Result } from 'antd'
import { lazy, type ReactNode } from 'react'
import { Link, Route, Routes } from 'react-router'
import { RequireAuth, RequireRole } from './auth/guards'
import { navItems } from './auth/roles'
import { AppLayout } from './components/AppLayout'
import { ChangePasswordPage } from './pages/ChangePasswordPage'
import { LoginPage } from './pages/LoginPage'

// Each page loads when it's first opened.
const AccountPage = lazy(() => import('./pages/AccountPage').then((m) => ({ default: m.AccountPage })))
const ApprovalsPage = lazy(() => import('./pages/ApprovalsPage').then((m) => ({ default: m.ApprovalsPage })))
const BranchesPage = lazy(() => import('./pages/BranchesPage').then((m) => ({ default: m.BranchesPage })))
const CustomerPage = lazy(() => import('./pages/CustomerPage').then((m) => ({ default: m.CustomerPage })))
const CustomersPage = lazy(() => import('./pages/CustomersPage').then((m) => ({ default: m.CustomersPage })))
const DormantAccountsPage = lazy(() => import('./pages/DormantAccountsPage').then((m) => ({ default: m.DormantAccountsPage })))
const JobsPage = lazy(() => import('./pages/JobsPage').then((m) => ({ default: m.JobsPage })))
const TransferReviewsPage = lazy(() => import('./pages/TransferReviewsPage').then((m) => ({ default: m.TransferReviewsPage })))
const DashboardPage = lazy(() => import('./pages/DashboardPage').then((m) => ({ default: m.DashboardPage })))
const KycQueuePage = lazy(() => import('./pages/KycQueuePage').then((m) => ({ default: m.KycQueuePage })))
const StaffPage = lazy(() => import('./pages/StaffPage').then((m) => ({ default: m.StaffPage })))
const TellerPage = lazy(() => import('./pages/TellerPage').then((m) => ({ default: m.TellerPage })))
const VaultsPage = lazy(() => import('./pages/VaultsPage').then((m) => ({ default: m.VaultsPage })))

/** only guards a page with the roles its menu item has. */
function only(key: string, page: ReactNode) {
  const item = navItems.find((i) => i.key === key)!
  return <RequireRole roles={item.roles}>{page}</RequireRole>
}

export function AppRoutes() {
  return (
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
        <Route path="transfers/reviews" element={only('transfers', <TransferReviewsPage />)} />
        <Route path="vaults" element={only('vaults', <VaultsPage />)} />
        <Route path="admin/staff" element={only('staff', <StaffPage />)} />
        <Route path="admin/branches" element={only('branches', <BranchesPage />)} />
        <Route path="admin/jobs" element={only('jobs', <JobsPage />)} />
        <Route
          path="*"
          element={<Result status="404" title="Page not found" extra={<Link to="/"><Button type="primary">Dashboard</Button></Link>} />}
        />
      </Route>
    </Routes>
  )
}
