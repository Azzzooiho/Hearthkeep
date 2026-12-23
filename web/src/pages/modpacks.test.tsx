// SPDX-License-Identifier: AGPL-3.0-or-later
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, test } from 'vitest'
import { admin, allPerms, host, json, mockApi, renderAt } from '../test/helpers'

const B = '/api/v1/instances/abc123'
const base = {
  'GET /api/v1/status': () => json(200, { setupRequired: false }),
  'GET /api/v1/auth/session': () => json(200, admin),
  'GET /api/v1/host': () => json(200, host),
}
const template = {
  id: 'minecraft-java',
  name: 'Minecraft: Java Edition',
  summary: 'Blocks.',
  settings: [],
  ports: [],
  eula: { title: 'Minecraft EULA', url: 'https://example.org/eula' },
  features: { modpacks: true },
}
const version = (id: string, over = {}) => ({
  id,
  name: id,
  channel: 'release',
  projectId: 'cob',
  source: 'modrinth',
  published: '2026-12-01T00:00:00Z',
  file: {},
  gameVersions: ['1.21.1'],
  loaders: ['fabric'],
  ...over,
})
const preview = {
  name: 'Cobblemon',
  version: '1.6',
  minecraft: '1.21.1',
  flavor: 'fabric',
  flavorName: 'Fabric',
  mods: 34,
  sizeBytes: 300_000_000,
  diskShort: false,
  memory: { setting: 'memory', mib: 2048, reason: 'less', recommendedMib: 4096, freeMib: 2048 },
  left: [
    { path: 'mods/hud.jar', why: 'client' },
    { path: 'mods/secret.jar', why: 'blocked', page: 'https://example.org/secret' },
  ],
}

test('a server is made from a modpack, after agreeing to little memory', async () => {
  const user = userEvent.setup()
  let created: unknown
  mockApi({
    ...base,
    'GET /api/v1/templates': () => json(200, { templates: [template] }),
    'GET /api/v1/modpacks': () =>
      json(200, {
        total: 1,
        packs: [
          {
            id: 'cob',
            slug: 'cob',
            source: 'modrinth',
            name: 'Cobblemon',
            summary: 'Catch them.',
            downloads: 9,
            gameVersions: ['1.20.1', '1.21.1'],
            loaders: ['fabric'],
            memoryMib: 4096,
          },
        ],
      }),
    'GET /api/v1/modpacks/modrinth/cob/versions': () =>
      json(200, { versions: [version('v2-beta', { channel: 'beta' }), version('v1')] }),
    'POST /api/v1/modpacks/preview': () => json(200, preview),
    'POST /api/v1/instances': async (req: Request) => {
      created = await req.json()
      return json(422, { title: 'no', detail: 'Stopped here' })
    },
  })
  renderAt('/instances/new')
  await user.click(await screen.findByRole('radio', { name: /A modpack/ }))
  expect(await screen.findByText(/Minecraft 1.21.1 · Fabric · about 4 GB memory/)).toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Choose Cobblemon' }))

  // The newest finished version is chosen, not the test version.
  expect(await screen.findByLabelText('Version')).toHaveValue('v1')
  expect(await screen.findByText(/34 mods/)).toBeInTheDocument()
  expect(screen.getByRole('link', { name: /Get it/ })).toHaveAttribute('href', 'https://example.org/secret')
  await user.type(screen.getByLabelText('Name'), 'Friends')
  await user.click(screen.getByRole('checkbox', { name: /I accept the/ }))
  const go = screen.getByRole('button', { name: 'Create server' })
  expect(go).toBeDisabled()
  await user.click(screen.getByRole('checkbox', { name: /I understand/ }))
  await user.click(go)
  expect(await screen.findByText('Stopped here')).toBeInTheDocument()
  expect(created).toMatchObject({
    name: 'Friends',
    acceptEula: true,
    acceptLowMemory: true,
    modpack: { source: 'modrinth', projectId: 'cob', versionId: 'v1' },
  })
})

const inst = {
  id: 'abc123',
  name: 'Pack server',
  templateId: 'minecraft-java',
  templateName: 'Minecraft: Java Edition',
  state: 'stopped',
  installedAt: '2026-12-01T09:00:00Z',
  ports: [],
  installed: { modpack: 'modrinth/cob/v1' },
  permissions: allPerms,
}

test('a pack update shows conflicts, and one file is taken from the pack', async () => {
  const user = userEvent.setup()
  let sent: unknown
  mockApi({
    ...base,
    'GET /api/v1/templates': () => json(200, { templates: [template] }),
    [`GET ${B}`]: () => json(200, inst),
    [`GET ${B}/mods`]: () =>
      json(200, {
        available: true,
        label: 'Mods',
        dir: 'mods',
        sources: [],
        mods: [{ file: 'a.jar', name: 'Lithium', enabled: true, pack: true, source: 'modrinth' }],
      }),
    [`GET ${B}/mods/updates`]: () => json(200, { updates: [], errors: {}, checkedAt: '2026-12-22T09:00:00Z' }),
    [`GET ${B}/bundles`]: () => json(200, { bundles: [] }),
    [`GET ${B}/modpack`]: () =>
      json(200, {
        source: 'modrinth',
        projectId: 'cob',
        versionId: 'v1',
        name: 'Cobblemon',
        version: '1.6',
        minecraft: '1.21.1',
        flavorName: 'Fabric',
        pending: false,
        installedAt: '2026-12-01T09:00:00Z',
        left: [],
        update: { versionId: 'v2', version: '1.7' },
      }),
    [`POST ${B}/modpack/check`]: () =>
      json(200, {
        from: '1.6',
        to: '1.7',
        fromMinecraft: '1.21.1',
        toMinecraft: '1.21.1',
        newGame: false,
        added: [{ name: 'New one', to: '1' }],
        updated: [{ name: 'Lithium', from: '1', to: '2' }],
        removed: [],
        files: 3,
        kept: [],
        conflicts: ['config/a.toml', 'config/b.toml'],
        own: ['Extra'],
        needsMib: 6144,
        hasMib: 4096,
        confirm: 'c0de',
      }),
    [`POST ${B}/modpack`]: async (req: Request) => {
      sent = await req.json()
      return json(202, inst)
    },
  })
  renderAt('/instances/abc123/mods')
  expect(await screen.findByText('From the modpack')).toBeInTheDocument()
  await user.click(await screen.findByRole('button', { name: 'See what the update changes' }))
  const dialog = screen.getByRole('dialog')
  expect(await within(dialog).findByText('Lithium: 1 → 2')).toBeInTheDocument()
  expect(within(dialog).getByText(/needs about 6 GB memory, and this server has 4 GB/)).toBeInTheDocument()
  const b = within(dialog).getByRole('radiogroup', { name: 'Which version of config/b.toml' })
  expect(within(b).getByRole('radio', { name: 'Keep mine' })).toBeChecked()
  await user.click(within(b).getByRole('radio', { name: 'Use the pack’s' }))
  await user.click(within(dialog).getByRole('button', { name: 'Update to 1.7' }))
  await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  expect(sent).toEqual({
    pack: { source: 'modrinth', projectId: 'cob', versionId: 'v2' },
    confirm: 'c0de',
    take: ['config/b.toml'],
  })
})

test('the join page links to exactly the version the server runs', async () => {
  mockApi({
    ...base,
    'GET /api/v1/auth/session': () => json(401, { title: 'no' }),
    'GET /api/v1/join/tok': () =>
      json(200, {
        name: 'Pack server',
        game: 'Minecraft: Java Edition',
        look: { colour: 'moss', icon: 'auto', banner: 'auto' },
        available: true,
        open: true,
        state: '',
        canAsk: false,
        guides: [{ title: 'On a computer', address: 'home.example.org', steps: ['Join.'] }],
        modpack: {
          name: 'Cobblemon',
          version: '1.6',
          minecraft: '1.21.1',
          url: 'https://modrinth.com/modpack/cob/version/v1',
          download: false,
        },
      }),
  })
  renderAt('/join/tok')
  expect(await screen.findByRole('heading', { name: 'You need the modpack Cobblemon 1.6' })).toBeInTheDocument()
  expect(screen.getByRole('link', { name: 'Open the pack’s page' })).toHaveAttribute(
    'href',
    'https://modrinth.com/modpack/cob/version/v1',
  )
})
