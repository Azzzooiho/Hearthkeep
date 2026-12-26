// SPDX-License-Identifier: AGPL-3.0-or-later
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, test, vi } from 'vitest'
import { admin, allPerms, json, mockApi, renderAt, type Handler } from '../test/helpers'

const ports = [
  { name: 'game', label: 'Game', protocol: 'tcp', port: 1024, public: true, standard: 25565 },
  { name: 'rcon', label: 'RCON', protocol: 'tcp', port: 25575, public: false, standard: 25575 },
]

const instance = (over: Record<string, unknown> = {}) => ({
  id: 'abc123',
  name: 'Survival',
  templateId: 'minecraft-java',
  templateName: 'Minecraft: Java Edition',
  state: 'stopped',
  autostart: false,
  eulaAccepted: true,
  ports,
  installed: {},
  oomKilled: false,
  createdAt: '2026-12-01T09:00:00Z',
  permissions: allPerms,
  ...over,
})

const network = (over: Record<string, unknown> = {}) => ({
  ports,
  addresses: [
    { place: 'home', address: '192.168.1.20:1024' },
    { place: 'internet', address: 'myhome.duckdns.org:1024' },
    { place: 'tailscale', address: '100.101.1.2:1024' },
  ],
  forwardTo: '192.168.1.20',
  forwarding: { enabled: false },
  outsideTest: 'mcstatus.io',
  ...over,
})

const viewer = { ...admin, user: { id: 2, username: 'friend', isAdmin: false } }

const routes = (over: Record<string, Handler> = {}): Record<string, Handler> => ({
  'GET /api/v1/status': () => json(200, { setupRequired: false }),
  'GET /api/v1/auth/session': () => json(200, admin),
  'GET /api/v1/instances/abc123': () => json(200, instance()),
  'GET /api/v1/instances/abc123/network': () => json(200, network()),
  ...over,
})

const tab = '/instances/abc123/network'

afterEach(() => vi.unstubAllGlobals())

test('how to join shows every address and copies it on a plain http page', async () => {
  mockApi(
    routes({
      'GET /api/v1/instances/abc123/join': () =>
        json(200, { place: 'home', name: 'Survival', available: false, guides: [], showAddress: false }),
    }),
  )
  // Browsers have no clipboard API on http://192.168….
  const user = userEvent.setup()
  vi.stubGlobal('navigator', Object.create(navigator, { clipboard: { value: undefined } }))
  let copied = ''
  document.execCommand = vi.fn(() => {
    copied = (document.activeElement as HTMLTextAreaElement).value
    return true
  })
  renderAt('/instances/abc123/join')
  await user.click(await screen.findByText('All addresses of this server'))
  expect(screen.getByText('192.168.1.20:1024')).toBeInTheDocument()
  expect(screen.getByText('100.101.1.2:1024')).toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Copy the address: Over the internet' }))
  expect(copied).toBe('myhome.duckdns.org:1024')
})

test('the check lists each step, stops at the problem and can open the firewall', async () => {
  let fixed = false
  const asked: unknown[] = []
  mockApi(
    routes({
      'POST /api/v1/instances/abc123/network/check': async (req) => {
        asked.push(await req.json())
        return json(200, {
          steps: [
            { id: 'server', title: 'The server is running and listening', status: 'ok', fixes: [] },
            fixed
              ? { id: 'firewall', title: "This machine's firewall lets players in", status: 'ok', fixes: [] }
              : {
                  id: 'firewall',
                  title: "This machine's firewall lets players in",
                  status: 'fail',
                  detail: 'The firewall on this machine (ufw) blocks port 1024 (TCP).',
                  fixes: ['An admin can open the server’s ports with one click.'],
                  action: 'firewall',
                },
            {
              id: 'internet',
              title: 'It can be reached from the internet',
              status: fixed ? 'ok' : 'skipped',
              fixes: [],
            },
          ],
        })
      },
      'POST /api/v1/instances/abc123/network/firewall': () => {
        fixed = true
        return new Response(null, { status: 204 })
      },
    }),
  )
  const user = userEvent.setup()
  renderAt(tab)
  expect(await screen.findByText(/mcstatus\.io/)).toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Check connection' }))
  expect(await screen.findByText(/Found a problem/)).toBeInTheDocument()
  expect(screen.getByRole('img', { name: 'Problem' })).toBeInTheDocument()
  expect(screen.getByRole('img', { name: 'Not checked' })).toBeInTheDocument()
  expect(screen.getByText(/mobile data/)).toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Open the port in the firewall' }))
  expect(await screen.findByText(/Everything works/)).toBeInTheDocument()
  expect(asked).toEqual([{ outside: true }, { outside: true }])
})

test('automatic opening shows why the router refused and keeps the manual steps', async () => {
  mockApi(
    routes({
      'PUT /api/v1/instances/abc123/network/forwarding': () =>
        json(200, network({ forwarding: { enabled: true, state: 'failed', message: 'Your router refused.' } })),
    }),
  )
  const user = userEvent.setup()
  renderAt(tab)
  await user.click(await screen.findByRole('switch', { name: 'Open this port on my router automatically' }))
  expect(await screen.findByText(/Your router refused\./)).toBeInTheDocument()
  const row = within(screen.getByRole('table')).getByRole('row', { name: /1024/ })
  expect(row).toHaveTextContent('1024TCP192.168.1.20')
})

test('someone who is not an admin cannot change the router or the firewall', async () => {
  mockApi(routes({ 'GET /api/v1/auth/session': () => json(200, viewer) }))
  renderAt(tab)
  expect(await screen.findByRole('table')).toBeInTheDocument()
  expect(screen.queryByRole('switch')).toBeNull()
})

test('an unusual port is explained and the standard one is one click away', async () => {
  let saved: unknown
  mockApi(
    routes({
      'PUT /api/v1/instances/abc123/ports': async (req) => {
        saved = await req.json()
        return json(200, instance())
      },
    }),
  )
  const user = userEvent.setup()
  renderAt(tab)
  expect(await screen.findByText(/not on the standard port 25565/)).toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Use the standard port' }))
  await user.click(screen.getByRole('button', { name: 'Save ports' }))
  await waitFor(() => expect(saved).toEqual({ ports: { game: 25565, rcon: 25575 } }))
})

test('a port that follows another one is shown, moves along, and is not sent', async () => {
  const pair = [
    { name: 'game', label: 'Game', protocol: 'udp', port: 7779, public: true, standard: 7777 },
    {
      name: 'peer',
      label: 'Second game port',
      protocol: 'udp',
      port: 7780,
      public: true,
      standard: 7778,
      follows: 'game',
    },
  ]
  let saved: unknown
  mockApi(
    routes({
      'GET /api/v1/instances/abc123': () => json(200, instance({ ports: pair })),
      'GET /api/v1/instances/abc123/network': () => json(200, network({ ports: pair })),
      'PUT /api/v1/instances/abc123/ports': async (req) => {
        saved = await req.json()
        return json(200, instance({ ports: pair }))
      },
    }),
  )
  const user = userEvent.setup()
  renderAt(tab)
  expect(await screen.findByText(/^Second game port: 7780 \(UDP\)/)).toHaveTextContent('the number after Game')
  expect(screen.queryByRole('textbox', { name: /Second game port/ })).toBeNull()
  await user.click(screen.getByRole('button', { name: 'Use the standard port' }))
  expect(screen.getByText(/^Second game port: 7778/)).toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Save ports' }))
  await waitFor(() => expect(saved).toEqual({ ports: { game: 7777 } }))
})

test('DuckDNS can be set up, shows a wrong token, and never shows the saved one', async () => {
  let body: unknown
  const settings = (duckdns: Record<string, unknown>) => ({ publicLookup: true, publicIp: '203.0.113.7', duckdns })
  mockApi(
    routes({
      'GET /api/v1/network': () => json(200, settings({ name: '', hasToken: false })),
      'PUT /api/v1/network/duckdns': async (req) => {
        body = await req.json()
        return json(200, settings({ name: 'myhome', hasToken: true, error: 'DuckDNS refused the name or the token' }))
      },
    }),
  )
  const user = userEvent.setup()
  renderAt('/network')
  expect(await screen.findByText('203.0.113.7')).toBeInTheDocument()
  await user.type(screen.getByLabelText('Name'), 'myhome')
  await user.type(screen.getByLabelText('Token'), 'secret-token')
  await user.click(screen.getByRole('button', { name: 'Save and try it' }))
  expect(await screen.findByText(/refused the name or the token/)).toBeInTheDocument()
  expect(body).toEqual({ name: 'myhome', token: 'secret-token' })
  expect(screen.getByLabelText('Token')).toHaveValue('')
})

test('a game check-host.net would test asks first, because the result is public', async () => {
  let asked: unknown
  mockApi(
    routes({
      'GET /api/v1/instances/abc123/network': () => json(200, network({ outsideTest: 'check-host.net' })),
      'POST /api/v1/instances/abc123/network/check': async (req) => {
        asked = await req.json()
        return json(200, { steps: [] })
      },
    }),
  )
  const user = userEvent.setup()
  renderAt(tab)
  expect(await screen.findByText(/anyone with the link/)).toBeInTheDocument()
  expect(screen.getByRole('checkbox', { name: /Also test from the internet/ })).not.toBeChecked()
  await user.click(screen.getByRole('button', { name: 'Check connection' }))
  await waitFor(() => expect(asked).toEqual({ outside: false }))
})
