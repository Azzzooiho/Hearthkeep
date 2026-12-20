// SPDX-License-Identifier: AGPL-3.0-or-later
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryHistory, RouterProvider } from '@tanstack/react-router'
import { render } from '@testing-library/react'
import { makeRouter } from '../router'

export type Handler = (req: Request) => Response | Promise<Response>

export function json(status: number, body: unknown) {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

export function mockApi(routes: Record<string, Handler>) {
  const calls: Request[] = []
  vi.stubGlobal('fetch', async (input: RequestInfo | URL, init?: RequestInit) => {
    const req = input instanceof Request ? input : new Request(new URL(String(input), 'http://panel.test'), init)
    calls.push(req)
    const key = `${req.method} ${new URL(req.url).pathname}`
    const h = routes[key]
    return h ? h(req) : json(404, { title: 'Not Found', status: 404 })
  })
  return calls
}

export function renderAt(path: string) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const router = makeRouter(qc, createMemoryHistory({ initialEntries: [path] }))
  render(
    <QueryClientProvider client={qc}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  )
  return router
}

export const admin = { user: { id: 1, username: 'admin', isAdmin: true }, csrfToken: 'csrf-1', version: 'dev' }
export const host = {
  host: {
    hostname: 'vm', osName: 'Debian GNU/Linux 12 (bookworm)', osId: 'debian', osVersionId: '12', kernel: '6.1', arch: 'amd64',
    cpuCount: 4, memoryTotalBytes: 8 * 1024 ** 3, memoryAvailableBytes: 6 * 1024 ** 3, virtualization: 'lxc',
    isContainer: true, cgroupVersion: 'v2', dataDiskTotalBytes: 100 * 1024 ** 3, dataDiskFreeBytes: 80 * 1024 ** 3,
  },
  docker: { reachable: true, serverVersion: '29.1.0', rootless: false, containersRunning: 0 },
  warnings: [{ code: 'proxmox_lxc', severity: 'warning', message: 'Docker inside LXC needs nesting enabled.' }],
}
