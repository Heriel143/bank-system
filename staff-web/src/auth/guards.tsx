import { Button, Result, Spin } from 'antd'
import type { ReactNode } from 'react'
import { Link, Navigate, useLocation } from 'react-router'
import type { Role } from '../api/types'
import { useAuth } from './context'
import { hasAnyRole } from './roles'

/** RequireAuth sends anyone not signed in to the sign-in page, and back afterwards. */
export function RequireAuth({ children }: { children: ReactNode }) {
  const { status } = useAuth()
  const location = useLocation()
  if (status === 'loading') {
    return (
      <div style={{ display: 'grid', placeItems: 'center', height: '100vh' }}>
        <Spin size="large" />
      </div>
    )
  }
  if (status === 'signedOut') return <Navigate to="/login" replace state={{ from: location.pathname }} />
  return <>{children}</>
}

/** RequireRole shows a page only to the roles it's for. */
export function RequireRole({ roles, children }: { roles: Role[]; children: ReactNode }) {
  const { me } = useAuth()
  if (!me || !hasAnyRole(me.roles, roles)) {
    return (
      <Result
        status="403"
        title="Not for your role"
        subTitle="This page is for other members of staff."
        extra={
          <Link to="/">
            <Button type="primary">Back to the dashboard</Button>
          </Link>
        }
      />
    )
  }
  return <>{children}</>
}
