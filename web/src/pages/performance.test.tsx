// SPDX-License-Identifier: AGPL-3.0-or-later
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, test } from 'vitest'
import rules from '../../../internal/controller/lag/rules.yaml?raw'
import { known } from '../lib/i18n'
import { admin, allPerms, host, json, mockApi, renderAt, type Handler } from '../test/helpers'

const B = '/api/v1/instances/abc123'
const template = {
  id: 'minecraft-java',
  name: 'Minecraft: Java Edition',
  features: { performance: true, stats: true },
  requirements: {},
  console: { input: 'stdin' },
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
  installedAt: '2026-12-01T09:00:00Z',
  ports: [],
  installed: { version: '26.4.1', flavor: 'paper' },
  createdAt: '2026-12-01T09:00:00Z',
  permissions: allPerms,
  map: false,
  ...over,
})
const tool = (id: string, name: string, over = {}) => ({
  id,
  name,
  supported: true,
  tooOld: false,
  installed: true,
  restart: false,
  ...over,
})
const spark = tool('spark', 'spark')
const chunky = tool('chunky', 'Chunky')
const bluemap = tool('bluemap', 'BlueMap')
const GB = 1024 ** 3
const mapSettings = (over = {}) => ({
  tool: { ...bluemap, installed: false },
  enabled: false,
  idleOnly: true,
  showPlayers: true,
  hidden: [],
  diskBytes: 0,
  expectBytes: GB,
  freeBytes: 50 * GB,
  ...over,
})
const report = (over = {}) => ({
  verdict: 'bad',
  clear: true,
  parts: true,
  tps: 11.2,
  mspt: { Mean: 80, Max: 200, Min: 10, Median: 82, P95: 120 },
  ping: { Mean: 20, Max: 20, Min: 20, Median: 20, P95: 20 },
  players: 2,
  entities: 700,
  chunks: 900,
  heapUsed: GB,
  heapMax: 2 * GB,
  gcShare: 0.01,
  cpuServer: 0.3,
  cpuMachine: 0.4,
  steal: 0,
  causes: [
    { kind: 'crowd', what: 'cow', count: 412, x: 120, z: -340, world: 'world', share: 0.6, ms: 48, major: true },
    { kind: 'hoppers', share: 0.1, ms: 8, major: false },
  ],
  ...over,
})
const routes = (over: Record<string, Handler> = {}, inst = instance()): Record<string, Handler> => ({
  'GET /api/v1/status': () => json(200, { setupRequired: false }),
  'GET /api/v1/auth/session': () => json(200, admin),
  'GET /api/v1/host': () => json(200, host),
  'GET /api/v1/templates': () => json(200, { templates: [template] }),
  [`GET ${B}`]: () => json(200, inst),
  [`GET ${B}/lag`]: () => json(200, { tool: spark }),
  [`GET ${B}/pregen`]: () => json(200, { tool: chunky, freeBytes: 50 * GB }),
  [`GET ${B}/map/settings`]: () => json(200, mapSettings()),
  [`GET ${B}/settings`]: () => json(200, { values: { simulation_distance: 10 } }),
  [`GET ${B}/stats`]: () =>
    json(200, { players: [{ accountId: '8667ba71-b85a-4004-af54-457a9734eed7', name: 'Steve', hidden: false }] }),
  ...over,
})

test('every kind of cause has a sentence and advice', () => {
  const kinds = [...rules.split('\nparts:')[1]!.matchAll(/^ {2}([a-z]+):/gm)].map((m) => m[1]!)
  expect(kinds.length).toBeGreaterThan(10)
  kinds.push('crowd', 'plugin', 'memory', 'host', 'steal', 'ping', 'pregen')
  expect(kinds.filter((k) => !known(`performance:cause_${k}`) || !known(`performance:fix_${k}`))).toEqual([])
})

test('says in plain words why it lags, and offers a fix that can be undone', async () => {
  const user = userEvent.setup()
  const calls = mockApi(
    routes({
      [`POST ${B}/lag`]: () => json(200, { tool: spark, at: '2026-12-23T08:00:00Z', report: report() }),
      [`PUT ${B}/settings`]: () => json(200, { values: {}, restartRequired: true }),
    }),
  )
  renderAt('/instances/abc123/performance')
  await user.click(await screen.findByRole('button', { name: 'Find out why' }))
  expect(await screen.findByText('The server cannot keep up')).toBeInTheDocument()
  const causes = screen.getByRole('list', { name: 'What takes the most time' })
  expect(within(causes).getByText('Too many in one place: 412 × Cow')).toBeInTheDocument()
  expect(within(causes).getByText(/X 120, Z -340 in the Overworld/)).toBeInTheDocument()
  expect(screen.getByText('1 other thing takes some time')).toBeInTheDocument()
  await user.click(await within(causes).findByRole('button', { name: 'Lower the simulation distance from 10 to 7' }))
  expect(await screen.findByText('Saved. It is used from the next start on.')).toBeInTheDocument()
  const put = calls.find((c) => c.method === 'PUT')!
  expect(await put.json()).toEqual({ values: { simulation_distance: 7 } })
})

test('says so when the cause is unclear', async () => {
  mockApi(
    routes({
      [`GET ${B}/lag`]: () =>
        json(200, { tool: spark, at: '2026-12-23T08:00:00Z', report: report({ clear: false, causes: [] }) }),
    }),
  )
  renderAt('/instances/abc123/performance')
  expect(await screen.findByText(/Nothing stands out/)).toBeInTheDocument()
  expect(screen.getByRole('link', { name: 'Download the raw report' })).toHaveAttribute('href', `${B}/lag/profile`)
})

test('explains why a server type cannot do it', async () => {
  const no = { supported: false, installed: false }
  mockApi(
    routes({
      [`GET ${B}/lag`]: () => json(200, { tool: { ...spark, ...no, tooOld: true } }),
      [`GET ${B}/pregen`]: () => json(200, { tool: { ...chunky, ...no }, freeBytes: GB }),
      [`GET ${B}/map/settings`]: () => json(200, mapSettings({ tool: { ...bluemap, ...no } })),
    }),
  )
  renderAt('/instances/abc123/performance')
  expect(await screen.findByText('On this server type, spark needs Minecraft 1.21 or newer.')).toBeInTheDocument()
  expect(await screen.findByText(/^Chunky needs Paper/)).toBeInTheDocument()
  expect(await screen.findByText(/^BlueMap needs Paper/)).toBeInTheDocument()
  expect(screen.queryByRole('switch')).not.toBeInTheDocument()
})

test('shows time and disk space before the world is made in advance', async () => {
  const user = userEvent.setup()
  const job = {
    state: 'measured',
    waiting: false,
    dimension: 'the_nether',
    x: 0,
    z: 0,
    radius: 2500,
    shape: 'square',
    chunks: 900,
    total: 98_000,
    needBytes: GB,
    seconds: 2400,
    measured: true,
  }
  const calls = mockApi(
    routes({
      [`POST ${B}/pregen`]: () => json(200, { tool: chunky, freeBytes: 50 * GB, job }),
      [`POST ${B}/pregen/start`]: () =>
        json(200, { tool: chunky, freeBytes: 50 * GB, job: { ...job, state: 'running', waiting: true } }),
    }),
  )
  renderAt('/instances/abc123/performance')
  await user.click(await screen.findByRole('radio', { name: /Medium/ }))
  await user.selectOptions(screen.getByLabelText('Where'), 'the_nether')
  await user.click(screen.getByRole('button', { name: 'See what it takes' }))
  expect(await screen.findByText('Ready when you are')).toBeInTheDocument()
  expect(await calls.find((c) => c.method === 'POST')!.json()).toEqual({
    dimension: 'the_nether',
    shape: 'square',
    radius: 2500,
    x: 0,
    z: 0,
  })
  expect(screen.getByText(/About 1(\.0)? GiB of 50(\.0)? GiB free/)).toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Start making it' }))
  expect(await screen.findByText('Waiting until nobody plays and the server is awake')).toBeInTheDocument()
})

test('turning the map on shows the cost and asks about the textures', async () => {
  const user = userEvent.setup()
  const calls = mockApi(
    routes({
      [`PUT ${B}/map/settings`]: () =>
        json(
          200,
          mapSettings({ enabled: true, tool: { ...bluemap, restart: true }, publicPath: '/map/secretsecret/' }),
        ),
    }),
  )
  renderAt('/instances/abc123/performance')
  await user.click(await screen.findByRole('switch', { name: 'Show a live map' }))
  const dialog = await screen.findByRole('dialog')
  expect(within(dialog).getByText(/about 1(\.0)? GiB for what is explored/)).toBeInTheDocument()
  await user.click(within(dialog).getByRole('checkbox', { name: /I own Minecraft/ }))
  await user.click(within(dialog).getByRole('button', { name: 'Turn the map on' }))
  await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  expect(await calls.find((c) => c.method === 'PUT')!.json()).toMatchObject({ enabled: true, accept: true })
  expect(await screen.findByText('Restart the server once')).toBeInTheDocument()
  expect(screen.getByText(/\/map\/secretsecret\/$/)).toBeInTheDocument()
  // Hiding one player.
  await user.click(await screen.findByRole('checkbox', { name: 'Steve' }))
  const last = calls.filter((c) => c.method === 'PUT').at(-1)!
  expect(await last.json()).toMatchObject({ hidden: ['8667ba71-b85a-4004-af54-457a9734eed7'], public: true })
})

test('friends get the map in a locked-off frame, and no Performance page', async () => {
  const friend = instance({ map: true, permissions: ['instance.view'] })
  mockApi(
    routes(
      {
        'GET /api/v1/auth/session': () =>
          json(200, { ...admin, user: { id: 2, username: 'tom', isAdmin: false }, permissions: [] }),
        [`GET ${B}/map`]: () => json(200, { enabled: true, ready: true, path: '/map/ticket/' }),
      },
      friend,
    ),
  )
  renderAt('/instances/abc123/map')
  const frame = await screen.findByTitle('Map of Survival')
  expect(frame).toHaveAttribute('src', '/map/ticket/')
  expect(frame.getAttribute('sandbox')).toBe('allow-scripts allow-pointer-lock')
  expect(screen.getByRole('link', { name: 'Map' })).toBeInTheDocument()
  expect(screen.queryByRole('link', { name: 'Performance' })).not.toBeInTheDocument()
})
