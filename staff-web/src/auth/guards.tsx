import { lazy, Suspense, type ReactNode } from 'react'
import { Navigate, useLocation } from 'react-router'
import type { Role } from '../api/types'
import { Spinner } from '../components/kit'
import { useAuth } from './context'
import { hasAnyRole } from './roles'

const Forbidden = lazy(() => import('../pages/StatusPages').then((m) => ({ default: m.Forbidden })))

export function FullPageSpin() {
  return (
    <div className="grid h-screen place-items-center bg-background">
      <Spinner label="Signing you in" />
    </div>
  )
}

/** RequireAuth sends anyone not signed in to the sign-in page, and back afterwards. */
export function RequireAuth({ children }: { children: ReactNode }) {
  const { status } = useAuth()
  const location = useLocation()
  if (status === 'loading') return <FullPageSpin />
  if (status === 'signedOut') return <Navigate to="/login" replace state={{ from: location.pathname }} />
  return <>{children}</>
}

/** RequireRole shows a page only to the roles it's for. */
export function RequireRole({ roles, children }: { roles: Role[]; children: ReactNode }) {
  const { me } = useAuth()
  if (!me || !hasAnyRole(me.roles, roles)) {
    return (
      <Suspense fallback={null}>
        <Forbidden />
      </Suspense>
    )
  }
  return <>{children}</>
}
