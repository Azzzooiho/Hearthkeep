// SPDX-License-Identifier: AGPL-3.0-or-later
import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, test } from 'vitest'
import { admin, allPerms, host, json, mockApi, renderAt, type Handler } from '../test/helpers'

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
  features: { worlds: true, mods: true },
  worlds: { edition: 'java', setting: 'level_name' },
  ports: [],
  configFiles: [{ path: 'server.properties', format: 'properties', managedKeys: [] }],
  settings: [
    { key: 'slots', label: 'Player limit', type: 'int', default: 20, recommended: 20, help: 'How many can join.' },
    { key: 'motd', label: 'Welcome text', type: 'string', default: 'Hi', perServer: true, help: 'Shown in the list.' },
  ],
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
  installed: { version: '1.21.4' },
  oomKilled: false,
  createdAt: '2026-12-01T09:00:00Z',
  permissions: allPerms,
  ...over,
})

const B = '/api/v1/instances/abc123'
const routes = (over: Record<string, Handler> = {}, inst = instance()): Record<string, Handler> => ({
  'GET /api/v1/status': () => json(200, { setupRequired: false }),
  'GET /api/v1/auth/session': () => json(200, admin),
  'GET /api/v1/host': () => json(200, host),
  'GET /api/v1/templates': () => json(200, { templates: [template] }),
  'GET /api/v1/presets': () => json(200, { presets: [] }),
  [`GET ${B}`]: () => json(200, inst),
  [`GET ${B}/settings`]: () => json(200, { values: { slots: 5, motd: 'Hello' }, warnings: [] }),
  [`GET ${B}/mods/updates`]: () => json(200, { updates: [], errors: {}, checkedAt: '2026-12-22T09:00:00Z' }),
  ...over,
})

const world = (over: Record<string, unknown> = {}) => ({
  folder: 'world',
  name: 'world',
  version: '1.21.4',
  active: true,
  newer: false,
  savedAt: '2026-12-20T09:00:00Z',
  ...over,
})

test('history shows who changed what and goes back', async () => {
  const v = (id: number, over = {}) => ({
    id,
    path: 'server.properties',
    at: '2026-12-20T09:00:00Z',
    source: 'form',
    by: 'alex',
    current: false,
    ...over,
  })
  const calls = mockApi(
    routes({
      [`GET ${B}/history`]: () =>
        json(200, { versions: [v(2, { current: true }), v(1, { source: 'before', by: '' })] }),
      [`GET ${B}/history/2`]: () =>
        json(200, {
          lines: [
            { kind: 'removed', text: 'max-players=20' },
            { kind: 'added', text: 'max-players=5' },
          ],
        }),
      [`POST ${B}/history/1/restore`]: () => new Response(null, { status: 204 }),
    }),
  )
  renderAt('/instances/abc123/settings')
  await userEvent.click(await screen.findByRole('tab', { name: 'History' }))
  expect(await screen.findByText('alex changed the settings')).toBeInTheDocument()
  await userEvent.click(screen.getByRole('button', { name: 'See changes' }))
  expect(await screen.findByText(/max-players=5/)).toHaveTextContent('New: max-players=5')
  await userEvent.click(screen.getByRole('button', { name: 'Go back to this' }))
  expect(await screen.findByText(/back to that version/)).toBeInTheDocument()
  expect(calls.some((c) => c.method === 'POST' && c.url.endsWith('/history/1/restore'))).toBe(true)
})

test('the recommended value is shown and can be used', async () => {
  mockApi(routes())
  renderAt('/instances/abc123/settings')
  const box = await screen.findByLabelText('Player limit')
  expect(box).toHaveValue(5)
  await userEvent.click(screen.getByRole('button', { name: 'Use the recommended value for Player limit' }))
  expect(box).toHaveValue(20)
  expect(screen.queryByRole('button', { name: /recommended value/ })).not.toBeInTheDocument()
})

test('a preset fills in a new server but keeps its own values', async () => {
  const preset = {
    id: 3,
    templateId: 'minecraft-java',
    name: 'Ours',
    settings: { slots: 7 },
    createdAt: '2026-12-20T09:00:00Z',
    createdBy: 'alex',
    canDelete: true,
  }
  mockApi(routes({ 'GET /api/v1/presets': () => json(200, { presets: [preset] }) }))
  renderAt('/instances/new')
  const motd = await screen.findByLabelText('Welcome text')
  await userEvent.clear(motd)
  await userEvent.type(motd, 'Mine')
  await userEvent.selectOptions(await screen.findByLabelText('Start with'), 'Ours')
  expect(screen.getByLabelText('Player limit')).toHaveValue(7)
  expect(motd).toHaveValue('Mine')
  await userEvent.selectOptions(screen.getByLabelText('Start with'), 'The standard settings')
  expect(screen.getByLabelText('Player limit')).toHaveValue(20)
})

test('a taken preset name can be replaced', async () => {
  const bodies: unknown[] = []
  mockApi(
    routes({
      [`POST ${B}/presets`]: async (r) => {
        const b = await r.json()
        bodies.push(b)
        return b.replace ? json(201, { id: 1, name: 'Ours' }) : json(409, { detail: 'taken', status: 409 })
      },
    }),
  )
  renderAt('/instances/abc123/settings')
  await userEvent.click(await screen.findByRole('button', { name: 'Save as preset' }))
  await userEvent.type(screen.getByLabelText('Preset name'), 'Ours')
  await userEvent.click(screen.getByRole('button', { name: 'Save preset' }))
  await userEvent.click(await screen.findByRole('button', { name: 'Replace it' }))
  expect(await screen.findByText(/You can pick "Ours"/)).toBeInTheDocument()
  expect(bodies).toEqual([
    { name: 'Ours', replace: false },
    { name: 'Ours', replace: true },
  ])
})

test('a newer world needs a tick before it is imported', async () => {
  let imported: unknown
  const calls = mockApi(
    routes({
      [`GET ${B}/worlds`]: () => json(200, { worlds: [world()] }),
      [`PUT ${B}/worlds/upload`]: () => json(200, { size: 3 }),
      [`POST ${B}/worlds/check`]: () =>
        json(200, {
          worlds: [world({ folder: 'saves/Base', name: 'Base', version: '26.1', newer: true, active: false })],
        }),
      [`POST ${B}/worlds/import`]: async (r) => {
        imported = await r.json()
        return json(200, world({ folder: 'Base', name: 'Base' }))
      },
    }),
  )
  renderAt('/instances/abc123/worlds')
  const input = await screen.findByLabelText('World file')
  fireEvent.drop(input.parentElement!, {
    dataTransfer: { types: ['Files'], files: [new File(['zip'], 'Base.zip')] },
  })
  const dialog = await screen.findByRole('dialog')
  expect(within(dialog).getByText('This world is newer than the server')).toBeInTheDocument()
  const go = within(dialog).getByRole('button', { name: 'Import and use it' })
  expect(go).toBeDisabled()
  await userEvent.click(within(dialog).getByRole('checkbox'))
  await userEvent.click(go)
  expect(await screen.findByText(/Imported as "Base"/)).toBeInTheDocument()
  expect(imported).toEqual({ folder: 'saves/Base', acceptNewer: true })
  expect(calls.find((c) => c.method === 'PUT')!.url).toContain('name=Base.zip&offset=0&final=true')
})

test('cancelling an import removes the upload, and a running server blocks both', async () => {
  const calls = mockApi(
    routes({
      [`GET ${B}/worlds`]: () => json(200, { worlds: [world(), world({ folder: 'old', active: false })] }),
      [`PUT ${B}/worlds/upload`]: () => json(200, { size: 3 }),
      [`POST ${B}/worlds/check`]: () => json(200, { worlds: [world({ folder: '' })] }),
      [`DELETE ${B}/worlds/upload`]: () => new Response(null, { status: 204 }),
    }),
  )
  renderAt('/instances/abc123/worlds')
  await userEvent.upload(await screen.findByLabelText('World file'), new File(['zip'], 'a.zip'))
  await userEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Cancel' }))
  await waitFor(() => expect(calls.some((c) => c.method === 'DELETE')).toBe(true))
})

test('a running server keeps its world', async () => {
  mockApi(
    routes(
      { [`GET ${B}/worlds`]: () => json(200, { worlds: [world(), world({ folder: 'old', active: false })] }) },
      instance({ state: 'running' }),
    ),
  )
  renderAt('/instances/abc123/worlds')
  expect(await screen.findByText('Stop the server to download it')).toBeInTheDocument()
  expect(screen.getByRole('link', { name: 'Download old' })).toHaveAttribute('href', `${B}/worlds/download?folder=old`)
  expect(screen.queryByLabelText('World file')).not.toBeInTheDocument()
})

test('mod updates are counted on the tab and installed together', async () => {
  const mod = (file: string) => ({ file, name: file, source: 'modrinth', enabled: true, versionId: '1', version: '1' })
  const up = (file: string, unavailable = '') => ({ file, latest: { id: '2', version: '2', unavailable } })
  mockApi(
    routes({
      [`GET ${B}/mods`]: () =>
        json(200, {
          available: true,
          label: 'Mods',
          dir: 'mods',
          kind: 'files',
          sources: [],
          mods: [mod('a.jar'), mod('b.jar'), mod('c.jar')],
        }),
      [`GET ${B}/mods/updates`]: () =>
        json(200, {
          updates: [up('a.jar'), up('b.jar'), up('c.jar', 'no')],
          errors: {},
          checkedAt: '2026-12-22T09:00:00Z',
        }),
      [`POST ${B}/mods/updates`]: () => json(200, { installed: [], failed: { 'b.jar': 'the site is down' } }),
    }),
  )
  renderAt('/instances/abc123/mods')
  expect(await screen.findByRole('link', { name: /^Mods\s*2\s*updates$/ })).toBeInTheDocument()
  await userEvent.click(await screen.findByRole('button', { name: 'Update all (2)' }))
  expect(await screen.findByText(/the site is down/)).toBeInTheDocument()
})
