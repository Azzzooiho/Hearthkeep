// SPDX-License-Identifier: AGPL-3.0-or-later
import { act, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { admin, FakeSocket, json, mockApi, renderAt } from '../test/helpers'

const sam = { user: { id: 2, username: 'sam', isAdmin: false }, csrfToken: 'csrf-2', version: 'dev', permissions: [] }

const server = (permissions: string[], over: Record<string, unknown> = {}) => ({
  id: 'abc123',
  name: 'Survival',
  templateId: 'minecraft-java',
  templateName: 'Minecraft: Java Edition',
  state: 'stopped',
  autostart: false,
  eulaAccepted: true,
  ports: [{ name: 'game', label: 'Game', protocol: 'tcp', port: 25565, public: true }],
  installed: { flavor: 'vanilla', version: '1.21.4' },
  installedAt: '2026-12-01T10:00:00Z',
  oomKilled: false,
  createdAt: '2026-12-01T09:00:00Z',
  permissions,
  ...over,
})

const operator = ['console.read', 'console.write', 'files.read', 'instance.view', 'power', 'backups']

test('an operator sees only what they may use', async () => {
  mockApi({
    'GET /api/v1/status': () => json(200, { setupRequired: false }),
    'GET /api/v1/auth/session': () => json(200, sam),
    'GET /api/v1/instances/abc123': () => json(200, server(operator)),
    'GET /api/v1/instances': () => json(200, { instances: [server(operator)] }),
  })
  renderAt('/instances/abc123')
  const tabs = await screen.findByRole('navigation', { name: 'Server sections' })
  // A group with one page has the name of that page.
  expect(
    within(tabs)
      .getAllByRole('link')
      .map((a) => a.textContent?.trim()),
  ).toEqual(['Overview', 'Players', 'Network', 'Backups', 'Tools'])
  expect(screen.getByRole('button', { name: 'Start' })).toBeEnabled()
  expect(screen.queryByRole('button', { name: 'Update' })).toBeNull()
  expect(screen.queryByText('Manage')).toBeNull()
  // No admin pages, no new servers.
  const nav = screen.getAllByRole('navigation', { name: 'Main' })[0]!
  expect(within(nav).queryByRole('link', { name: 'People' })).toBeNull()
  expect(within(nav).queryByRole('link', { name: 'Panel settings' })).toBeNull()
  expect(within(nav).getByRole('link', { name: 'Your account' })).toBeInTheDocument()
  expect(screen.queryByRole('link', { name: 'New server' })).toBeNull()
})

test('the pages of a server are in groups, and the picture is on the first page only', async () => {
  vi.stubGlobal('WebSocket', FakeSocket)
  mockApi({
    'GET /api/v1/status': () => json(200, { setupRequired: false }),
    'GET /api/v1/auth/session': () => json(200, sam),
    'GET /api/v1/instances/abc123': () => json(200, server(operator)),
  })
  const user = userEvent.setup()
  renderAt('/instances/abc123')
  await user.click(await screen.findByRole('link', { name: 'Tools' }))
  const tools = await screen.findByRole('list', { name: 'Tools' })
  expect(within(tools).getByRole('link', { name: 'Console' })).toHaveAttribute('aria-current', 'page')
  await waitFor(() => expect(document.querySelector('.warmth-picture')).toBeNull())
  for (const t of ['Files', 'Activity charts']) expect(within(tools).getByRole('link', { name: t })).toBeInTheDocument()
  await user.click(screen.getByRole('link', { name: 'Overview' }))
  await waitFor(() => expect(document.querySelector('.warmth-picture')).not.toBeNull())
  FakeSocket.last = null
})

test('an admin finds the things to set up once under Panel settings', async () => {
  mockApi({
    'GET /api/v1/status': () => json(200, { setupRequired: false }),
    'GET /api/v1/auth/session': () => json(200, admin),
  })
  const user = userEvent.setup()
  renderAt('/settings')
  expect(await screen.findByRole('heading', { name: 'Panel settings' })).toBeVisible()
  const nav = screen.getAllByRole('navigation', { name: 'Main' })[0]!
  expect(within(nav).getAllByRole('link')).toHaveLength(6)
  await user.click(screen.getByRole('link', { name: /^Mod sites/ }))
  expect(await screen.findByRole('heading', { name: 'Mod sites' })).toBeVisible()
  const back = within(screen.getByRole('main')).getByRole('link', { name: 'Panel settings' })
  expect(back).toHaveAttribute('href', '/settings')
})

test('a failed setup says what to do, with the technical part behind a click', async () => {
  mockApi({
    'GET /api/v1/status': () => json(200, { setupRequired: false }),
    'GET /api/v1/auth/session': () => json(200, sam),
    'GET /api/v1/instances/abc123': () =>
      json(
        200,
        server(operator, {
          state: 'install_failed',
          message: 'Hearthkeep could not reach example.org.\nGet "https://example.org/": dial tcp',
        }),
      ),
  })
  renderAt('/instances/abc123')
  expect(await screen.findByText('Hearthkeep could not reach example.org.')).toBeVisible()
  expect(screen.getByText('Setting up the server did not work')).toBeVisible()
  const raw = screen.getByText(/dial tcp/)
  expect(raw).not.toBeVisible()
  await userEvent.click(screen.getByText('Technical details'))
  expect(raw).toBeVisible()
})

test('a viewer can read the console but not type in it', async () => {
  vi.stubGlobal('WebSocket', FakeSocket)
  mockApi({
    'GET /api/v1/status': () => json(200, { setupRequired: false }),
    'GET /api/v1/auth/session': () => json(200, sam),
    'GET /api/v1/instances/abc123': () => json(200, server(['instance.view', 'console.read'], { state: 'running' })),
  })
  renderAt('/instances/abc123/console')
  await waitFor(() => expect(FakeSocket.last).not.toBeNull())
  act(() => FakeSocket.last!.open())
  const input = screen.getByLabelText('Command')
  await waitFor(() => expect(input).toHaveAttribute('placeholder', 'You can read along here, but not send commands'))
  expect(input).toBeDisabled()
})

test('read-only files open without a save button', async () => {
  mockApi({
    'GET /api/v1/status': () => json(200, { setupRequired: false }),
    'GET /api/v1/auth/session': () => json(200, sam),
    'GET /api/v1/instances/abc123': () => json(200, server(['instance.view', 'files.read'])),
    'GET /api/v1/instances/abc123/files': () =>
      json(200, {
        path: '',
        entries: [
          {
            name: 'server.properties',
            path: 'server.properties',
            isDir: false,
            size: 10,
            modifiedAt: '2026-12-01T10:00:00Z',
            mode: '0644',
            symlink: false,
          },
        ],
      }),
  })
  renderAt('/instances/abc123/files')
  expect(await screen.findByText('server.properties')).toBeInTheDocument()
  expect(screen.queryByRole('button', { name: 'Upload' })).toBeNull()
  expect(screen.queryByRole('button', { name: 'New folder' })).toBeNull()
  expect(screen.queryByLabelText('Select server.properties')).toBeNull()
  await userEvent.setup().click(screen.getByRole('button', { name: 'Actions for server.properties' }))
  const menu = screen.getByRole('menu')
  expect(within(menu).getByRole('menuitem', { name: 'View' })).toBeInTheDocument()
  expect(within(menu).queryByRole('menuitem', { name: 'Delete' })).toBeNull()
})

const roles = [
  {
    id: 1,
    name: 'Viewer',
    description: 'Sees the server.',
    permissions: ['instance.view', 'console.read'],
    builtin: true,
    grants: 0,
  },
  {
    id: 2,
    name: 'Operator',
    description: 'Runs the server.',
    permissions: ['instance.view', 'power'],
    builtin: true,
    grants: 1,
  },
  {
    id: 4,
    name: 'Server creator',
    description: 'Creates servers.',
    permissions: ['instances.create'],
    builtin: true,
    grants: 0,
  },
]

test('the users page lists access and creates an invitation link once', async () => {
  let invite: Record<string, unknown> = {}
  mockApi({
    'GET /api/v1/status': () => json(200, { setupRequired: false }),
    'GET /api/v1/auth/session': () => json(200, admin),
    'GET /api/v1/users': () =>
      json(200, {
        users: [
          { id: 1, username: 'admin', isAdmin: true, disabled: false, createdAt: '2026-12-01T09:00:00Z', grants: [] },
          {
            id: 2,
            username: 'sam',
            isAdmin: false,
            disabled: false,
            createdAt: '2026-12-02T09:00:00Z',
            grants: [
              {
                id: 7,
                userId: 2,
                username: 'sam',
                roleId: 2,
                roleName: 'Operator',
                permissions: [],
                instanceId: 'abc123',
                instanceName: 'Survival',
              },
            ],
          },
        ],
      }),
    'GET /api/v1/roles': () => json(200, { roles }),
    'GET /api/v1/instances': () => json(200, { instances: [server([])] }),
    'POST /api/v1/invites': async (req) => {
      invite = await req.json()
      return json(201, {
        token: 'tok_abcdefghijklmnopqrstuvwxyz',
        invite: {
          id: 3,
          note: 'Alex',
          roleId: 2,
          roleName: 'Operator',
          instanceId: 'abc123',
          instanceName: 'Survival',
          createdBy: 'admin',
          createdAt: '',
          expiresAt: '',
          status: 'open',
        },
      })
    },
    'GET /api/v1/invites': () => json(200, { invites: [] }),
  })
  renderAt('/users')
  expect(await screen.findByText('Operator on Survival')).toBeInTheDocument()
  // You cannot disable or delete yourself.
  const me = screen.getByText('You').closest('div')!.parentElement!
  expect(within(me).queryByRole('button', { name: 'Disable' })).toBeNull()

  const user = userEvent.setup()
  await user.click(screen.getByRole('button', { name: 'Invite someone' }))
  const dialog = await screen.findByRole('dialog', { name: 'Invite someone' })
  await user.type(within(dialog).getByLabelText('Note'), 'Alex')
  await user.selectOptions(within(dialog).getByLabelText('Where'), 'abc123')
  // A role that only creates servers is not offered for one server.
  expect(within(dialog).queryByRole('option', { name: 'Server creator' })).toBeNull()
  await user.click(within(dialog).getByRole('button', { name: 'Create link' }))
  const shown = await screen.findByRole('dialog', { name: 'Invitation link' })
  expect(within(shown).getByText(`${window.location.origin}/invite/tok_abcdefghijklmnopqrstuvwxyz`)).toBeInTheDocument()
  expect(invite).toEqual({ note: 'Alex', roleId: 2, instanceId: 'abc123', expiresInHours: 168 })
})

test('an invitation link creates the account and signs in', async () => {
  let accepted: Record<string, unknown> = {}
  let signedIn = false
  mockApi({
    'GET /api/v1/status': () => json(200, { setupRequired: false }),
    'GET /api/v1/auth/session': () => (signedIn ? json(200, sam) : json(401, { status: 401 })),
    'GET /api/v1/invite/tok_abcdefghijklmnopqrstuvwxyz': () =>
      json(200, {
        roleName: 'Operator',
        instanceName: 'Survival',
        allServers: false,
        expiresAt: '2026-12-26T09:00:00Z',
      }),
    'POST /api/v1/invite/tok_abcdefghijklmnopqrstuvwxyz/accept': async (req) => {
      accepted = await req.json()
      signedIn = true
      return json(201, sam)
    },
    'GET /api/v1/tour': () => json(200, { open: true, steps: [] }),
    'GET /api/v1/instances': () => json(200, { instances: [] }),
  })
  renderAt('/invite/tok_abcdefghijklmnopqrstuvwxyz')
  expect(await screen.findByText(/You get the Operator role on Survival/)).toBeInTheDocument()
  const user = userEvent.setup()
  await user.type(screen.getByLabelText('Username'), 'sam')
  await user.type(screen.getByLabelText('Password'), 'friend-password')
  await user.type(screen.getByLabelText('Confirm password'), 'friend-password')
  await user.click(screen.getByRole('button', { name: 'Create account' }))
  expect(await screen.findByRole('heading', { name: 'Welcome in' })).toBeInTheDocument()
  expect(accepted).toEqual({ username: 'sam', password: 'friend-password' })
  expect(await screen.findByText(/Nobody has shared a server with you yet/)).toBeInTheDocument()
})

test('making someone an administrator asks for your own password', async () => {
  let sent: Record<string, unknown> = {}
  const people = (isAdmin: boolean) => [
    { id: 1, username: 'admin', isAdmin: true, disabled: false, createdAt: '2026-12-01T09:00:00Z', grants: [] },
    { id: 2, username: 'sam', isAdmin, disabled: false, createdAt: '2026-12-02T09:00:00Z', grants: [] },
  ]
  let done = false
  mockApi({
    'GET /api/v1/status': () => json(200, { setupRequired: false }),
    'GET /api/v1/auth/session': () => json(200, admin),
    'GET /api/v1/users': () => json(200, { users: people(done) }),
    'GET /api/v1/instances': () => json(200, { instances: [] }),
    'PATCH /api/v1/users/2': async (req) => {
      sent = await req.json()
      done = true
      return json(200, people(true)[1])
    },
  })
  renderAt('/users')
  await userEvent.click(await screen.findByRole('button', { name: 'Make admin' }))
  const dialog = await screen.findByRole('dialog', { name: 'Make sam an administrator?' })
  const yes = within(dialog).getByRole('button', { name: 'Make admin' })
  expect(yes).toBeDisabled()
  await userEvent.type(within(dialog).getByLabelText('Your own password'), 'my password')
  await userEvent.click(yes)
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  expect(sent).toEqual({ isAdmin: true, yourPassword: 'my password' })
})
