// SPDX-License-Identifier: AGPL-3.0-or-later
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, test } from 'vitest'
import known from '../../../internal/controller/gamerules/rules.json'
import { known as hasWords } from '../lib/i18n'
import { admin, allPerms, host, json, mockApi, renderAt, type Handler } from '../test/helpers'

const B = '/api/v1/instances/abc123'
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
  features: { gamerules: true },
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
  installedAt: '2026-12-01T09:00:00Z',
  autostart: false,
  eulaAccepted: true,
  ports: [],
  installed: { version: '26.4.1', flavor: 'paper' },
  oomKilled: false,
  createdAt: '2026-12-01T09:00:00Z',
  permissions: allPerms,
  ...over,
})
const routes = (over: Record<string, Handler>, inst = instance()): Record<string, Handler> => ({
  'GET /api/v1/status': () => json(200, { setupRequired: false }),
  'GET /api/v1/auth/session': () => json(200, admin),
  'GET /api/v1/host': () => json(200, host),
  'GET /api/v1/templates': () => json(200, { templates: [template] }),
  [`GET ${B}`]: () => json(200, inst),
  ...over,
})
const keep = (over = {}) => ({
  name: 'keep_inventory',
  words: 'keep_inventory',
  group: 'players',
  enabled: false,
  defaultEnabled: false,
  waiting: false,
  ...over,
})
const speed = (over = {}) => ({
  name: 'random_tick_speed',
  words: 'random_tick_speed',
  group: 'world',
  number: 3,
  defaultNumber: 3,
  waiting: false,
  ...over,
})

test('every known rule has words', () => {
  expect(known.filter((r) => !hasWords(`gamerules:name_${r.words ?? r.name}`)).map((r) => r.name)).toEqual([])
})

test('rules are changed everywhere or in one dimension, and reset', async () => {
  const user = userEvent.setup()
  const sets = (nether: object[]) => ({
    world: 'world',
    sets: [
      {
        dimension: 'minecraft:overworld',
        rules: [keep(), speed(), { name: 'brand_new', group: 'other', enabled: true, waiting: false }],
      },
      { dimension: 'minecraft:the_nether', rules: nether },
    ],
  })
  const calls = mockApi(
    routes({
      [`GET ${B}/gamerules`]: () => json(200, sets([keep({ enabled: true, waiting: true }), speed()])),
      [`PUT ${B}/gamerules`]: () => json(200, sets([keep(), speed({ number: 9 })])),
    }),
  )
  const sent = async () =>
    (
      await calls
        .filter((c) => c.method === 'PUT')
        .at(-1)!
        .clone()
        .json()
    ).changes
  renderAt('/instances/abc123/gamerules')

  const sw = await screen.findByRole('switch', { name: 'Keep your items when you die' })
  expect(screen.getByText('Not the same in every dimension')).toBeInTheDocument()
  expect(screen.getByText('From the next start')).toBeInTheDocument()
  expect(screen.getByRole('switch', { name: 'brand_new' })).toBeChecked()

  await user.click(screen.getByRole('button', { name: 'Reset 1 changed rule' }))
  const dialog = screen.getByRole('dialog')
  expect(within(dialog).getByText(/Keep your items when you die/)).toBeInTheDocument()
  await user.click(within(dialog).getByRole('button', { name: 'Reset 1 changed rule' }))
  await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  expect(await sent()).toEqual([
    { dimension: 'minecraft:overworld', rule: 'keep_inventory', enabled: false },
    { dimension: 'minecraft:the_nether', rule: 'keep_inventory', enabled: false },
  ])
  expect(sw).not.toBeChecked()

  await user.selectOptions(screen.getByLabelText('Where'), 'Nether')
  const box = screen.getByLabelText('Growing speed')
  expect(box).toHaveValue('9')
  await user.clear(box)
  await user.type(box, '20{Enter}')
  await waitFor(async () =>
    expect(await sent()).toEqual([{ dimension: 'minecraft:the_nether', rule: 'random_tick_speed', number: 20 }]),
  )

  await user.type(screen.getByLabelText('Find a rule'), 'growing')
  expect(screen.queryByRole('switch', { name: 'Keep your items when you die' })).not.toBeInTheDocument()
})

test('without a world it says to start the server once', async () => {
  mockApi(routes({ [`GET ${B}/gamerules`]: () => json(200, { world: 'world', sets: [] }) }))
  renderAt('/instances/abc123/gamerules')
  expect(await screen.findByText('There is no world yet')).toBeInTheDocument()
})
