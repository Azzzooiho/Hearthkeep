// SPDX-License-Identifier: AGPL-3.0-or-later
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { admin, allPerms, json, mockApi, renderAt } from '../test/helpers'

const dots = '••••••••'

const ports = [
  { name: 'game', label: 'Game', protocol: 'udp', port: 2456, public: true, standard: 2456 },
  { name: 'query', label: 'Server list', protocol: 'udp', port: 2457, public: true, standard: 2457, follows: 'game' },
]

const instance = {
  id: 'abc123',
  name: 'Cars',
  templateId: 'cars',
  templateName: 'Cars',
  state: 'stopped',
  autostart: false,
  eulaAccepted: true,
  ports,
  installed: {},
  oomKilled: false,
  createdAt: '2026-12-01T09:00:00Z',
  permissions: allPerms,
}

const setting = { group: 'Server', default: '', advanced: false, reinstall: false }
const template = {
  id: 'cars',
  name: 'Cars',
  summary: '',
  description: '',
  category: 'Racing',
  icon: 'car',
  source: 'built-in',
  requirements: { minMemoryMiB: 256, recommendedMemoryMiB: 1024 },
  console: { input: 'stdin' },
  features: { playerAccess: false, packs: false, entryList: false, content: false },
  ports: [],
  configFiles: [],
  settings: [
    { ...setting, key: 'auth_key', label: 'Key', type: 'secret' },
    { ...setting, key: 'title', label: 'Title', type: 'string' },
  ],
}

const base = {
  'GET /api/v1/status': () => json(200, { setupRequired: false }),
  'GET /api/v1/auth/session': () => json(200, admin),
  'GET /api/v1/templates': () => json(200, { templates: [template] }),
  'GET /api/v1/instances/abc123': () => json(200, instance),
  'GET /api/v1/instances/abc123/network': () =>
    json(200, { ports, addresses: [], forwardTo: '', forwarding: { enabled: false }, outsideTest: '' }),
}

test('a saved key shows as dots, is not sent again, and typing replaces it', async () => {
  const saved: unknown[] = []
  mockApi({
    ...base,
    'GET /api/v1/instances/abc123/settings': () =>
      json(200, { values: { auth_key: dots, title: 'A' }, fileErrors: {} }),
    'PUT /api/v1/instances/abc123/settings': async (req) => {
      saved.push(await req.json())
      return json(200, { values: { auth_key: dots, title: 'B' }, restartRequired: false, updateRequired: false })
    },
  })
  renderAt('/instances/abc123/settings')
  const user = userEvent.setup()
  const key = await screen.findByLabelText('Key')
  expect(key).toHaveAttribute('type', 'password')
  expect(key).toHaveValue(dots)
  await user.type(screen.getByLabelText('Title'), 'B')
  await user.click(screen.getByRole('button', { name: 'Save' }))
  await waitFor(() => expect(saved).toEqual([{ values: { title: 'AB' } }]))
  await user.click(await screen.findByLabelText('Key'))
  await user.paste('new-key')
  // No dots are left in what was typed.
  expect((screen.getByLabelText('Key') as HTMLInputElement).value).toBe('new-key')
  await user.click(screen.getByRole('button', { name: 'Save' }))
  await waitFor(() => expect(saved[1]).toMatchObject({ values: { auth_key: 'new-key' } }))
})

test('a port tied to another one is explained instead of asked for', async () => {
  let saved: unknown
  mockApi({
    ...base,
    'PUT /api/v1/instances/abc123/ports': async (req) => {
      saved = await req.json()
      return json(200, instance)
    },
  })
  renderAt('/instances/abc123/network')
  const user = userEvent.setup()
  const game = await screen.findByLabelText('Game (UDP)')
  expect(screen.queryByLabelText('Server list (UDP)')).toBeNull()
  expect(screen.getByText(/It always moves together with Game/)).toBeVisible()
  await user.clear(game)
  await user.type(game, '3000')
  await user.click(screen.getByRole('button', { name: 'Save ports' }))
  await waitFor(() => expect(saved).toEqual({ ports: { game: 3000 } }))
})
