// SPDX-License-Identifier: AGPL-3.0-or-later
import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { modIcon, parseModIds } from '../lib/mods'
import { admin, allPerms, json, mockApi, renderAt } from '../test/helpers'

const features = { playerAccess: false, packs: false, mods: false, entryList: false, content: false }

function template(id: string, f: Partial<typeof features>, settings: unknown[] = []) {
  return {
    id,
    name: id,
    summary: '',
    description: '',
    category: 'Games',
    icon: 'server',
    source: 'built-in',
    requirements: { minMemoryMiB: 512, recommendedMemoryMiB: 1024 },
    console: { input: 'stdin' },
    features: { ...features, ...f },
    ports: [],
    configFiles: [],
    settings,
  }
}

const server = (templateId: string) => ({
  id: 'abc123',
  name: 'Test',
  templateId,
  templateName: templateId,
  state: 'stopped',
  autostart: false,
  eulaAccepted: true,
  ports: [],
  installed: { flavor: 'paper', version: '1.21.4' },
  oomKilled: false,
  createdAt: '2026-12-01T09:00:00Z',
  permissions: allPerms,
})

function base(tpl: ReturnType<typeof template>) {
  return {
    'GET /api/v1/status': () => json(200, { setupRequired: false }),
    'GET /api/v1/auth/session': () => json(200, admin),
    'GET /api/v1/templates': () => json(200, { templates: [tpl] }),
    'GET /api/v1/instances/abc123': () => json(200, server(tpl.id)),
    'GET /api/v1/instances/abc123/network': () => json(200, { addresses: [] }),
  }
}

test('mod IDs are split, trimmed and kept once', () => {
  expect(parseModIds(' 12, 34,,12 ')).toEqual(['12', '34'])
  expect(parseModIds(undefined)).toEqual([])
})

test('only icons from the mod sites are shown', () => {
  expect(modIcon('https://cdn.modrinth.com/data/x/icon.png')).toBe('https://cdn.modrinth.com/data/x/icon.png')
  expect(modIcon('https://evil.example/track.gif')).toBeUndefined()
  expect(modIcon('http://cdn.modrinth.com/x.png')).toBeUndefined()
  expect(modIcon('not a url')).toBeUndefined()
})

test('the Mods tab lists plugins, searches and installs one', async () => {
  let installed: unknown
  let searched = ''
  mockApi({
    ...base(template('minecraft-java', { mods: true })),
    'GET /api/v1/instances/abc123/mods': () =>
      json(200, {
        available: true,
        label: 'Plugins',
        dir: 'plugins',
        gameVersion: '1.21.4',
        sources: ['modrinth', 'hangar', 'curseforge'],
        curseforgeKey: false,
        mods: [
          {
            file: 'ViaVersion.jar',
            name: 'ViaVersion',
            source: 'hangar',
            version: '5.2',
            enabled: true,
            missing: false,
            dependency: false,
          },
          { file: 'old.jar.disabled', name: 'old.jar', enabled: false, missing: false, dependency: false },
        ],
      }),
    'GET /api/v1/instances/abc123/mods/search': (req) => {
      searched = new URL(req.url).search
      return json(200, {
        total: 1,
        projects: [
          { source: 'modrinth', id: 'P1', slug: 'lp', name: 'LuckPerms', summary: 'Permissions', downloads: 1000 },
        ],
      })
    },
    'POST /api/v1/instances/abc123/mods': async (req) => {
      installed = await req.json()
      return json(200, {
        installed: [{ file: 'LuckPerms.jar', name: 'LuckPerms', enabled: true, missing: false, dependency: false }],
      })
    },
  })
  renderAt('/instances/abc123/mods')
  const user = userEvent.setup()
  expect(await screen.findByRole('link', { name: 'Mods' })).toBeVisible()
  expect(await screen.findByText('ViaVersion')).toBeVisible()
  expect(screen.getByText('Added by hand')).toBeVisible()
  // Without a key, CurseForge is not offered.
  const site = screen.getByLabelText('Site')
  expect(within(site).queryByRole('option', { name: 'CurseForge' })).toBeNull()
  expect(screen.getByText(/CurseForge needs an API key/)).toBeVisible()
  await user.type(screen.getByLabelText('Search'), 'luck')
  await user.click(screen.getByRole('button', { name: 'Search' }))
  await vi.waitFor(() => expect(searched).toContain('query=luck'))
  expect(searched).toContain('source=modrinth')
  await user.click(await screen.findByRole('button', { name: 'Install' }))
  expect(await screen.findByText('LuckPerms.')).toBeVisible()
  expect(installed).toEqual({ source: 'modrinth', projectId: 'P1' })
})

test('a server type without mods says so', async () => {
  mockApi({
    ...base(template('minecraft-java', { mods: true })),
    'GET /api/v1/instances/abc123/mods': () =>
      json(200, { available: false, message: 'Vanilla takes no mods.', sources: [], mods: [], curseforgeKey: false }),
  })
  renderAt('/instances/abc123/mods')
  expect(await screen.findByText('Vanilla takes no mods.')).toBeVisible()
})

test('the ARK mod list shows names, reorders and saves IDs in load order', async () => {
  let saved: unknown
  const tpl = template('ark-survival-ascended', {}, [
    {
      key: 'mods',
      label: 'Mods',
      group: 'Mods',
      type: 'string',
      default: '',
      editor: 'curseforgeMods',
      advanced: false,
      reinstall: false,
    },
  ])
  mockApi({
    ...base(tpl),
    'GET /api/v1/instances/abc123/settings': () => json(200, { values: { mods: '111,222' }, fileErrors: {} }),
    'GET /api/v1/curseforge/mods': () =>
      json(200, {
        projects: [{ source: 'curseforge', id: '111', slug: 's', name: 'Super Structures', summary: '', downloads: 1 }],
      }),
    'PUT /api/v1/instances/abc123/settings': async (req) => {
      saved = await req.json()
      return json(200, { values: {}, restartRequired: false, updateRequired: false })
    },
  })
  renderAt('/instances/abc123/settings')
  const user = userEvent.setup()
  expect(await screen.findByText('Super Structures')).toBeVisible()
  expect(screen.getByText('Mod 222')).toBeVisible()
  await user.click(screen.getByRole('button', { name: 'Move Super Structures down' }))
  await user.type(screen.getByPlaceholderText(/Project ID/), 'abc')
  await user.click(screen.getByRole('button', { name: 'Add' }))
  expect(screen.getByText(/is not a project ID/)).toBeVisible()
  await user.clear(screen.getByPlaceholderText(/Project ID/))
  await user.type(screen.getByPlaceholderText(/Project ID/), '333{Enter}')
  await user.click(screen.getByRole('button', { name: 'Save' }))
  await vi.waitFor(() => expect(saved).toBeDefined())
  expect(saved).toEqual({ values: { mods: '222,111,333' } })
})

test('Assetto Corsa track and layout come from uploaded content', async () => {
  let saved: unknown
  const tpl = template('assetto-corsa', { content: true }, [
    {
      key: 'track',
      label: 'Track folder',
      group: 'Race',
      type: 'string',
      default: 'imola',
      editor: 'track',
      advanced: false,
      reinstall: false,
    },
    {
      key: 'track_layout',
      label: 'Track layout',
      group: 'Race',
      type: 'string',
      default: '',
      editor: 'trackLayout',
      advanced: false,
      reinstall: false,
    },
  ])
  mockApi({
    ...base(tpl),
    'GET /api/v1/instances/abc123/settings': () =>
      json(200, { values: { track: 'imola', track_layout: '' }, fileErrors: {} }),
    'GET /api/v1/instances/abc123/content': () =>
      json(200, {
        cars: [],
        tracks: [
          { id: 'imola', name: 'Imola', layouts: [''] },
          { id: 'ks_nordschleife', name: 'Nordschleife', layouts: ['endurance', 'nordschleife'] },
        ],
      }),
    'PUT /api/v1/instances/abc123/settings': async (req) => {
      saved = await req.json()
      return json(200, { values: {}, restartRequired: true, updateRequired: false })
    },
  })
  renderAt('/instances/abc123/settings')
  const user = userEvent.setup()
  await user.selectOptions(await screen.findByRole('combobox', { name: 'Track folder' }), 'ks_nordschleife')
  const layout = screen.getByLabelText('Track layout')
  expect(within(layout).getByRole('option', { name: 'endurance' })).toBeInTheDocument()
  await user.selectOptions(layout, 'nordschleife')
  await user.click(screen.getByRole('button', { name: 'Save' }))
  await vi.waitFor(() => expect(saved).toBeDefined())
  expect(saved).toEqual({ values: { track: 'ks_nordschleife', track_layout: 'nordschleife' } })
})

test('an admin saves and removes the CurseForge key', async () => {
  let hasKey = false
  let sent: unknown
  mockApi({
    'GET /api/v1/status': () => json(200, { setupRequired: false }),
    'GET /api/v1/auth/session': () => json(200, admin),
    'GET /api/v1/integrations': () => json(200, { curseforgeKey: hasKey }),
    'PUT /api/v1/integrations/curseforge-key': async (req) => {
      sent = await req.json()
      hasKey = true
      return new Response(null, { status: 204 })
    },
    'DELETE /api/v1/integrations/curseforge-key': () => {
      hasKey = false
      return new Response(null, { status: 204 })
    },
  })
  renderAt('/mod-sites')
  const user = userEvent.setup()
  await user.type(await screen.findByLabelText('Key'), 'secret-key')
  await user.click(screen.getByRole('button', { name: 'Save key' }))
  expect(await screen.findByText(/A key is saved/)).toBeVisible()
  expect(sent).toEqual({ key: 'secret-key' })
  expect(screen.queryByDisplayValue('secret-key')).toBeNull()
  await user.click(screen.getByRole('button', { name: 'Remove key' }))
  await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Remove' }))
  expect(await screen.findByText('No key is saved.')).toBeVisible()
})
