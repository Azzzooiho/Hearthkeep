// SPDX-License-Identifier: AGPL-3.0-or-later
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { admin, allPerms, json, mockApi, renderAt } from '../test/helpers'

const features = { players: false, bridge: false, playerAccess: false, packs: false, entryList: false, content: false }

function template(id: string, f: Partial<typeof features>, extra: Record<string, unknown> = {}) {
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
    settings: [],
    ...extra,
  }
}

function server(templateId: string) {
  return {
    id: 'abc123',
    name: 'Test',
    templateId,
    templateName: templateId,
    state: 'stopped',
    autostart: false,
    eulaAccepted: true,
    ports: [],
    installed: {},
    oomKilled: false,
    createdAt: '2026-12-01T09:00:00Z',
    permissions: allPerms,
  }
}

function setup(tpl: ReturnType<typeof template>, routes: Parameters<typeof mockApi>[0], path: string) {
  const calls = mockApi({
    'GET /api/v1/status': () => json(200, { setupRequired: false }),
    'GET /api/v1/auth/session': () => json(200, admin),
    'GET /api/v1/templates': () => json(200, { templates: [tpl] }),
    'GET /api/v1/instances/abc123': () => json(200, server(tpl.id)),
    'GET /api/v1/instances/abc123/network': () => json(200, { addresses: [] }),
    'GET /api/v1/instances/abc123/people': () =>
      json(200, {
        players: [],
        actions: [],
        online: 0,
        max: 0,
        knowsNames: true,
        knowsBans: true,
        hasAllowlist: true,
        allowlistOn: true,
        editions: ['bedrock'],
      }),
    'GET /api/v1/instances/abc123/people/lookup': () => json(200, { status: 'found', name: 'Alex' }),
    ...routes,
  })
  renderAt(path)
  return calls
}

test('the Bedrock allow list adds a player and saves the list', async () => {
  let saved: unknown
  setup(
    template('minecraft-bedrock', { players: true, playerAccess: true }),
    {
      'GET /api/v1/instances/abc123/access': () =>
        json(200, {
          allowlist: [{ name: 'Steve', ignoresPlayerLimit: false }],
          permissions: [],
          levels: ['visitor', 'member', 'operator'],
          seen: [],
        }),
      'PUT /api/v1/instances/abc123/access/allowlist': async (req) => {
        saved = await req.json()
        return json(200, saved)
      },
    },
    '/instances/abc123/players',
  )
  const user = userEvent.setup()
  expect(await screen.findByText('Steve')).toBeVisible()
  await user.type(screen.getByLabelText('Gamertag'), 'Alex')
  await user.keyboard('{Enter}')
  await user.click(screen.getByRole('button', { name: 'Save allow list' }))
  await vi.waitFor(() =>
    expect(saved).toEqual({
      entries: [
        { name: 'Steve', ignoresPlayerLimit: false },
        { name: 'Alex', ignoresPlayerLimit: false },
      ],
    }),
  )
})

test('Assetto Corsa shows uploaded cars and saves a bigger grid', async () => {
  let saved: { entries: { model: string }[] } | undefined
  setup(
    template('assetto-corsa-assettoserver', { entryList: true, content: true }),
    {
      'GET /api/v1/instances/abc123/content': () =>
        json(200, {
          cars: [{ id: 'ks_mazda_mx5_cup', name: 'Mazda MX-5 Cup', skins: ['red', 'blue'] }],
          tracks: [{ id: 'magione', name: 'Magione', layouts: [] }],
        }),
      'GET /api/v1/instances/abc123/entry-list': () =>
        json(200, { entries: [{ model: 'ks_mazda_mx5_cup', skin: 'red' }] }),
      'PUT /api/v1/instances/abc123/entry-list': async (req) => {
        saved = await req.json()
        return json(200, saved)
      },
    },
    '/instances/abc123/racing',
  )
  const user = userEvent.setup()
  expect(await screen.findByText('Cars (1)')).toBeVisible()
  expect(screen.getByText('Tracks (1)')).toBeVisible()
  await user.click(await screen.findByRole('button', { name: 'Copy slot 1' }))
  await user.click(screen.getByRole('button', { name: 'Save grid' }))
  await vi.waitFor(() => expect(saved?.entries).toHaveLength(2))
  expect(saved?.entries.every((e) => e.model === 'ks_mazda_mx5_cup')).toBe(true)
})

test('templates without player lists or cars hide those tabs', async () => {
  setup(template('minecraft-java', {}), {}, '/instances/abc123')
  expect(await screen.findByRole('link', { name: 'Overview' })).toBeVisible()
  expect(screen.queryByRole('link', { name: 'Players' })).toBeNull()
  expect(screen.queryByRole('link', { name: 'Cars & grid' })).toBeNull()
})

test('the overview explains which server files to upload', async () => {
  setup(
    template('assetto-corsa', {}, { upload: { instructions: 'Copy the server folder.', requires: ['acServer'] } }),
    {},
    '/instances/abc123',
  )
  expect(await screen.findByText('Copy the server folder.')).toBeVisible()
  expect(screen.getByText('acServer')).toBeVisible()
  expect(screen.getByRole('link', { name: 'Open the file manager' })).toHaveAttribute('href', '/instances/abc123/files')
})
