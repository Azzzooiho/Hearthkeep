// SPDX-License-Identifier: AGPL-3.0-or-later
import { act, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { admin, allPerms, FakeSocket, host, json, mockApi, renderAt } from '../test/helpers'

const template = {
  id: 'minecraft-java',
  name: 'Minecraft: Java Edition',
  summary: 'Vanilla or Paper.',
  description: '',
  category: 'Minecraft',
  icon: 'pickaxe',
  source: 'built-in',
  requirements: { minMemoryMiB: 1024, recommendedMemoryMiB: 4096 },
  eula: { title: 'Minecraft EULA', url: 'https://aka.ms/MinecraftEULA' },
  console: { input: 'stdin' },
  features: { playerAccess: false, packs: false, entryList: false, content: false },
  ports: [
    { name: 'game', label: 'Game', protocol: 'tcp', default: 25565, public: true, description: '' },
    { name: 'rcon', label: 'RCON', protocol: 'tcp', default: 25575, public: false, description: '' },
  ],
  configFiles: [{ path: 'server.properties', format: 'properties', managedKeys: ['server-port'] }],
  settings: [
    {
      key: 'flavor',
      label: 'Server type',
      group: 'Server',
      type: 'enum',
      default: 'paper',
      advanced: false,
      reinstall: true,
      options: [
        { value: 'vanilla', label: 'Vanilla' },
        { value: 'paper', label: 'Paper' },
        { value: 'fabric', label: 'Fabric' },
      ],
    },
    {
      key: 'version',
      label: 'Minecraft version',
      group: 'Server',
      type: 'string',
      default: 'latest',
      advanced: false,
      reinstall: true,
    },
    {
      key: 'loader_version',
      label: 'Loader version',
      group: 'Server',
      type: 'string',
      default: '',
      advanced: true,
      reinstall: true,
      when: { flavor: ['fabric'] },
    },
    {
      key: 'memory',
      label: 'Memory for Java (MiB)',
      group: 'Server',
      type: 'int',
      default: 4096,
      min: 512,
      max: 262144,
      advanced: false,
      reinstall: false,
    },
    {
      key: 'motd',
      label: 'Message of the day',
      group: 'Game',
      type: 'string',
      default: 'A Minecraft Server',
      advanced: false,
      reinstall: false,
    },
    { key: 'pvp', label: 'PvP', group: 'Game', type: 'bool', default: true, advanced: false, reinstall: false },
  ],
  hasVersions: true,
}

const instance = (over: Record<string, unknown> = {}) => ({
  id: 'abc123',
  name: 'Survival',
  templateId: 'minecraft-java',
  templateName: 'Minecraft: Java Edition',
  state: 'stopped',
  autostart: false,
  eulaAccepted: true,
  ports: [
    { name: 'game', label: 'Game', protocol: 'tcp', port: 25565, public: true },
    { name: 'rcon', label: 'RCON', protocol: 'tcp', port: 25575, public: false },
  ],
  installed: { flavor: 'vanilla', version: '1.21.4', java: '21' },
  installedAt: '2026-12-01T10:00:00Z',
  oomKilled: false,
  createdAt: '2026-12-01T09:00:00Z',
  permissions: allPerms,
  ...over,
})

const network = (over: Record<string, unknown> = {}) => ({
  ports: instance().ports.map((p) => ({ ...p, standard: p.port })),
  addresses: [{ place: 'home', address: '192.168.1.20' }],
  forwardTo: '192.168.1.20',
  forwarding: { enabled: false },
  ...over,
})

const base = {
  'GET /api/v1/status': () => json(200, { setupRequired: false }),
  'GET /api/v1/auth/session': () => json(200, admin),
  'GET /api/v1/host': () => json(200, host),
  'GET /api/v1/templates': () => json(200, { templates: [template] }),
  'GET /api/v1/templates/minecraft-java/versions': () =>
    json(200, {
      latest: '1.21.4',
      versions: [
        { id: '1.21.4', group: '1.21' },
        { id: '1.21.3', group: '1.21' },
      ],
    }),
  'GET /api/v1/templates/minecraft-java/versions/latest': () => json(200, { version: '1.21.4', java: '21' }),
  'GET /api/v1/instances/abc123/network': () => json(200, network()),
}

/** A WebSocket stand-in the test drives by hand. */
test('the wizard asks for the EULA, then creates the server and opens it', async () => {
  let body: Record<string, unknown> = {}
  mockApi({
    ...base,
    'GET /api/v1/instances': () => json(200, { instances: [] }),
    'GET /api/v1/templates/minecraft-java/defaults': () =>
      json(200, {
        ports: [{ name: 'game', label: 'Game', protocol: 'tcp', port: 25566, public: true }],
        memory: { setting: 'memory', mib: 3072, reason: 'less', recommendedMib: 4096, freeMib: 4608 },
      }),
    'POST /api/v1/instances': async (req) => {
      body = (await req.json()) as Record<string, unknown>
      return json(201, instance({ state: 'installing', installedAt: undefined, installed: {} }))
    },
    'GET /api/v1/instances/abc123': () =>
      json(200, instance({ state: 'installing', installedAt: undefined, installed: {} })),
  })
  const router = renderAt('/instances/new')
  const user = userEvent.setup()

  await user.type(await screen.findByLabelText('Name'), 'Survival')
  // One line says what the server gets; the memory fits what is free.
  expect(await screen.findByText('Paper, latest version, 3 GB memory, port 25566')).toBeInTheDocument()
  await user.click(screen.getByText('Advanced'))
  expect(screen.getByText(/would like 4 GB, but the machine has 4.5 GB to spare/)).toBeInTheDocument()
  // The version list comes from the resolver.
  expect(await screen.findByText(/Installs 1\.21\.4 with Java 21/)).toBeInTheDocument()
  // The loader version only shows for mod loaders.
  expect(screen.queryByLabelText('Loader version')).not.toBeInTheDocument()
  await user.click(screen.getByRole('radio', { name: /Vanilla/ }))
  const memory = screen.getByLabelText('Memory for Java (MiB)')
  await user.clear(memory)
  await user.type(memory, '100')

  await user.click(screen.getByRole('button', { name: 'Create server' }))
  expect(screen.getByText('At least 512.')).toBeInTheDocument()
  expect(screen.getAllByText(/must accept the licence/).length).toBeGreaterThan(0)

  await user.clear(memory)
  await user.type(memory, '2048')
  await user.click(screen.getByRole('checkbox'))
  await user.click(screen.getByRole('button', { name: 'Create server' }))

  await waitFor(() => expect(router.state.location.pathname).toBe('/instances/abc123'))
  expect(body).toMatchObject({
    name: 'Survival',
    templateId: 'minecraft-java',
    acceptEula: true,
    settings: { flavor: 'vanilla', version: 'latest', memory: 2048, pvp: true },
  })
  expect(body.ports).toEqual({})
  expect(await screen.findByText('Setting up your server')).toBeInTheDocument()
})

test('a game and a name are enough', async () => {
  let body: Record<string, unknown> = {}
  mockApi({
    ...base,
    'GET /api/v1/instances': () => json(200, { instances: [] }),
    'GET /api/v1/templates/minecraft-java/defaults': () =>
      json(200, {
        ports: [],
        memory: { setting: 'memory', mib: 2048, reason: 'less', recommendedMib: 4096, freeMib: 3300 },
      }),
    'POST /api/v1/instances': async (req) => {
      body = (await req.json()) as Record<string, unknown>
      return json(201, instance({ state: 'installing' }))
    },
    'GET /api/v1/instances/abc123': () => json(200, instance({ state: 'installing' })),
  })
  renderAt('/instances/new')
  const user = userEvent.setup()
  await user.type(await screen.findByLabelText('Name'), 'Survival')
  await screen.findByText(/2 GB memory/)
  await user.click(screen.getByRole('checkbox', { name: /accept/ }))
  await user.click(screen.getByRole('button', { name: 'Create server' }))
  await waitFor(() => expect(body.name).toBe('Survival'))
  expect(body.settings).toMatchObject({ memory: 2048, version: 'latest' })
})

test('the console shows history, sends commands and replaces history on reconnect', async () => {
  vi.stubGlobal('WebSocket', FakeSocket)
  mockApi({ ...base, 'GET /api/v1/instances/abc123': () => json(200, instance({ state: 'running' })) })
  renderAt('/instances/abc123/console')
  const user = userEvent.setup()

  await waitFor(() => expect(FakeSocket.last).not.toBeNull())
  const ws = FakeSocket.last!
  expect(ws.url).toBe(`ws://${window.location.host}/api/v1/instances/abc123/console`)
  act(() => {
    ws.open()
    ws.push({ type: 'lines', lines: [{ t: 1, s: 'stdout', x: '\u001b[32mDone (2.1s)!\u001b[0m' }] })
  })
  const log = screen.getByRole('log')
  expect(within(log).getByText('Done (2.1s)!')).toBeInTheDocument()

  const input = screen.getByLabelText('Command')
  await user.type(input, 'say hi{Enter}')
  expect(JSON.parse(ws.sent[0]!)).toEqual({ type: 'command', line: 'say hi' })
  expect(input).toHaveValue('')
  await user.type(input, '{ArrowUp}')
  expect(input).toHaveValue('say hi')

  // A reconnect replays history; it must not be shown twice.
  vi.useFakeTimers()
  act(() => ws.onclose?.())
  act(() => vi.advanceTimersByTime(1500))
  vi.useRealTimers()
  const ws2 = FakeSocket.last!
  expect(ws2).not.toBe(ws)
  act(() => {
    ws2.open()
    ws2.push({ type: 'lines', lines: [{ t: 1, s: 'stdout', x: 'Done (2.1s)!' }] })
  })
  expect(within(log).getAllByText('Done (2.1s)!')).toHaveLength(1)
})

test('settings send only the changed values and say when a restart is needed', async () => {
  let saved: unknown
  mockApi({
    ...base,
    'GET /api/v1/instances/abc123': () => json(200, instance({ state: 'running' })),
    'GET /api/v1/instances/abc123/settings': () =>
      json(200, {
        values: { flavor: 'vanilla', version: '1.21.4', loader_version: '', memory: 4096, motd: 'Hi', pvp: true },
        fileErrors: {},
      }),
    'PUT /api/v1/instances/abc123/settings': async (req) => {
      saved = await req.json()
      return json(200, { values: {}, restartRequired: true, updateRequired: false })
    },
  })
  renderAt('/instances/abc123/settings')
  const user = userEvent.setup()
  const motd = await screen.findByLabelText('Message of the day')
  expect(motd).toHaveValue('Hi')
  await user.clear(motd)
  await user.type(motd, 'Welcome')
  await user.click(screen.getByRole('switch', { name: 'PvP' }))
  expect(screen.getByText('2 unsaved changes')).toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Save' }))
  await screen.findByText(/Restart the server for the changes to take effect/)
  expect(saved).toEqual({ values: { motd: 'Welcome', pvp: false } })
})

test('the list shows servers with their state', async () => {
  mockApi({
    ...base,
    'GET /api/v1/instances': () =>
      json(200, {
        instances: [
          instance({
            state: 'running',
            players: { online: 2, max: 20, names: [], at: '' },
            usage: { cpuPercent: 12, memoryBytes: 1024 ** 3, memoryLimitBytes: 0 },
          }),
          instance({ id: 'def456', name: 'Creative', state: 'crashed' }),
        ],
      }),
  })
  renderAt('/instances')
  const running = (await screen.findByText('Survival')).closest('a')!
  expect(within(running).getByText('Awake')).toBeInTheDocument()
  expect(within(running).getByText('2/20')).toBeInTheDocument()
  expect(within(screen.getByText('Creative').closest('a')!).getByText('Crashed')).toBeInTheDocument()
})
