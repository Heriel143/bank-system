import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render } from '@testing-library/react'
import { App as AntApp } from 'antd'
import type { ReactNode } from 'react'
import { MemoryRouter, Route, Routes } from 'react-router'
import { vi } from 'vitest'
import type { Staff } from '../api/types'
import { AuthContext } from '../auth/context'
import { Toaster } from '../components/ui/sonner'
import { TooltipProvider } from '../components/ui/tooltip'

/** renderAs renders a page at path, for route, signed in as me. */
export function renderAs(me: Staff, route: string, path: string, element: ReactNode) {
  const auth = { status: 'signedIn' as const, me, login: vi.fn(), logout: vi.fn() }
  return render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <AntApp>
        <TooltipProvider>
        <AuthContext.Provider value={auth}>
          <MemoryRouter initialEntries={[path]}>
            <Routes>
              <Route path={route} element={element} />
              <Route path="*" element={<p>elsewhere</p>} />
            </Routes>
          </MemoryRouter>
        </AuthContext.Provider>
        <Toaster />
        </TooltipProvider>
      </AntApp>
    </QueryClientProvider>,
  )
}
