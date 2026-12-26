import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { StyleProvider } from '@ant-design/cssinjs'
import { App as AntApp, ConfigProvider } from 'antd'
import enGB from 'antd/locale/en_GB'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter } from 'react-router'
import { api, client } from './api'
import { ApiError } from './api/client'
import { AppRoutes } from './App'
import { AuthProvider } from './auth/AuthProvider'
import { Toaster } from './components/ui/sonner'
import { TooltipProvider } from './components/ui/tooltip'
import './index.css'
import { theme } from './theme'

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      staleTime: 10_000,
      refetchOnWindowFocus: false,
      // A refusal won't change on a second try; a network blip might.
      retry: (count, err) => !(err instanceof ApiError && err.status < 500) && count < 2,
    },
  },
})

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    {/* Ant Design draws in its own CSS layer, under Tailwind, until the last
        screen has moved to shadcn/ui. */}
    <StyleProvider layer>
      <ConfigProvider theme={theme} locale={enGB}>
        <AntApp>
          <TooltipProvider>
            <QueryClientProvider client={queryClient}>
              <BrowserRouter>
                <AuthProvider client={client} loadMe={api.me}>
                  <AppRoutes />
                </AuthProvider>
              </BrowserRouter>
            </QueryClientProvider>
            <Toaster position="top-center" richColors={false} />
          </TooltipProvider>
        </AntApp>
      </ConfigProvider>
    </StyleProvider>
  </StrictMode>,
)
