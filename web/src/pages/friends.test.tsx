// SPDX-License-Identifier: AGPL-3.0-or-later
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { JoinPage } from './JoinPage'
import { admin, allPerms, json, mockApi, renderAt, type Handler } from '../test/helpers'

const page = (over: Record<string, unknown> = {}) => ({
  name: 'Survival',
  game: 'Minecraft: Java Edition',
  canAsk: true,
  editions: ['java', 'bedrock'],
  state: '',
  open: false,
  guides: [],
  available: false,
  ...over,
})
const guides = [{ title: 'On a computer', address: 'play.example.org', steps: ['Open Minecraft.'] }]

beforeEach(() => localStorage.clear())

test('a friend asks, waits, and sees how to connect once let in', async () => {
  let now = page()
  let sent: unknown
  const codes: (string | null)[] = []
  mockApi({
    'GET /api/v1/join/tok': (req) => {
      codes.push(req.headers.get('X-Join-Code'))
      return json(200, now)
    },
    'POST /api/v1/join/tok/name': () => json(200, { status: 'found', name: 'Notch', face: 'data:image/png;base64,AA' }),
    'POST /api/v1/join/tok/requests': async (req) => {
      sent = await req.json()
      now = page({ state: 'waiting', player: 'Notch' })
      return json(201, { code: 'my-secret' })
    },
  })
  const user = userEvent.setup()
  renderAt('/join/tok')
  await user.type(await screen.findByLabelText('Your Minecraft name'), 'notch')
  await user.type(screen.getByLabelText('Message (optional)'), 'Hi!')
  expect(await screen.findByText('Is that you?')).toBeVisible()
  await user.click(screen.getByRole('button', { name: 'Ask to join' }))
  expect(await screen.findByText('Notch, your request is waiting')).toBeVisible()
  expect(sent).toEqual({ edition: 'java', name: 'notch', message: 'Hi!' })
  expect(codes).toEqual([null, 'my-secret'])
  expect(screen.queryByText('play.example.org')).toBeNull()
})

test('someone who was let in sees the steps and can hide', async () => {
  localStorage.setItem('hearthkeep-join-tok', 'c1')
  let hidden: unknown
  const open = page({ state: 'approved', player: 'Notch', open: true, available: true, guides, hidden: false })
  mockApi({
    'GET /api/v1/join/tok': () => json(200, open),
    'PUT /api/v1/join/tok/hidden': async (req) => {
      hidden = await req.json()
      return json(200, { ...open, hidden: true })
    },
  })
  const user = userEvent.setup()
  renderAt('/join/tok')
  expect(await screen.findByText("You're in, Notch")).toBeVisible()
  expect(screen.getByText('play.example.org')).toBeVisible()
  await user.click(screen.getByLabelText('Keep me off the leaderboards'))
  await waitFor(() => expect(screen.getByLabelText('Keep me off the leaderboards')).toBeChecked())
  expect(hidden).toEqual({ hidden: true })
})

test('a typo is caught before asking', async () => {
  mockApi({
    'GET /api/v1/join/tok': () => json(200, page({ editions: ['java'] })),
    'POST /api/v1/join/tok/name': () => json(200, { status: 'unknown', name: 'ntoch' }),
  })
  const user = userEvent.setup()
  renderAt('/join/tok')
  await user.type(await screen.findByLabelText('Your Minecraft name'), 'ntoch')
  await user.tab()
  expect(await screen.findByText(/There is no Minecraft account with this name/)).toBeVisible()
  expect(screen.getByRole('button', { name: 'Ask to join' })).toBeDisabled()
})

const template = {
  id: 'minecraft-java',
  name: 'Minecraft: Java Edition',
  features: { players: true, stats: true },
}
const inst = (over: Record<string, unknown> = {}) => ({
  id: 'abc123',
  name: 'Survival',
  templateId: 'minecraft-java',
  templateName: 'Minecraft: Java Edition',
  state: 'stopped',
  ports: [],
  permissions: allPerms,
  joinRequests: 1,
  ...over,
})
const join = (over: Record<string, unknown> = {}) => ({
  name: 'Survival',
  game: 'Minecraft',
  place: 'internet',
  available: true,
  guides,
  token: 'tok',
  showAddress: false,
  hasAllowlist: true,
  allowlistOn: true,
  ...over,
})
const request = (over: Record<string, unknown> = {}) => ({
  id: 7,
  edition: 'java',
  name: 'Notch',
  accountId: '069a79f4-44e9-4726-a5be-fca90e38aaf5',
  checked: true,
  message: '<b>Hi</b>',
  state: 'waiting',
  createdAt: new Date().toISOString(),
  ...over,
})
const panel = (over: Record<string, Handler> = {}): Record<string, Handler> => ({
  'GET /api/v1/status': () => json(200, { setupRequired: false }),
  'GET /api/v1/auth/session': () => json(200, admin),
  'GET /api/v1/templates': () => json(200, { templates: [template] }),
  'GET /api/v1/instances/abc123': () => json(200, inst()),
  'GET /api/v1/instances/abc123/join': () => json(200, join()),
  'GET /api/v1/instances/abc123/join/requests': () =>
    json(200, { requests: [request()], hasAllowlist: true, allowlistOn: true }),
  ...over,
})

test('the owner approves someone', async () => {
  let answer: unknown
  mockApi(
    panel({
      'POST /api/v1/instances/abc123/join/requests/7': async (req) => {
        answer = await req.json()
        return json(200, { requests: [], hasAllowlist: true, allowlistOn: true })
      },
    }),
  )
  const user = userEvent.setup()
  renderAt('/instances/abc123/join')
  expect(await screen.findByText('“<b>Hi</b>”')).toBeVisible()
  expect(screen.getByRole('link', { name: 'How to join 1 person wants to join' })).toBeVisible()
  await user.click(screen.getByRole('button', { name: 'Approve Notch' }))
  await waitFor(() => expect(answer).toEqual({ approve: true }))
})

test('approving while the whitelist is off asks first', async () => {
  const calls = mockApi(
    panel({
      'GET /api/v1/instances/abc123/join/requests': () =>
        json(200, { requests: [request()], hasAllowlist: true, allowlistOn: false }),
      'POST /api/v1/instances/abc123/join/requests/7': () => json(200, { requests: [] }),
    }),
  )
  const user = userEvent.setup()
  renderAt('/instances/abc123/join')
  await user.click(await screen.findByRole('button', { name: 'Approve Notch' }))
  const dialog = await screen.findByRole('dialog')
  expect(calls.some((c) => c.method === 'POST')).toBe(false)
  await user.click(within(dialog).getByRole('button', { name: 'Approve' }))
  await waitFor(() => expect(calls.some((c) => c.method === 'POST')).toBe(true))
})

test('people who may not answer see no requests', async () => {
  const perms = allPerms.filter((p) => p !== 'friends')
  const calls = mockApi(
    panel({
      'GET /api/v1/instances/abc123': () => json(200, inst({ permissions: perms, joinRequests: undefined })),
      'GET /api/v1/instances/abc123/join': () => json(200, join({ publicUrl: 'https://home.duckdns.org:8443' })),
    }),
  )
  renderAt('/instances/abc123/join')
  expect(await screen.findByText('https://home.duckdns.org:8443/join/tok')).toBeVisible()
  expect(screen.queryByText('Who wants to join')).toBeNull()
  expect(calls.some((c) => c.url.endsWith('/requests'))).toBe(false)
})

const seasons = [
  { number: 2, startedAt: '2026-06-01T00:00:00Z' },
  { number: 1, name: 'The first one', startedAt: '2026-01-01T00:00:00Z', endedAt: '2026-06-01T00:00:00Z' },
]

test('the leaderboards show who is first, and earlier seasons', async () => {
  const asked: string[] = []
  mockApi(
    panel({
      'GET /api/v1/instances/abc123/stats': (req) => {
        const season = new URL(req.url).searchParams.get('season') ?? ''
        asked.push(season)
        return json(200, {
          season: season === '1' ? 1 : 2,
          seasons,
          boards: [
            {
              id: 'falls',
              unit: 'count',
              fun: true,
              entries: [
                { accountId: 'a', name: 'Bob', value: 9 },
                { accountId: 'b', name: 'Eve', value: 2 },
              ],
            },
          ],
          players: [{ accountId: 'a', name: 'Bob', hidden: false }],
        })
      },
    }),
  )
  const user = userEvent.setup()
  renderAt('/instances/abc123/leaderboards')
  expect(await screen.findByRole('heading', { name: 'Most deaths by falling' })).toBeVisible()
  expect(screen.getAllByRole('listitem').some((l) => /1.*Bob.*9/.test(l.textContent ?? ''))).toBe(true)
  await user.selectOptions(screen.getByLabelText('Season'), 'The first one')
  await waitFor(() => expect(asked).toContain('1'))
})

test('a player has a page of their own', async () => {
  const id = '069a79f4-44e9-4726-a5be-fca90e38aaf5'
  let body: unknown
  mockApi(
    panel({
      [`GET /api/v1/instances/abc123/stats/players/${id}`]: () =>
        json(200, {
          accountId: id,
          name: 'Notch',
          hidden: false,
          season: 2,
          seasons,
          stats: [{ id: 'playtime', unit: 'seconds', value: 7200, rank: 1 }],
          blocks: [{ id: 'minecraft:stone', count: 1200 }],
          mobs: [],
          firsts: { nether: '2026-06-02T10:00:00Z' },
          updatedAt: new Date().toISOString(),
        }),
      [`PUT /api/v1/instances/abc123/stats/players/${id}/hidden`]: async (req) => {
        body = await req.json()
        return new Response(null, { status: 204 })
      },
    }),
  )
  const user = userEvent.setup()
  renderAt(`/instances/abc123/leaderboards/${id}`)
  expect(await screen.findByRole('heading', { name: 'Notch' })).toBeVisible()
  for (const text of ['2 h', 'First place', 'Went to the Nether', 'Stone', '1,200'])
    expect(screen.getByText(text)).toBeVisible()
  await user.click(screen.getByLabelText('Hide from the leaderboards'))
  await waitFor(() => expect(body).toEqual({ hidden: true }))
})

test('an admin turns the public join page on', async () => {
  const site = (over: Record<string, unknown> = {}) => ({
    enabled: false,
    port: 8443,
    state: 'off',
    forwarding: { enabled: false },
    hasName: true,
    ...over,
  })
  let now = site()
  let body: unknown
  mockApi(
    panel({
      'GET /api/v1/network': () =>
        json(200, { publicLookup: false, duckdns: { name: 'home', hasToken: true, updatedAt: null } }),
      'GET /api/v1/network/join-site': () => json(200, now),
      'PUT /api/v1/network/join-site': async (req) => {
        body = await req.json()
        now = site({ enabled: true, state: 'on', url: 'https://home.duckdns.org:8443' })
        return json(200, now)
      },
      'POST /api/v1/network/join-site/check': () =>
        json(200, { steps: [{ id: 'firewall', title: 'The firewall blocks it', status: 'fail', action: 'firewall' }] }),
    }),
  )
  const user = userEvent.setup()
  renderAt('/network')
  await user.click(await screen.findByLabelText('Turn on the public join page'))
  expect(await screen.findByText('https://home.duckdns.org:8443')).toBeVisible()
  expect(body).toEqual({ enabled: true, port: 8443, forward: false })
  await user.click(screen.getByRole('button', { name: 'Check the page' }))
  expect(await screen.findByText('The firewall blocks it')).toBeVisible()
  expect(screen.getByRole('button', { name: /Open the port/ })).toBeVisible()
})

test('a link without its code says that it is not complete', () => {
  const ask = vi.spyOn(globalThis, 'fetch')
  render(<JoinPage token="" />)
  expect(screen.getByRole('heading', { name: 'This link is not complete' })).toBeVisible()
  expect(ask).not.toHaveBeenCalled()
})

test('a refused port says so next to the port, until another one is typed', async () => {
  mockApi(
    panel({
      'GET /api/v1/network': () =>
        json(200, { publicLookup: false, duckdns: { name: 'home', hasToken: true, updatedAt: null } }),
      'GET /api/v1/network/join-site': () =>
        json(200, {
          enabled: true,
          port: 8443,
          state: 'on',
          url: 'https://home.duckdns.org:8443',
          forwarding: { enabled: false },
          hasName: true,
        }),
      'PUT /api/v1/network/join-site': () => json(422, { detail: 'Port 8420 belongs to the panel itself' }),
    }),
  )
  const user = userEvent.setup()
  renderAt('/network')
  await user.click(await screen.findByText('Advanced'))
  const port = screen.getByLabelText('Port')
  await user.clear(port)
  await user.type(port, '8420')
  await user.click(screen.getByRole('button', { name: 'Save port' }))
  expect(await screen.findByText(/belongs to the panel itself/)).toBeVisible()
  expect(port).toHaveAccessibleDescription(/belongs to the panel itself/)
  await user.type(port, '{Backspace}')
  expect(screen.queryByText(/belongs to the panel itself/)).toBeNull()
})
