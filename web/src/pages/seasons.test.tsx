// SPDX-License-Identifier: AGPL-3.0-or-later
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { admin, allPerms, json, mockApi, renderAt } from '../test/helpers'

const inst = {
  id: 'abc',
  name: 'Survival',
  templateId: 'minecraft-java',
  templateName: 'Minecraft',
  state: 'running',
  installedAt: '2026-01-01T00:00:00Z',
  permissions: allPerms,
  ports: [],
  players: { online: 2, max: 20 },
}
const template = {
  id: 'minecraft-java',
  name: 'Minecraft',
  features: { players: true, stats: true, seasons: true, mods: false, worlds: true },
  settings: [],
  groups: [],
}
const seasons = {
  seasons: [
    { number: 2, startedAt: '2026-06-01T12:00:00Z', players: 0 },
    {
      number: 1,
      name: 'The island',
      startedAt: '2026-01-01T12:00:00Z',
      endedAt: '2026-06-01T12:00:00Z',
      archiveSize: 2 * 1024 ** 3,
      players: 3,
      winner: 'Alex',
    },
  ],
}
const memory = {
  id: 5,
  instanceId: 'abc',
  instance: 'Survival',
  season: 1,
  kind: 'own',
  title: 'The castle',
  text: 'We built it',
  data: {},
  at: '2026-05-04T12:00:00Z',
  author: 'alex',
  hidden: false,
  canEdit: true,
  canHide: true,
}
const base = (over: Partial<typeof inst> = {}) => ({
  'GET /api/v1/status': () => json(200, { setupRequired: false }),
  'GET /api/v1/auth/session': () => json(200, admin),
  'GET /api/v1/templates': () => json(200, { templates: [template] }),
  'GET /api/v1/instances': () => json(200, { instances: [{ ...inst, ...over }] }),
  'GET /api/v1/instances/abc': () => json(200, { ...inst, ...over }),
  'GET /api/v1/instances/abc/seasons': () => json(200, seasons),
})

test('a new season is named, chosen, checked and confirmed', async () => {
  let step: string | undefined
  const calls = mockApi({
    ...base(),
    'GET /api/v1/instances/abc/seasons': () => json(200, { ...seasons, step }),
    'POST /api/v1/instances/abc/seasons/preview': () =>
      json(200, {
        world: 'world',
        items: [
          { path: 'world', kind: 'world', bytes: 1024 ** 3 },
          { path: 'bluemap', kind: 'map', bytes: 5 },
        ],
        bytes: 1024 ** 3,
        freeBytes: 9 * 1024 ** 3,
        keepPlugins: 'modpack',
      }),
    'POST /api/v1/instances/abc/seasons': () => {
      step = 'packing'
      return json(202, { ...seasons, step })
    },
  })
  renderAt('/instances/abc/seasons')
  const user = userEvent.setup()
  expect(await screen.findByText(/Alex played the most, of 3 players/)).toBeInTheDocument()
  expect(screen.getByRole('link', { name: /Download the world/ })).toHaveAttribute(
    'href',
    '/api/v1/instances/abc/seasons/1/archive',
  )
  await user.click(screen.getByRole('button', { name: 'Start a new season' }))
  const name = screen.getByLabelText('Name of the season')
  expect(name).toHaveValue('Season 2')
  await user.clear(name)
  expect(screen.getByRole('button', { name: 'Next' })).toBeDisabled()
  await user.type(name, 'Mountains')
  await user.click(screen.getByRole('button', { name: 'Next' }))
  expect(await screen.findByText(/runs a modpack/)).toBeInTheDocument()
  expect(screen.getByRole('switch', { name: 'Plugins and mods' })).toBeDisabled()
  expect(screen.getByRole('switch', { name: 'Inventories' })).not.toBeChecked()
  await user.click(screen.getByRole('switch', { name: 'Inventories' }))
  await user.click(screen.getByRole('button', { name: 'Next' }))
  await user.click(screen.getByRole('switch', { name: 'Surprise us' }))
  await user.type(screen.getByLabelText('Seed'), '404')
  await user.click(screen.getByRole('button', { name: 'Next' }))
  expect(await screen.findByText(/2 people are playing right now/)).toBeInTheDocument()
  expect(await screen.findByText(/9(\.0)? GiB are free/)).toBeInTheDocument()
  const go = screen.getByRole('button', { name: 'End the season and start fresh' })
  expect(go).toBeDisabled()
  await user.type(screen.getByLabelText(/to confirm/), 'Survival')
  await user.click(go)
  expect(await screen.findByText('Changing to a new season')).toBeInTheDocument()
  const post = calls.find((c) => c.method === 'POST' && c.url.endsWith('/seasons'))!
  expect(await post.json()).toMatchObject({
    name: 'Mountains',
    seed: '404',
    confirm: 'Survival',
    carry: { plugins: true, inventories: true, stats: false, pluginData: false },
  })
})

test('without enough space the season cannot end', async () => {
  mockApi({
    ...base(),
    'POST /api/v1/instances/abc/seasons/preview': () =>
      json(200, { world: 'world', items: [{ path: 'world', kind: 'world', bytes: 10 }], bytes: 10, freeBytes: 5 }),
  })
  renderAt('/instances/abc/seasons')
  const user = userEvent.setup()
  await user.click(await screen.findByRole('button', { name: 'Start a new season' }))
  for (let i = 0; i < 3; i++) await user.click(screen.getByRole('button', { name: 'Next' }))
  expect(await screen.findByText(/not enough free space/)).toBeInTheDocument()
  await user.type(screen.getByLabelText(/to confirm/), 'Survival')
  expect(screen.getByRole('button', { name: 'End the season and start fresh' })).toBeDisabled()
})

test('friends see the seasons but cannot change them', async () => {
  mockApi(base({ permissions: ['instance.view', 'memories'] }))
  renderAt('/instances/abc/seasons')
  expect(await screen.findByText('The island')).toBeInTheDocument()
  expect(screen.queryByRole('button', { name: 'Start a new season' })).toBeNull()
  expect(screen.queryByRole('link', { name: /Download the world/ })).toBeNull()
  expect(screen.queryByRole('button', { name: /Rename/ })).toBeNull()
})

test('the timeline tells moments in words, and a refused photo does not make a memory twice', async () => {
  const found = (id: number, kind: string, data: object) => ({
    ...memory,
    id,
    kind,
    title: '',
    text: '',
    author: undefined,
    data,
    canEdit: false,
  })
  const calls = mockApi({
    ...base(),
    'GET /api/v1/memories': () =>
      json(200, {
        memories: [
          memory,
          found(6, 'first', { what: 'dragon', player: 'Alex' }),
          found(7, 'played', { hours: 100, player: 'Sam' }),
          found(8, 'race', { track: 'Monza', player: 'Kim', race: 3 }),
          found(9, 'season', { name: '', number: 1 }),
        ],
      }),
    'POST /api/v1/instances/abc/memories': () => json(201, { ...memory, id: 12 }),
    'PUT /api/v1/instances/abc/memories/12': () => json(200, { ...memory, id: 12 }),
    'PUT /api/v1/instances/abc/memories/12/photo': () =>
      json(422, { status: 422, detail: 'This file is not a photo.' }),
  })
  vi.stubGlobal('URL', Object.assign(URL, { createObjectURL: () => 'blob:x', revokeObjectURL: () => undefined }))
  renderAt('/memories')
  const user = userEvent.setup()
  expect(await screen.findByText('Alex defeated the Ender Dragon first')).toBeInTheDocument()
  expect(screen.getByText('Sam has played for 100 hours')).toBeInTheDocument()
  expect(screen.getByText('Kim won the race at Monza')).toBeInTheDocument()
  expect(screen.getByText('Season 1 ended')).toBeInTheDocument()
  expect(screen.getAllByRole('button', { name: /^Change/ })).toHaveLength(1)
  await user.click(screen.getByRole('button', { name: 'Add a memory' }))
  const dialog = within(screen.getByRole('dialog'))
  expect(dialog.getByRole('button', { name: 'Save memory' })).toBeDisabled()
  await user.type(dialog.getByLabelText('Title'), 'Our bridge')
  await user.upload(dialog.getByLabelText('Add a photo'), new File(['x'], 'a.png', { type: 'image/png' }))
  await user.click(dialog.getByRole('button', { name: 'Save memory' }))
  expect(await dialog.findByText('The memory is saved, but not its photo.')).toBeInTheDocument()
  await user.click(dialog.getByRole('button', { name: 'Save memory' }))
  await waitFor(() => expect(calls.some((c) => c.method === 'PUT' && c.url.endsWith('/memories/12'))).toBe(true))
  expect(calls.filter((c) => c.method === 'POST')).toHaveLength(1)
})

test('the year together', async () => {
  mockApi({
    ...base(),
    'GET /api/v1/recap': () =>
      json(200, {
        year: 2026,
        years: [2026, 2025],
        players: 3,
        newPlayers: ['Kim'],
        numbers: [{ id: 'playtime', unit: 'seconds', total: 360_000, best: 'Alex', value: 180_000 }],
        races: 4,
        winners: [{ name: 'Sam', count: 3 }],
        moments: [memory],
        memories: 1,
      }),
  })
  renderAt('/memories/recap')
  expect(await screen.findByRole('heading', { name: 'Your 2026 together' })).toBeInTheDocument()
  expect(screen.getByText('Most: Alex, 50 h')).toBeInTheDocument()
  expect(screen.getByText('4 races')).toBeInTheDocument()
  expect(screen.getByText('The castle')).toBeInTheDocument()
  expect(screen.queryByRole('button', { name: /^Change/ })).toBeNull()
})
