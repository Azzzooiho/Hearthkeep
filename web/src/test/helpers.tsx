// SPDX-License-Identifier: AGPL-3.0-or-later
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryHistory, RouterProvider } from '@tanstack/react-router'
import { render } from '@testing-library/react'
import { makeRouter } from '../router'

export type Handler = (req: Request) => Response | Promise<Response>

/** The look the server sends for every game server. */
export const look = { tagline: '', accent: '#3f7d2c', banner: 'hills', icon: 'pickaxe', game: 'hills', version: 0 }

// Servers and join pages always have a look; tests only name it when it matters.
function withLook(v: unknown): unknown {
  if (Array.isArray(v)) return v.map(withLook)
  if (!v || typeof v !== 'object' || 'look' in v) return v
  if ('templateId' in v || 'guides' in v) return { ...v, look }
  return 'instances' in v ? { ...v, instances: withLook(v.instances) } : v
}

export function json(status: number, body: unknown) {
  return new Response(JSON.stringify(withLook(body)), { status, headers: { 'Content-Type': 'application/json' } })
}

/** Vitest cannot read a jsdom Blob, so uploads arrive without a body. */
function withoutBlob(init?: RequestInit): RequestInit | undefined {
  return init?.body instanceof Blob ? { ...init, body: null } : init
}

export function mockApi(routes: Record<string, Handler>) {
  const calls: Request[] = []
  vi.stubGlobal('fetch', async (input: RequestInfo | URL, init?: RequestInit) => {
    const req =
      input instanceof Request ? input : new Request(new URL(String(input), 'http://panel.test'), withoutBlob(init))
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

/** Every server permission, as an admin has them. */
export const allPerms = [
  'backups',
  'console.read',
  'console.write',
  'files.read',
  'files.write',
  'friends',
  'tunnels',
  'memory',
  'gamerules',
  'instance.manage',
  'instance.view',
  'memories',
  'performance',
  'power',
  'racing',
  'schedule',
  'seasons',
  'settings',
]

export const admin = {
  user: { id: 1, username: 'admin', isAdmin: true },
  csrfToken: 'csrf-1',
  version: 'dev',
  permissions: [...allPerms, 'instances.create'],
}
export const host = {
  host: {
    hostname: 'vm',
    osName: 'Debian GNU/Linux 12 (bookworm)',
    osId: 'debian',
    osVersionId: '12',
    kernel: '6.1',
    arch: 'amd64',
    cpuCount: 4,
    memoryTotalBytes: 8 * 1024 ** 3,
    memoryAvailableBytes: 6 * 1024 ** 3,
    virtualization: 'lxc',
    isContainer: true,
    cgroupVersion: 'v2',
    dataDiskTotalBytes: 100 * 1024 ** 3,
    dataDiskFreeBytes: 80 * 1024 ** 3,
  },
  docker: { reachable: true, serverVersion: '29.1.0', rootless: false, containersRunning: 0 },
  warnings: [{ code: 'proxmox_lxc', severity: 'warning', message: 'Docker inside LXC needs nesting enabled.' }],
}

/** A WebSocket the test drives by hand. */
export class FakeSocket {
  static last: FakeSocket | null = null
  static OPEN = 1
  readyState = 0
  sent: string[] = []
  onopen: (() => void) | null = null
  onmessage: ((e: { data: string }) => void) | null = null
  onclose: (() => void) | null = null
  constructor(public url: string) {
    FakeSocket.last = this
  }
  send(d: string) {
    this.sent.push(d)
  }
  close() {
    this.readyState = 3
  }
  open() {
    this.readyState = 1
    this.onopen?.()
  }
  push(m: unknown) {
    this.onmessage?.({ data: JSON.stringify(m) })
  }
}
