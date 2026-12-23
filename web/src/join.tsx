// SPDX-License-Identifier: AGPL-3.0-or-later
// The public join page: a page of its own, without any of the panel in it.
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import './index.css'
import './lib/i18n'
import { syncBar } from './lib/theme'
import { JoinPage } from './pages/JoinPage'

syncBar()
const token = decodeURIComponent(/^\/join\/([^/]+)/.exec(window.location.pathname)?.[1] ?? '')
createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <QueryClientProvider client={new QueryClient()}>
      <JoinPage token={token} />
    </QueryClientProvider>
  </StrictMode>,
)
