// SPDX-License-Identifier: AGPL-3.0-or-later
import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { admin, allPerms, json, mockApi, renderAt } from '../test/helpers'

const features = { playerAccess: false, packs: false, entryList: false, content: false }

const template = {
  id: 'ark-survival-ascended',
  name: 'ARK',
  summary: '',
  description: '',
  category: 'Survival',
  icon: 'server',
  source: 'built-in',
  requirements: { minMemoryMiB: 12288, recommendedMemoryMiB: 16384 },
  console: { input: 'rcon' },
  features,
  ports: [],
  configFiles: [],
  settings: [
    {
      key: 'platforms',
      label: 'Who can join',
      group: 'Server',
      type: 'multiselect',
      default: ['PC'],
      advanced: false,
      reinstall: false,
      options: [
        { value: 'PC', label: 'PC (Steam)' },
        { value: 'XSX', label: 'Xbox' },
        { value: 'PS5', label: 'PlayStation 5' },
      ],
    },
    {
      key: 'difficulty',
      label: 'Difficulty',
      group: 'Server',
      type: 'float',
      default: 1,
      advanced: false,
      reinstall: false,
    },
    {
      key: 'steam_account',
      label: 'Steam account',
      group: 'Install',
      type: 'steamAccount',
      default: '',
      advanced: false,
      reinstall: false,
    },
  ],
}

function server(extra: Record<string, unknown> = {}) {
  return {
    id: 'abc123',
    name: 'Test',
    templateId: template.id,
    templateName: template.id,
    state: 'stopped',
    autostart: false,
    eulaAccepted: true,
    ports: [],
    installed: {},
    oomKilled: false,
    createdAt: '2026-12-01T09:00:00Z',
    permissions: allPerms,
    ...extra,
  }
}

const base = {
  'GET /api/v1/status': () => json(200, { setupRequired: false }),
  'GET /api/v1/auth/session': () => json(200, admin),
  'GET /api/v1/templates': () => json(200, { templates: [template] }),
  'GET /api/v1/instances/abc123/network': () => json(200, { addresses: [] }),
  'GET /api/v1/steam-accounts': () =>
    json(200, { accounts: [{ id: '4', username: 'racer', createdAt: '2026-12-01T09:00:00Z' }] }),
}

test('crossplay, decimal and Steam account settings are saved in their own types', async () => {
  let saved: unknown
  mockApi({
    ...base,
    'GET /api/v1/instances/abc123': () => json(200, server()),
    'GET /api/v1/instances/abc123/settings': () =>
      json(200, { values: { platforms: ['PC'], difficulty: 1, steam_account: '' }, fileErrors: {} }),
    'PUT /api/v1/instances/abc123/settings': async (req) => {
      saved = await req.json()
      return json(200, { values: {}, restartRequired: false, updateRequired: false })
    },
  })
  renderAt('/instances/abc123/settings')
  const user = userEvent.setup()
  const group = await screen.findByRole('group', { name: 'Who can join' })
  expect(within(group).getByRole('checkbox', { name: 'PC (Steam)' })).toBeChecked()
  await user.click(within(group).getByRole('checkbox', { name: 'PlayStation 5' }))
  const difficulty = screen.getByLabelText('Difficulty')
  await user.clear(difficulty)
  await user.type(difficulty, '2.5')
  await user.selectOptions(await screen.findByLabelText('Steam account'), 'racer')
  await user.click(screen.getByRole('button', { name: 'Save' }))
  await vi.waitFor(() => expect(saved).toBeDefined())
  expect(saved).toEqual({ values: { platforms: ['PC', 'PS5'], difficulty: '2.5', steam_account: '4' } })
})

test('a Steam Guard question is answered from the server page', async () => {
  let answered: unknown
  mockApi({
    ...base,
    'GET /api/v1/instances/abc123': () =>
      json(
        200,
        server({
          state: 'installing',
          prompt: { kind: 'steamGuard', message: 'Steam Guard code:', since: '2026-12-19T10:00:00Z' },
        }),
      ),
    'POST /api/v1/instances/abc123/prompt': async (req) => {
      answered = await req.json()
      return new Response(null, { status: 204 })
    },
  })
  renderAt('/instances/abc123')
  const user = userEvent.setup()
  await user.type(await screen.findByLabelText('Steam Guard code'), 'X7K2Q')
  await user.click(screen.getByRole('button', { name: 'Send code' }))
  await vi.waitFor(() => expect(answered).toEqual({ answer: 'X7K2Q' }))
})

test('admins save Steam accounts without seeing passwords again', async () => {
  let created: unknown
  const calls = mockApi({
    ...base,
    'POST /api/v1/steam-accounts': async (req) => {
      created = await req.json()
      return json(201, { id: '5', username: 'second', createdAt: '2026-12-19T10:00:00Z' })
    },
    'DELETE /api/v1/steam-accounts/4': () => new Response(null, { status: 204 }),
  })
  renderAt('/steam-accounts')
  const user = userEvent.setup()
  expect(await screen.findByText('racer')).toBeVisible()
  expect(screen.getByText('Not used yet')).toBeVisible()
  await user.click(screen.getByRole('button', { name: 'Add account' }))
  await user.type(screen.getByLabelText('Account name'), 'second')
  await user.type(screen.getByLabelText('Password'), 'pw 123')
  await user.click(screen.getByRole('button', { name: 'Save' }))
  await vi.waitFor(() => expect(created).toEqual({ username: 'second', password: 'pw 123' }))

  await user.click(screen.getByRole('button', { name: 'Remove racer' }))
  await user.click(screen.getByRole('button', { name: 'Remove' }))
  await vi.waitFor(() =>
    expect(calls.some((c) => c.method === 'DELETE' && c.url.endsWith('/api/v1/steam-accounts/4'))).toBe(true),
  )
})
