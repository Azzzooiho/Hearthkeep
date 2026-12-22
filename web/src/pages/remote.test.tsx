// SPDX-License-Identifier: AGPL-3.0-or-later
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { FoundTemplate } from '../api/community'
import type { RemoteView } from '../api/remote'
import { admin, json, mockApi, renderAt } from '../test/helpers'

const common: Parameters<typeof mockApi>[0] = {
  'GET /api/v1/status': () => json(200, { setupRequired: false }),
  'GET /api/v1/auth/session': () => json(200, { ...admin, twoFactorSetupRequired: false }),
  'GET /api/v1/instances': () => json(200, { instances: [] }),
}

test('Tailscale is installed, signed in, shared and paused from the page', async () => {
  let v: RemoteView = { state: 'missing', online: false, problems: [], canChange: true }
  const to = (next: Partial<RemoteView>) => () => json(200, (v = { ...v, ...next }))
  mockApi({
    ...common,
    'GET /api/v1/system/remote': () => json(200, v),
    'POST /api/v1/system/remote/install': to({ state: 'signed-out' }),
    'POST /api/v1/system/remote/sign-in': to({ signInUrl: 'https://login.tailscale.com/a/x1' }),
    'POST /api/v1/system/remote/pause': to({ state: 'paused' }),
    'POST /api/v1/system/remote/resume': to({
      state: 'connected',
      online: true,
      signInUrl: undefined,
      address: '100.64.0.5',
      panelUrl: 'http://100.64.0.5:8420',
      keyExpiry: new Date(Date.now() + 5 * 86400_000).toISOString(),
    }),
  })
  renderAt('/remote')
  const user = userEvent.setup()
  await screen.findByText('Not installed')
  await user.click(screen.getByRole('button', { name: 'Install Tailscale' }))
  await user.click(await screen.findByRole('button', { name: 'Sign in' }))
  expect((await screen.findByRole('link', { name: 'Open the sign-in page' })).getAttribute('href')).toBe(
    'https://login.tailscale.com/a/x1',
  )
  expect(screen.queryByText('Let your friends in')).toBeNull()

  v = { state: 'paused', online: false, problems: [], canChange: true }
  await user.click(await screen.findByRole('button', { name: 'Connect again' }, { timeout: 5000 }))
  await screen.findByText('Connected')
  screen.getByText('http://100.64.0.5:8420')
  screen.getByText('Let your friends in')
  expect(screen.getByRole('alert').textContent).toContain('Disable key expiry')
  await user.click(screen.getByRole('button', { name: 'Pause' }))
  const dialog = screen.getByRole('dialog')
  expect(dialog.textContent).toContain('you lose this page too')
  await user.click(within(dialog).getByRole('button', { name: 'Pause' }))
  await screen.findByText('Paused')
  expect(screen.queryByRole('dialog')).toBeNull()
}, 15_000)

test('without the helper the buttons are off and the reason is given', async () => {
  mockApi({
    ...common,
    'GET /api/v1/system/remote': () =>
      json(200, { state: 'missing', online: false, problems: [], canChange: false } satisfies RemoteView),
  })
  renderAt('/remote')
  expect((await screen.findByRole<HTMLButtonElement>('button', { name: 'Install Tailscale' })).disabled).toBe(true)
  screen.getByText(/helper service is not running/)
})

const found = (more: Partial<FoundTemplate>): FoundTemplate => ({
  path: 'a/template.yaml',
  hash: 'a'.repeat(64),
  id: 'a',
  name: 'Game A',
  content: 'id: a',
  status: 'new',
  changes: [],
  review: {
    image: 'debian:12',
    command: './server',
    hostNetwork: false,
    ports: ['27000/udp for players (game)'],
    downloads: ['1.0: https://example.com/server'],
    environment: [],
    files: [],
    warnings: ['Its container image is not pinned.'],
  },
  ...more,
})

test('a game is only added after review, and host networking is asked separately', async () => {
  const sent: unknown[] = []
  const host = found({ path: 'b/template.yaml', name: 'Game B', hash: 'b'.repeat(64) })
  host.review = { ...host.review!, hostNetwork: true }
  mockApi({
    ...common,
    'GET /api/v1/community-templates': () => json(200, { templates: [] }),
    'POST /api/v1/community-templates/check': () =>
      json(200, {
        repo: 'some/games',
        commit: 'c'.repeat(40),
        date: '2026-12-01T00:00:00Z',
        templates: [
          found({
            status: 'update',
            changes: [
              { kind: 'removed', text: 'image: old' },
              { kind: 'added', text: 'image: debian:12' },
            ],
          }),
          host,
          found({ path: 'c/template.yaml', name: undefined, review: undefined, problem: 'id is missing' }),
        ],
      }),
    'POST /api/v1/community-templates': async (r) => {
      sent.push(await r.json())
      return new Response(null, { status: 204 })
    },
  })
  renderAt('/games')
  const user = userEvent.setup()
  await user.type(await screen.findByLabelText('GitHub repository'), 'some/games')
  await user.click(screen.getByRole('button', { name: 'Show its games' }))
  await screen.findByText('Cannot be added: id is missing')

  await user.click(screen.getByRole('button', { name: 'Review Game A' }))
  let dialog = screen.getByRole('dialog', { name: 'Update Game A?' })
  within(dialog).getByText('What changed')
  within(dialog).getByText('1.0: https://example.com/server')
  await user.click(within(dialog).getByRole('button', { name: 'Cancel' }))

  await user.click(screen.getByRole('button', { name: 'Review Game B' }))
  dialog = screen.getByRole('dialog', { name: 'Add Game B?' })
  const add = within(dialog).getByRole<HTMLButtonElement>('button', { name: 'Add' })
  expect(add.disabled).toBe(true)
  await user.click(within(dialog).getByLabelText('I trust some/games'))
  expect(add.disabled).toBe(true)
  await user.click(within(dialog).getByLabelText(/may use this machine's network/))
  await user.click(add)
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  expect(sent).toEqual([
    {
      repo: 'some/games',
      commit: 'c'.repeat(40),
      path: 'b/template.yaml',
      hash: 'b'.repeat(64),
      acceptHostNetwork: true,
    },
  ])
})

test('a game that servers use cannot be removed', async () => {
  const t = {
    id: 'a',
    name: 'Game A',
    repo: 'some/games',
    commit: 'c'.repeat(40),
    path: 'a/template.yaml',
    hostNetwork: false,
    installedBy: 'admin',
    installedAt: '2026-12-01T00:00:00Z',
  }
  mockApi({
    ...common,
    'GET /api/v1/community-templates': () =>
      json(200, {
        templates: [
          { ...t, servers: 1 },
          { ...t, id: 'b', name: 'Game B', servers: 0 },
        ],
      }),
  })
  renderAt('/games')
  expect((await screen.findByRole<HTMLButtonElement>('button', { name: 'Remove Game A' })).disabled).toBe(true)
  expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Remove Game B' }).disabled).toBe(false)
})
