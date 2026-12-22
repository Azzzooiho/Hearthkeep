// SPDX-License-Identifier: AGPL-3.0-or-later
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, test } from 'vitest'
import { filterVersions, groupVersions } from '../lib/versions'
import { admin, allPerms, host, json, mockApi, renderAt } from '../test/helpers'

const setting = (over: Record<string, unknown>) => ({
  group: 'Server',
  type: 'string',
  default: '',
  advanced: false,
  reinstall: true,
  ...over,
})

const template = {
  id: 'minecraft-java',
  name: 'Minecraft: Java Edition',
  summary: '',
  description: '',
  category: 'Minecraft',
  icon: 'pickaxe',
  installer: 'minecraft-java',
  requirements: {},
  ports: [],
  configFiles: [],
  features: { mods: true },
  hasVersions: true,
  settings: [
    setting({
      key: 'flavor',
      label: 'Server type',
      type: 'enum',
      default: 'paper',
      options: [
        { value: 'paper', label: 'Paper', description: 'Best for plugins.' },
        { value: 'fabric', label: 'Fabric', description: 'For mods.' },
      ],
    }),
    setting({ key: 'version', label: 'Minecraft version', default: 'latest' }),
  ],
}

const versions = {
  latest: '26.3',
  versions: [
    { id: '26.4', group: '26.4', experimental: true },
    { id: '26.3', group: '26.3' },
    { id: '26.1', group: '26.1', unsupported: 'Paper was never released for this version.' },
    ...['8', '7', '6', '5', '4', '3'].map((n) => ({ id: `1.21.${n}`, group: '1.21', popular: n === '8' })),
  ],
}

const instance = (over: Record<string, unknown> = {}) => ({
  id: 'abc123',
  name: 'Survival',
  templateId: 'minecraft-java',
  templateName: 'Minecraft: Java Edition',
  state: 'stopped',
  autostart: false,
  eulaAccepted: true,
  ports: [],
  installed: { flavor: 'paper', version: '1.21.4', build: '232', java: '21' },
  installedAt: '2026-12-01T10:00:00Z',
  oomKilled: false,
  createdAt: '2026-12-01T09:00:00Z',
  permissions: allPerms,
  ...over,
})

const mod = (name: string, status: string, over: Record<string, unknown> = {}) => ({
  name,
  file: `${name}.jar`,
  status,
  enabled: true,
  current: '1',
  ...over,
})

const check = (over: Record<string, unknown> = {}) => ({
  from: { flavor: 'paper', flavorName: 'Paper', version: '1.21.4', build: '232' },
  to: { flavor: 'paper', flavorName: 'Paper', version: '26.3', build: '7' },
  asked: 'latest',
  java: '25',
  changes: true,
  downgrade: false,
  modsLabel: 'Plugins',
  mods: [mod('Vault', 'works'), mod('LuckPerms', 'update', { latest: '2' })],
  notes: [],
  confirm: 'token-1',
  ...over,
})

const base = {
  'GET /api/v1/status': () => json(200, { setupRequired: false }),
  'GET /api/v1/auth/session': () => json(200, admin),
  'GET /api/v1/host': () => json(200, host),
  'GET /api/v1/templates': () => json(200, { templates: [template] }),
  'GET /api/v1/templates/minecraft-java/versions': () => json(200, versions),
  'GET /api/v1/templates/minecraft-java/versions/latest': () =>
    json(200, { version: '26.3', build: '277', java: '25' }),
  'GET /api/v1/templates/minecraft-java/versions/26.4': () =>
    json(200, { version: '26.4', build: '3', java: '25', note: 'Paper marks this build as experimental.' }),
  'GET /api/v1/instances/abc123': () => json(200, instance()),
  'GET /api/v1/instances/abc123/settings': () =>
    json(200, { values: { flavor: 'paper', version: 'latest' }, fileErrors: {} }),
}

test('versions are grouped, searched and filtered', () => {
  const stable = filterVersions(versions.versions, '', false)
  expect(groupVersions(stable).map((g) => [g.group, g.versions.length])).toEqual([
    ['26.3', 1],
    ['26.1', 1],
    ['1.21', 6],
  ])
  expect(filterVersions(versions.versions, '26', true).map((v) => v.id)).toEqual(['26.4', '26.3', '26.1'])
})

test('the picker recommends the latest version and hides the rest until asked', async () => {
  mockApi({ ...base, 'GET /api/v1/instances': () => json(200, { instances: [] }) })
  renderAt('/instances/new')
  const user = userEvent.setup()

  expect(await screen.findByRole('radio', { name: /^Paper.*Recommended.*Best for plugins/ })).toBeChecked()
  expect(await screen.findByRole('radio', { name: /Latest \(recommended\).*now 26\.3/ })).toBeChecked()
  expect(await screen.findByText(/Installs 26\.3 \(build 277\) with Java 25, picked automatically/)).toBeInTheDocument()

  // Folded up, without experimental versions.
  expect(screen.queryByRole('radio', { name: /1\.21\.8/ })).not.toBeInTheDocument()
  expect(screen.queryByRole('button', { name: /26\.4/ })).not.toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: /1\.21.*6 versions.*Most plugins support this/ }))
  expect(screen.getByRole('radio', { name: /1\.21\.8.*Most plugins support this/ })).toBeInTheDocument()

  // An unsupported version says why and is not chosen.
  await user.click(screen.getByRole('button', { name: /26\.1.*1 version/ }))
  await user.click(screen.getByRole('radio', { name: /26\.1.*never released/ }))
  expect(screen.getByRole('radio', { name: /Latest \(recommended\)/ })).toBeChecked()

  await user.click(screen.getByRole('switch', { name: /Show experimental versions/ }))
  await user.type(screen.getByRole('searchbox', { name: 'Search versions' }), '26.4')
  await user.click(screen.getByRole('radio', { name: /26\.4.*Experimental/ }))
  expect(await screen.findByText(/marks this build as experimental/)).toBeInTheDocument()

  // Another server type starts from its own latest version.
  await user.click(screen.getByRole('radio', { name: /Fabric/ }))
  expect(await screen.findByRole('radio', { name: /Latest \(recommended\)/ })).toBeChecked()
})

test('Update shows what happens to the plugins and sends the confirmation back', async () => {
  let body: unknown
  mockApi({
    ...base,
    'GET /api/v1/instances/abc123/version-check': () => json(200, check()),
    'POST /api/v1/instances/abc123/version': async (req) => {
      body = await req.json()
      return json(202, instance({ state: 'installing' }))
    },
  })
  renderAt('/instances/abc123/settings')
  const user = userEvent.setup()
  await user.click(await screen.findByRole('button', { name: 'Update' }))
  const dialog = await screen.findByRole('dialog')
  expect(await within(dialog).findByText('1 of 2 plugins work with 26.3 as they are.')).toBeInTheDocument()
  expect(within(dialog).getByText('1 → 2')).toBeInTheDocument()
  await user.click(within(dialog).getByRole('button', { name: 'Update Minecraft and all plugins together' }))
  await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  expect(body).toEqual({ version: 'latest', flavor: 'paper', confirm: 'token-1', acceptDowngrade: false })
})

test('a plugin without a version makes staying the main choice', async () => {
  mockApi({
    ...base,
    'GET /api/v1/instances/abc123/version-check': () =>
      json(200, check({ mods: [mod('EssentialsX', 'missing', { reason: 'No version for 26.3 yet.' })] })),
  })
  renderAt('/instances/abc123/settings')
  const user = userEvent.setup()
  await user.click(await screen.findByRole('button', { name: 'Change version' }))
  await user.click(await screen.findByRole('button', { name: 'Next: check it' }))
  expect(
    await screen.findByText('EssentialsX has no version for 26.3 yet. Stay on 1.21.4 for now?'),
  ).toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Change anyway' })).toBeEnabled()
  await user.click(screen.getByRole('button', { name: 'Stay on 1.21.4' }))
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
})

test('an older version needs an extra tick, and a running server must stop first', async () => {
  let state = 'stopped'
  mockApi({
    ...base,
    'GET /api/v1/instances/abc123': () => json(200, instance({ state })),
    'GET /api/v1/instances/abc123/version-check': () =>
      json(200, check({ downgrade: true, mods: [], to: { flavor: 'paper', flavorName: 'Paper', version: '1.20.1' } })),
  })
  renderAt('/instances/abc123/settings')
  const user = userEvent.setup()
  await user.click(await screen.findByRole('button', { name: 'Update' }))
  const go = await screen.findByRole('button', { name: 'Change anyway' })
  expect(go).toBeDisabled()
  await user.click(screen.getByRole('checkbox', { name: /my world may break/ }))
  expect(go).toBeEnabled()

  state = 'running'
  await user.click(screen.getByRole('button', { name: 'Cancel' }))
  await waitFor(() => expect(screen.getByRole('button', { name: 'Stop' })).toBeInTheDocument(), { timeout: 7000 })
  await user.click(screen.getByRole('button', { name: 'Change version' }))
  await user.click(await screen.findByRole('button', { name: 'Next: check it' }))
  expect(await screen.findByText(/Stop the server first/)).toBeInTheDocument()
}, 15000)
