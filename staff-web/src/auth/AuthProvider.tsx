import { useQueryClient } from '@tanstack/react-query'
import { useCallback, useEffect, useMemo, useState, type ReactNode } from 'react'
import type { ApiClient } from '../api/client'
import type { Staff } from '../api/types'
import { AuthContext, type AuthState } from './context'

interface Props {
  client: ApiClient
  loadMe: () => Promise<Staff>
  children: ReactNode
}

/**
 * AuthProvider knows who is signed in. After a reload it renews the session
 * from the stored refresh token; when the session can't be renewed, it signs
 * out and drops every cached answer.
 */
export function AuthProvider({ client, loadMe, children }: Props) {
  const queryClient = useQueryClient()
  const [me, setMe] = useState<Staff | null>(null)
  const [status, setStatus] = useState<AuthState['status']>(client.hasSession ? 'loading' : 'signedOut')

  const signedOut = useCallback(() => {
    setMe(null)
    setStatus('signedOut')
    queryClient.clear()
  }, [queryClient])

  useEffect(() => client.onSessionEnded(signedOut), [client, signedOut])

  useEffect(() => {
    if (!client.hasSession) return
    let cancelled = false
    client
      .restore()
      .then((ok) => (ok ? loadMe() : null))
      .then((staff) => {
        if (cancelled) return
        if (staff) {
          setMe(staff)
          setStatus('signedIn')
        } else signedOut()
      })
      .catch(() => !cancelled && signedOut())
    return () => {
      cancelled = true
    }
    // Once, on start.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  const login = useCallback(
    async (email: string, password: string) => {
      await client.login(email, password)
      const staff = await loadMe()
      queryClient.clear()
      setMe(staff)
      setStatus('signedIn')
    },
    [client, loadMe, queryClient],
  )

  const logout = useCallback(async () => {
    await client.logout()
    signedOut()
  }, [client, signedOut])

  const value = useMemo<AuthState>(() => ({ status, me, login, logout }), [status, me, login, logout])
  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>
}
