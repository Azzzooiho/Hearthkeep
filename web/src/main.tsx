// SPDX-License-Identifier: AGPL-3.0-or-later
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { RouterProvider } from '@tanstack/react-router'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { onUnauthorized } from './api/client'
import { sessionQuery } from './api/hooks'
import './index.css'
import './lib/i18n'
import { setUpApp } from './lib/install'
import { pauseWhenHidden } from './lib/motion'
import { setUpSounds } from './lib/sounds'
import { syncBar } from './lib/theme'
import { makeRouter } from './router'

syncBar()
setUpApp()
pauseWhenHidden()
setUpSounds()

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      retry: (count, err) => count < 2 && !(err instanceof Error && 'status' in err && Number(err.status) < 500),
      refetchOnWindowFocus: true,
    },
  },
})
const router = makeRouter(queryClient)

// When any request finds the session gone, drop it and let the route
// guards send the user to the login page.
onUnauthorized(() => {
  queryClient.setQueryData(sessionQuery.queryKey, null)
  void router.invalidate()
})

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  </StrictMode>,
)
