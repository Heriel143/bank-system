import { createContext, useContext } from 'react'
import type { Staff } from '../api/types'
import { can, type Permission } from './roles'

export interface AuthState {
  status: 'loading' | 'signedOut' | 'signedIn'
  me: Staff | null
  login: (email: string, password: string) => Promise<void>
  logout: () => Promise<void>
}

export const AuthContext = createContext<AuthState | null>(null)

export function useAuth(): AuthState {
  const ctx = useContext(AuthContext)
  if (!ctx) throw new Error('useAuth needs an AuthProvider')
  return ctx
}

/** useMe is the signed-in staff member: only for pages behind RequireAuth. */
export function useMe() {
  const { me } = useAuth()
  if (!me) throw new Error('useMe needs a signed-in member of staff')
  return me
}

export function useCan(permission: Permission): boolean {
  const { me } = useAuth()
  return me ? can(me.roles, permission) : false
}
