// SPDX-License-Identifier: AGPL-3.0-or-later
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, test } from 'vitest'
import { guidesAsText } from '../lib/join'
import { timeAgo } from '../lib/format'
import { admin, allPerms, json, mockApi, renderAt, type Handler } from '../test/helpers'

const template = {
  id: 'minecraft-java',
  name: 'Minecraft: Java Edition',
  summary: '',
  description: '',
  category: 'Games',
  icon: 'server',
  source: 'built-in',
  requirements: { minMemoryMiB: 512, recommendedMemoryMiB: 1024 },
  console: { input: 'stdin' },
  features: { players: true, bridge: true, playerAccess: false, packs: false, entryList: false, content: false },
  ports: [],
  configFiles: [],
  settings: [],
}

const instance = (over: Record<string, unknown> = {}) => ({
  id: 'abc123',
  name: 'Survival',
  templateId: 'minecraft-java',
  templateName: 'Minecraft: Java Edition',
  state: 'running',
  startedAt: '2026-12-21T09:00:00Z',
  autostart: false,
  eulaAccepted: true,
  ports: [],
  installed: {},
  oomKilled: false,
  createdAt: '2026-12-01T09:00:00Z',
  permissions: allPerms,
  ...over,
})

const person = (name: string, over: Record<string, unknown> = {}) => ({
  name,
  online: false,
  operator: false,
  allowed: false,
  banned: false,
  playSeconds: 0,
  ...over,
})

const people = (over: Record<string, unknown> = {}) => ({
  players: [
    person('Alex', { lastSeen: '2026-12-20T09:00:00Z', playSeconds: 7500, allowed: true }),
    person('Steve', { online: true }),
  ],
  actions: ['kick', 'ban', 'unban', 'op', 'deop', 'allow', 'disallow'],
  online: 1,
  max: 20,
  knowsNames: true,
  knowsBans: true,
  hasAllowlist: true,
  allowlistOn: false,
  editions: ['java', 'bedrock'],
  ...over,
})

const guides = [
  {
    title: 'On a computer (Java Edition)',
    address: 'play.example.org',
    steps: ['Open Minecraft.', 'Paste the address.'],
  },
  { title: 'On a phone', host: 'play.example.org', port: 19132, steps: ['See https://geysermc.org/wiki.'] },
]
const join = (over: Record<string, unknown> = {}) => ({
  name: 'Survival',
  game: 'Minecraft: Java Edition',
  place: 'internet',
  available: true,
  guides,
  ...over,
})
const bridge = (over: Record<string, unknown> = {}) => ({
  enabled: false,
  supported: true,
  flavors: ['paper'],
  addons: ['Geyser', 'Floodgate'],
  missing: [],
  ports: [],
  ...over,
})

const routes = (over: Record<string, Handler> = {}): Record<string, Handler> => ({
  'GET /api/v1/status': () => json(200, { setupRequired: false }),
  'GET /api/v1/auth/session': () => json(200, admin),
  'GET /api/v1/templates': () => json(200, { templates: [template] }),
  'GET /api/v1/instances/abc123': () => json(200, instance()),
  'GET /api/v1/instances/abc123/people': () => json(200, people()),
  'GET /api/v1/instances/abc123/join': () => json(200, join()),
  'GET /api/v1/instances/abc123/bridge': () => json(200, bridge()),
  ...over,
})

test('a player is kicked at once, but banned only after a question', async () => {
  const sent: unknown[] = []
  mockApi(
    routes({
      'POST /api/v1/instances/abc123/people/action': async (req) => {
        sent.push(await req.json())
        return json(200, { reply: 'Kicked Steve' })
      },
    }),
  )
  const user = userEvent.setup()
  renderAt('/instances/abc123/players')
  expect(await screen.findByText('1 of 20 online')).toBeVisible()
  expect(screen.getByText(/played 2 h 5 min/)).toBeVisible()
  await user.click(screen.getByRole('button', { name: 'Manage Steve' }))
  await user.click(screen.getByRole('button', { name: 'Kick' }))
  expect(await screen.findByText('Kicked Steve')).toBeVisible()
  expect(sent).toEqual([{ action: 'kick', name: 'Steve' }])

  await user.click(screen.getByRole('button', { name: 'Ban' }))
  const dialog = screen.getByRole('dialog', { name: 'Ban Steve?' })
  expect(sent).toHaveLength(1)
  await user.click(within(dialog).getByRole('button', { name: 'Ban' }))
  await waitFor(() => expect(sent).toHaveLength(2))
})

test('a mistyped whitelist name shows why and stays in the box', async () => {
  let body: unknown
  mockApi(
    routes({
      'POST /api/v1/instances/abc123/people/action': async (req) => {
        body = await req.json()
        return json(422, { detail: 'There is no Minecraft Java account called ntoch.' })
      },
    }),
  )
  const user = userEvent.setup()
  renderAt('/instances/abc123/players')
  expect(await screen.findByText(/The whitelist is off/)).toBeVisible()
  await user.selectOptions(screen.getByLabelText('Plays on'), 'bedrock')
  await user.selectOptions(screen.getByLabelText('Plays on'), 'java')
  await user.type(screen.getByLabelText('Minecraft name'), 'ntoch')
  await user.click(screen.getByRole('button', { name: 'Add' }))
  expect((await screen.findAllByText(/no Minecraft Java account/))[0]).toBeVisible()
  expect(screen.getByLabelText('Minecraft name')).toHaveValue('ntoch')
  expect(body).toEqual({ action: 'allow', name: 'ntoch', edition: 'java' })
})

test('someone who may only look sees no buttons', async () => {
  mockApi(routes({ 'GET /api/v1/instances/abc123': () => json(200, instance({ permissions: ['instance.view'] })) }))
  renderAt('/instances/abc123/players')
  expect((await screen.findAllByText('Alex'))[0]).toBeVisible()
  expect(screen.queryByRole('button', { name: /Manage|Remove Alex/ })).toBeNull()
  expect(screen.queryByRole('button', { name: 'Add' })).toBeNull()
})

test('the join tab turns the link on and shows it', async () => {
  let body: unknown
  mockApi(
    routes({
      'PUT /api/v1/instances/abc123/join': async (req) => {
        body = await req.json()
        return json(200, join({ token: 'secret-token' }))
      },
    }),
  )
  const user = userEvent.setup()
  renderAt('/instances/abc123/join')
  await user.click(await screen.findByLabelText('A link for friends'))
  expect(await screen.findByText(/\/join\/secret-token$/)).toBeVisible()
  expect(body).toEqual({ place: 'internet', link: true })
})

test('letting Bedrock players in needs a stopped server', async () => {
  mockApi(routes())
  renderAt('/instances/abc123/join')
  expect(await screen.findByLabelText('Let Bedrock players join')).toBeDisabled()
  expect(screen.getByText(/Stop the server first/)).toBeVisible()
})

test('Bedrock players can be let in on a stopped server', async () => {
  let body: unknown
  mockApi(
    routes({
      'GET /api/v1/instances/abc123': () => json(200, instance({ state: 'stopped', startedAt: undefined })),
      'PUT /api/v1/instances/abc123/bridge': async (req) => {
        body = await req.json()
        return json(200, bridge({ enabled: true, ports: [{ port: 19132, protocol: 'tcp' }] }))
      },
    }),
  )
  const user = userEvent.setup()
  renderAt('/instances/abc123/join')
  await user.click(await screen.findByLabelText('Let Bedrock players join'))
  await waitFor(() => expect(body).toEqual({ enabled: true }))
})

test('friends open the link without an account', async () => {
  mockApi({
    'GET /api/v1/join/tok': () =>
      json(200, { name: 'Survival', game: 'Minecraft', open: true, state: '', canAsk: false, available: true, guides }),
  })
  renderAt('/join/tok')
  expect(await screen.findByRole('heading', { name: 'Join Survival' })).toBeVisible()
  expect(screen.getByText('19132')).toBeVisible()
  expect(screen.getByRole('link', { name: /geysermc/ })).toHaveAttribute('href', 'https://geysermc.org/wiki')
})

test('a link that was turned off says so', async () => {
  mockApi({ 'GET /api/v1/join/old': () => json(404, { detail: 'This link does not work any more.' }) })
  renderAt('/join/old')
  expect(await screen.findByText('This link does not work any more.')).toBeVisible()
})

test('instructions as text, and times in words', () => {
  expect(guidesAsText('Survival', guides)).toBe(
    'How to join Survival\n\nOn a computer (Java Edition)\nAddress: play.example.org\n1. Open Minecraft.\n2. Paste the address.\n\nOn a phone\nAddress: play.example.org\nPort: 19132\n1. See https://geysermc.org/wiki.',
  )
  const now = Date.parse('2026-12-21T12:00:00Z')
  expect(timeAgo('2026-12-21T11:59:40Z', now)).toBe('just now')
  expect(timeAgo('2026-12-21T09:30:00Z', now)).toBe('2 hours ago')
  expect(timeAgo('2026-12-20T11:00:00Z', now)).toBe('yesterday')
})
