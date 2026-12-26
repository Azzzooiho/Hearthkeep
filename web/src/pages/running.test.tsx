// SPDX-License-Identifier: AGPL-3.0-or-later
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, test } from 'vitest'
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
  features: { players: true, stopWhenEmpty: true, wakeOnJoin: true, countdown: true },
  ports: [],
  configFiles: [],
  settings: [],
}

const instance = (over: Record<string, unknown> = {}) => ({
  id: 'abc123',
  name: 'Survival',
  templateId: 'minecraft-java',
  templateName: 'Minecraft: Java Edition',
  state: 'stopped',
  autostart: false,
  restartOnCrash: true,
  eulaAccepted: true,
  ports: [],
  installed: {},
  installedAt: '2026-12-01T10:00:00Z',
  oomKilled: false,
  crashLoop: false,
  createdAt: '2026-12-01T09:00:00Z',
  notices: [],
  stopWhenEmpty: 0,
  wakeOnJoin: false,
  permissions: allPerms,
  ...over,
})

const GB = 1024 ** 3

function open(inst: Record<string, unknown>, more: Record<string, Handler> = {}, user: unknown = admin) {
  mockApi({
    'GET /api/v1/status': () => json(200, { setupRequired: false }),
    'GET /api/v1/auth/session': () => json(200, user),
    'GET /api/v1/templates': () => json(200, { templates: [template] }),
    'GET /api/v1/instances': () => json(200, { instances: [inst] }),
    'GET /api/v1/instances/abc123': () => json(200, inst),
    'GET /api/v1/instances/abc123/network': () =>
      json(200, { ports: [], addresses: [], forwarding: { enabled: false } }),
    'GET /api/v1/instances/abc123/resources': () =>
      json(200, {
        memoryLimitBytes: 5 * GB,
        diskBytes: 2 * GB,
        run: { startedAt: '2026-12-20T10:00:00Z', peakMemoryBytes: 3 * GB, peakCpuPercent: 140 },
      }),
    ...more,
  })
  renderAt('/instances/abc123')
}

const shortage = () =>
  json(409, {
    status: 409,
    detail: 'Not enough memory',
    errors: [
      { message: 'x', location: 'memory', value: { need: 11 * GB, free: 6 * GB, total: 32 * GB } },
      {
        message: 'ACC',
        location: 'memory.stop',
        value: { id: 'acc1', name: 'ACC', frees: 6 * GB, enough: true, players: 0, canStop: true },
      },
    ],
  })

test('a stopped server shows its limit, last run and disk use', async () => {
  open(instance())
  expect(await screen.findByText('Most memory last run')).toBeInTheDocument()
  expect(await screen.findByText('140% of one core')).toBeInTheDocument()
  expect(screen.getByText(/^5(\.0)? G/)).toBeInTheDocument()
  expect(screen.getByText(/^2(\.0)? G/)).toBeInTheDocument()
})

test('too little memory: names what to stop, and lets admins start anyway', async () => {
  const calls: string[] = []
  open(instance(), {
    'POST /api/v1/instances/abc123/actions/start': (req) => {
      calls.push(new URL(req.url).search)
      return calls.length === 1 ? shortage() : json(202, instance({ state: 'starting' }))
    },
    'POST /api/v1/instances/acc1/actions/stop': () => {
      calls.push('stop acc')
      return json(202, instance({ id: 'acc1', state: 'stopping' }))
    },
  })
  await userEvent.click(await screen.findByRole('button', { name: 'Start' }))
  const dialog = await screen.findByRole('dialog', { name: 'Not enough memory' })
  expect(dialog).toHaveTextContent('nobody playing')
  await userEvent.click(within(dialog).getByRole('button', { name: 'Stop ACC' }))
  expect(await within(dialog).findByRole('button', { name: 'Stopping…' })).toBeDisabled()
  await userEvent.click(within(dialog).getByRole('button', { name: 'Start anyway' }))
  await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  expect(calls).toEqual(['', 'stop acc', '?force=true'])
})

test('only admins can start anyway', async () => {
  open(
    instance(),
    { 'POST /api/v1/instances/abc123/actions/start': shortage },
    { ...admin, user: { ...admin.user, isAdmin: false } },
  )
  await userEvent.click(await screen.findByRole('button', { name: 'Start' }))
  const dialog = await screen.findByRole('dialog', { name: 'Not enough memory' })
  expect(within(dialog).queryByRole('button', { name: 'Start anyway' })).not.toBeInTheDocument()
})

test('restart offers to warn players', async () => {
  let minutes = 0
  const at = new Date(Date.now() + 299_000).toISOString()
  open(instance({ state: 'running', players: { online: 2, max: 20, names: [] } }), {
    'POST /api/v1/instances/abc123/countdown': async (req) => {
      minutes = ((await req.json()) as { minutes: number }).minutes
      return json(202, instance({ state: 'running', countdownAt: at }))
    },
  })
  await userEvent.click(await screen.findByRole('button', { name: 'Restart' }))
  const dialog = await screen.findByRole('dialog', { name: 'Restart the server?' })
  expect(dialog).toHaveTextContent('2 players are online')
  await userEvent.click(within(dialog).getByRole('button', { name: 'Warn players first' }))
  expect(await screen.findByText(/Restarting in 4 min/)).toBeInTheDocument()
  expect(minutes).toBe(5)
  expect(screen.getByRole('button', { name: 'Cancel the restart' })).toBeInTheDocument()
})

test('an empty server restarts without a question', async () => {
  let restarted = false
  open(instance({ state: 'running', players: { online: 0, max: 20, names: [] } }), {
    'POST /api/v1/instances/abc123/actions/restart': () => {
      restarted = true
      return json(202, instance({ state: 'stopping' }))
    },
  })
  await userEvent.click(await screen.findByRole('button', { name: 'Restart' }))
  await waitFor(() => expect(restarted).toBe(true))
})

test('sleep settings', async () => {
  const bodies: unknown[] = []
  let inst = instance()
  open(inst, {
    'GET /api/v1/instances/abc123': () => json(200, inst),
    'PATCH /api/v1/instances/abc123': async (req) => {
      const body = (await req.json()) as Record<string, unknown>
      bodies.push(body)
      inst = { ...inst, ...body }
      return json(200, inst)
    },
  })
  const wait = await screen.findByLabelText('Stop when nobody plays')
  expect(screen.queryByText('Start again when a friend joins')).not.toBeInTheDocument()
  await userEvent.selectOptions(wait, 'After 15 minutes')
  await userEvent.click(await screen.findByLabelText(/Start again when a friend joins/))
  await waitFor(() => expect(bodies).toEqual([{ stopWhenEmpty: 15 }, { wakeOnJoin: true }]))
  await userEvent.selectOptions(screen.getByLabelText('Stop when nobody plays'), 'Never')
  await waitFor(() => expect(bodies.at(-1)).toEqual({ stopWhenEmpty: 0, wakeOnJoin: false }))
})

test('a sleeping server can be started or left stopped', async () => {
  open(instance({ state: 'sleeping', stopWhenEmpty: 15, wakeOnJoin: true }))
  expect(await screen.findByText('The server is asleep')).toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Start' })).toBeEnabled()
  expect(screen.getByRole('button', { name: 'Stay stopped' })).toBeEnabled()
})

test('start stages, crash causes and notices are shown', async () => {
  open(
    instance({
      state: 'starting',
      progress: { label: 'Loading mods', step: 2, steps: 4, done: 3, total: 5 },
      notices: [{ title: 'The plugin file p2.jar could not be loaded', fix: 'Download it again.' }],
    }),
  )
  expect(await screen.findByText('Loading mods…')).toBeInTheDocument()
  expect(screen.getByText('3 of 5 · Step 2 of 4')).toBeInTheDocument()
  expect(screen.getByText('Download it again.')).toBeInTheDocument()
})

test('a crash is explained', async () => {
  open(
    instance({
      state: 'crashed',
      exitCode: 1,
      message: 'code 1',
      problem: { title: 'The disk is full', fix: 'Free some space.' },
    }),
  )
  expect(await screen.findByText('The disk is full')).toBeInTheDocument()
  expect(screen.getByText('Free some space.')).toBeInTheDocument()
})

test('memory is live: it changes by itself, also while the server starts', async () => {
  let n = 0
  open(instance({ state: 'starting', usage: { cpuPercent: 5, memoryBytes: GB, memoryLimitBytes: 5 * GB } }), {
    'GET /api/v1/usage': () =>
      json(200, {
        servers: { abc123: { cpuPercent: 50, memoryBytes: (2 + n++ / 4) * GB, memoryLimitBytes: 5 * GB } },
      }),
  })
  expect(await screen.findByText('2.00 GiB / 5.0 GiB')).toBeInTheDocument()
  expect(screen.getByText('Live, updates every second')).toBeInTheDocument()
  expect(screen.getByText(/Minecraft keeps memory/)).toBeInTheDocument()
  expect(await screen.findByText('2.25 GiB / 5.0 GiB', undefined, { timeout: 3000 })).toBeInTheDocument()
})

test('without live numbers the page shows the last known ones and says so', async () => {
  open(instance({ state: 'running', usage: { cpuPercent: 5, memoryBytes: GB, memoryLimitBytes: 5 * GB } }), {
    'GET /api/v1/usage': () => json(500, { status: 500, detail: 'x' }),
  })
  expect(await screen.findByText('1.00 GiB / 5.0 GiB')).toBeInTheDocument()
  expect(await screen.findByText(/Not live right now/)).toBeInTheDocument()
})

test('compressed memory is offered for games that can use it, with the missing step', async () => {
  const bodies: unknown[] = []
  let compressed = { sizeBytes: 0, storedBytes: 0, usedBytes: 0 }
  let on = false
  const machine = () => json(200, { on: compressed.sizeBytes > 0, canChange: true, running: [], compressed })
  const ark = () => ({ ...instance({}), compressedMemory: on })
  open(instance({}), {
    'GET /api/v1/templates': () =>
      json(200, { templates: [{ ...template, features: { ...template.features, compressedMemory: true } }] }),
    'GET /api/v1/instances/abc123': () => json(200, ark()),
    'GET /api/v1/instances/abc123/resources': () => json(200, { memoryLimitBytes: 12 * GB, compressed }),
    'GET /api/v1/system/compressed-memory': machine,
    'PUT /api/v1/system/compressed-memory': async (req: Request) => {
      bodies.push(await req.json())
      compressed = { sizeBytes: 7 * GB, storedBytes: 0, usedBytes: 0 }
      return machine()
    },
    'PATCH /api/v1/instances/abc123': async (req: Request) => {
      bodies.push(await req.json())
      on = true
      return json(200, ark())
    },
  })
  const toggle = await screen.findByRole('switch', { name: /compressed memory/i })
  expect(screen.queryByText('One step is missing')).toBeNull()
  await userEvent.click(toggle)
  const button = await screen.findByRole('button', { name: 'Turn on for this machine' })
  expect(bodies).toEqual([{ compressedMemory: true }])
  await userEvent.click(button)
  await waitFor(() => expect(screen.queryByText('One step is missing')).toBeNull())
  expect(bodies).toEqual([{ compressedMemory: true }, { on: true }])
})
