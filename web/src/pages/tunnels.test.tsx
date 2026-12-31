// SPDX-License-Identifier: AGPL-3.0-or-later
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, test } from 'vitest'
import { admin, allPerms, json, mockApi, renderAt, type Handler } from '../test/helpers'

type Obj = Record<string, unknown>
const account = (o: Obj = {}) => ({
  connected: false,
  known: false,
  paid: false,
  verified: true,
  guest: false,
  notices: [],
  used: 0,
  running: false,
  servers: [],
  ...o,
})
const port = (o: Obj = {}) => ({
  name: 'game',
  label: 'Game',
  protocol: 'tcp',
  port: 25565,
  needsPaid: false,
  experimental: false,
  untested: false,
  pending: false,
  ...o,
})
const tunnel = (o: Obj = {}) => ({
  possible: true,
  connected: true,
  closed: false,
  on: false,
  real: false,
  geyser: false,
  canReal: false,
  canGeyser: false,
  running: true,
  restart: false,
  ready: false,
  joinSite: false,
  ports: [port()],
  ...o,
})
const address = 'silver-otter.gl.joinmc.link'
const ready = (o: Obj = {}) => tunnel({ on: true, ready: true, ports: [port({ address, host: address })], ...o })
const ports = [{ name: 'game', label: 'Game', protocol: 'tcp', port: 25565, public: true, standard: 25565 }]
const instance = (o: Obj = {}) => ({
  id: 'abc123',
  name: 'Survival',
  templateId: 'minecraft-java',
  templateName: 'Minecraft: Java Edition',
  state: 'running',
  autostart: false,
  eulaAccepted: true,
  ports,
  installed: {},
  oomKilled: false,
  createdAt: '2026-12-01T09:00:00Z',
  permissions: allPerms,
  ...o,
})
const network = (o: Obj = {}) => ({
  ports,
  addresses: [
    { place: 'home', address: '192.168.1.20' },
    { place: 'tunnel', address },
  ],
  forwardTo: '192.168.1.20',
  forwarding: { enabled: false },
  outsideTest: 'mcstatus.io',
  ...o,
})
const gates = (o: Obj = {}) => ({ closed: false, steps: [], ways: [], ...o })
const routes = (over: Record<string, Handler> = {}): Record<string, Handler> => ({
  'GET /api/v1/status': () => json(200, { setupRequired: false }),
  'GET /api/v1/auth/session': () => json(200, admin),
  'GET /api/v1/instances': () => json(200, { instances: [] }),
  'GET /api/v1/instances/abc123': () => json(200, instance()),
  'GET /api/v1/instances/abc123/network': () => json(200, network()),
  'GET /api/v1/network': () => json(200, { publicLookup: false, duckdns: { name: '', hasToken: false } }),
  'GET /api/v1/network/tunnel': () => json(200, account()),
  'GET /api/v1/safety/gates': () => json(200, gates()),
  'GET /api/v1/instances/abc123/tunnel': () => json(200, tunnel()),
  ...over,
})
const tab = '/instances/abc123/network'

afterEach(() => localStorage.clear())

test('connecting an account sends the owner to playit.gg and never asks for a password', async () => {
  let now = account()
  mockApi(
    routes({
      'GET /api/v1/network/tunnel': () => json(200, now),
      'POST /api/v1/network/tunnel/connect': () => {
        now = account({ linkUrl: 'https://playit.gg/claim/abc', linkState: 'waiting' })
        return json(200, now)
      },
      'DELETE /api/v1/network/tunnel/connect': () => {
        now = account()
        return json(200, now)
      },
    }),
  )
  const user = userEvent.setup()
  renderAt('/network')
  await user.click(await screen.findByRole('button', { name: 'Connect playit.gg' }))
  const link = await screen.findByRole('link', { name: 'Open playit.gg' })
  expect(link).toHaveAttribute('href', 'https://playit.gg/claim/abc')
  expect(link).toHaveAttribute('rel', 'noreferrer')
  expect(screen.getByText(/Waiting for you to open the page/)).toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Stop connecting' }))
  expect(await screen.findByRole('button', { name: 'Connect playit.gg' })).toBeInTheDocument()
})

test('a refusal on playit.gg is said, and it can be tried again', async () => {
  mockApi(
    routes({
      'GET /api/v1/network/tunnel': () =>
        json(200, account({ linkUrl: 'https://playit.gg/claim/abc', linkState: 'rejected' })),
    }),
  )
  renderAt('/network')
  expect(await screen.findByText(/This machine was refused on playit.gg/)).toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Connect playit.gg' })).toBeInTheDocument()
})

test('disconnecting warns first, and says when tunnels may be left', async () => {
  let now = account({ connected: true, known: true, servers: ['abc123'] })
  mockApi(
    routes({
      'GET /api/v1/network/tunnel': () => json(200, now),
      'DELETE /api/v1/network/tunnel': () => {
        now = account()
        return json(200, { left: true })
      },
    }),
  )
  const user = userEvent.setup()
  renderAt('/network')
  await user.click(await screen.findByRole('button', { name: 'Disconnect playit.gg' }))
  const dialog = await screen.findByRole('dialog')
  expect(within(dialog).getByText(/Friends can no longer join through it/)).toBeInTheDocument()
  await user.click(within(dialog).getByRole('button', { name: 'Disconnect playit.gg' }))
  expect(await screen.findByText(/old tunnels may still be in your list there/)).toBeInTheDocument()
})

test('the switch makes an address, and turning it off asks first', async () => {
  let now = tunnel()
  const sent: unknown[] = []
  mockApi(
    routes({
      'GET /api/v1/instances/abc123/tunnel': () => json(200, now),
      'PUT /api/v1/instances/abc123/tunnel': async (r) => {
        const b = (await r.json()) as { on: boolean }
        sent.push(b)
        now = b.on ? ready() : tunnel()
        return json(200, now)
      },
    }),
  )
  const user = userEvent.setup()
  renderAt(tab)
  expect(await screen.findByRole('heading', { name: 'Your router' })).toBeInTheDocument()
  await user.click(screen.getByRole('switch', { name: /Let friends join from anywhere/ }))
  expect(await screen.findByText('Ready. Friends can join with this address.')).toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Copy the address: Game' })).toBeInTheDocument()
  // The router's steps make way for closing the old way in.
  expect(screen.queryByRole('heading', { name: 'Your router' })).not.toBeInTheDocument()
  await user.click(screen.getByRole('switch', { name: /Let friends join from anywhere/ }))
  await user.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Turn off' }))
  await waitFor(() =>
    expect(sent).toEqual([
      { on: true, real: false, geyser: false },
      { on: false, real: false, geyser: false },
    ]),
  )
})

test('a game that needs the paid plan says so and gets no switch', async () => {
  mockApi(
    routes({
      'GET /api/v1/instances/abc123/tunnel': () => json(200, tunnel({ ports: [port({ needsPaid: true })] })),
    }),
  )
  renderAt(tab)
  expect(await screen.findByText('This game needs the paid plan of playit.gg')).toBeInTheDocument()
  expect(screen.queryByRole('switch', { name: /Let friends join from anywhere/ })).not.toBeInTheDocument()
  expect(screen.getByRole('heading', { name: 'Your router' })).toBeInTheDocument()
})

test('without the permission the switch only shows how it is', async () => {
  mockApi(
    routes({
      'GET /api/v1/auth/session': () =>
        json(200, { ...admin, user: { id: 2, username: 'friend', isAdmin: false }, permissions: [] }),
      'GET /api/v1/instances/abc123': () =>
        json(200, instance({ permissions: allPerms.filter((p) => p !== 'tunnels') })),
      'GET /api/v1/instances/abc123/tunnel': () => json(200, ready({ canReal: true })),
    }),
  )
  renderAt(tab)
  expect(await screen.findByRole('switch', { name: /Let friends join from anywhere/ })).toBeDisabled()
  expect(screen.queryByText('More choices')).not.toBeInTheDocument()
  expect(screen.queryByText('Close the old way in')).not.toBeInTheDocument()
})

test('switched off while the game still waits for playit.gg: says to restart', async () => {
  mockApi(routes({ 'GET /api/v1/instances/abc123/tunnel': () => json(200, tunnel({ canReal: true, restart: true })) }))
  renderAt(tab)
  expect(await screen.findByText(/^Restart the server\. It still expects everyone/)).toBeInTheDocument()
})

test('a new port, a problem and closed gates are never called ready', async () => {
  for (const [t, text] of [
    [
      ready({ ready: false, ports: [port({ newPort: 31000 })] }),
      /Restart the server to move it from port 25565 to 31000/,
    ],
    [ready({ ready: false, problem: 'offline', message: 'The tunnel is not up.' }), 'The tunnel is not up.'],
    [ready({ closed: true }), /comes back when an admin opens the gates/],
  ] as const) {
    mockApi(routes({ 'GET /api/v1/instances/abc123/tunnel': () => json(200, t) }))
    renderAt(tab)
    expect(await screen.findByText(text)).toBeInTheDocument()
    expect(screen.queryByText(/^Ready\./)).not.toBeInTheDocument()
    document.body.innerHTML = ''
  }
})

test('the guided move closes the port and only calls it closed when that is known', async () => {
  let result = 'unknown'
  let auto = true
  mockApi(
    routes({
      'GET /api/v1/instances/abc123/tunnel': () => json(200, ready()),
      'GET /api/v1/instances/abc123/network': () => json(200, network({ forwarding: { enabled: auto } })),
      'PUT /api/v1/instances/abc123/network/forwarding': async (r) => {
        auto = ((await r.json()) as { enabled: boolean }).enabled
        return json(200, network({ forwarding: { enabled: auto } }))
      },
      'POST /api/v1/instances/abc123/network/old-ports': () =>
        json(200, { ports: [{ protocol: 'tcp', port: 25565, result }] }),
    }),
  )
  const user = userEvent.setup()
  renderAt(tab)
  expect(
    await screen.findByText(`Send ${address} to a friend who is not at your home, and ask them to join.`),
  ).toBeVisible()
  expect(screen.getByText('25565 TCP to 192.168.1.20')).toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Close it on my router' }))
  expect(await screen.findByText('The panel has no port open on your router for this server.')).toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Check the old port' }))
  expect(await screen.findByText("Port 25565 (TCP): Hearthkeep can't tell.")).toBeInTheDocument()
  expect(screen.getByRole('heading', { name: 'Check that it is closed' })).toBeInTheDocument()
  result = 'closed'
  await user.click(screen.getByRole('button', { name: 'Check again' }))
  expect(await screen.findByText('Port 25565 (TCP) is closed.')).toBeInTheDocument()
  expect(screen.getByRole('heading', { name: 'Check that it is closed Done' })).toBeInTheDocument()
})

test('closing the gates asks once, shows each step, and opening shows what comes back', async () => {
  const ways = [
    { kind: 'tunnel', name: 'Survival' },
    { kind: 'game', name: 'Survival', port: 25565 },
    { kind: 'panel' },
  ]
  let now = gates({ ways })
  const posts: string[] = []
  const post =
    (name: string, next: Obj): Handler =>
    () => {
      posts.push(name)
      now = gates({ ways, ...next })
      return json(200, now)
    }
  const steps = (router: string) => [
    { id: 'firewall', result: 'done' },
    { id: 'tunnels', result: 'done' },
    { id: 'router', result: router, count: 1, detail: router === 'failed' ? 'the router did not answer' : undefined },
    { id: 'join_site', result: 'nothing' },
    { id: 'panel', result: 'skipped' },
  ]
  mockApi(
    routes({
      'GET /api/v1/safety': () => json(200, { status: 'ok', unknown: 0, checks: [], done: [] }),
      'GET /api/v1/safety/gate': () => json(200, { fence: true, panelLocal: false, firewall: 'ok' }),
      'GET /api/v1/safety/gates': () => json(200, now),
      'POST /api/v1/safety/gates/close': post('close', { closed: true, by: 'mia', steps: steps('failed') }),
      'POST /api/v1/safety/gates/retry': post('retry', { closed: true, by: 'mia', steps: steps('done') }),
      'POST /api/v1/safety/gates/open': post('open', {}),
    }),
  )
  const user = userEvent.setup()
  renderAt('/safety')
  await user.click(await screen.findByRole('button', { name: 'Close the gates' }))
  let dialog = await screen.findByRole('dialog')
  expect(within(dialog).getByText('Survival: joining through playit.gg')).toBeInTheDocument()
  expect(posts).toEqual([])
  await user.click(within(dialog).getByRole('button', { name: 'Close the gates' }))
  expect(await screen.findByRole('heading', { name: 'The gates are closed' })).toBeInTheDocument()
  expect(screen.getByText('The gates are closed. Nobody can join from the internet.')).toBeInTheDocument()
  expect(screen.getByText('the router did not answer')).toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Try the failed steps again' }))
  expect(await screen.findByText('Your router closed one port.')).toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Open the gates' }))
  dialog = await screen.findByRole('dialog')
  expect(within(dialog).getByText('Survival: joining through playit.gg')).toBeInTheDocument()
  // The panel was never closed, so it does not come back either.
  expect(within(dialog).queryByText(/^The panel, for everyone/)).not.toBeInTheDocument()
  await user.click(within(dialog).getByRole('button', { name: 'Open the gates' }))
  expect(await screen.findByRole('button', { name: 'Close the gates' })).toBeInTheDocument()
  expect(posts).toEqual(['close', 'retry', 'open'])
})
