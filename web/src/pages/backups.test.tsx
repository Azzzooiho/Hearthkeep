// SPDX-License-Identifier: AGPL-3.0-or-later
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { admin, allPerms, json, mockApi, renderAt } from '../test/helpers'

const server = (over: Record<string, unknown> = {}) => ({
  id: 'abc123',
  name: 'Survival',
  templateId: 'minecraft-java',
  templateName: 'Minecraft: Java Edition',
  state: 'stopped',
  autostart: false,
  eulaAccepted: true,
  ports: [],
  installed: { flavor: 'vanilla', version: '1.21.4' },
  oomKilled: false,
  createdAt: '2026-12-01T09:00:00Z',
  permissions: allPerms,
  ...over,
})

const backup = (over: Record<string, unknown> = {}) => ({
  id: 'b1',
  kind: 'manual',
  status: 'ok',
  note: 'before the nether update',
  files: 74,
  bytes: 2_000_000,
  size: 1_048_576,
  sha256: 'a'.repeat(64),
  pinned: false,
  createdBy: 'admin',
  createdAt: '2026-12-10T10:00:00Z',
  ...over,
})

const list = (backups: unknown[], onlyOnDisk: unknown[] = []) => ({
  backups,
  onlyOnDisk,
  retention: { keepLast: 7, keepDaily: 7 },
})

test('lists backups and restores one after a safety backup', async () => {
  let restoreBody: unknown
  mockApi({
    'GET /api/v1/status': () => json(200, { setupRequired: false }),
    'GET /api/v1/auth/session': () => json(200, admin),
    'GET /api/v1/instances/abc123': () => json(200, server()),
    'GET /api/v1/instances/abc123/backups': () =>
      json(
        200,
        list([backup(), backup({ id: 'b2', kind: 'pre-update', note: '', status: 'failed', error: 'disk full' })]),
      ),
    'POST /api/v1/instances/abc123/backups/b1/restore': async (req) => {
      restoreBody = await req.json()
      return json(202, server({ busy: 'restoring' }))
    },
  })
  renderAt('/instances/abc123/backups')
  const items = within(await screen.findByRole('list', { name: 'Backups' })).getAllByRole('listitem')
  expect(items).toHaveLength(2)
  expect(within(items[0]!).getByText('before the nether update')).toBeInTheDocument()
  expect(within(items[0]!).getByRole('link', { name: 'Download' })).toHaveAttribute(
    'href',
    '/api/v1/instances/abc123/backups/b1/download',
  )
  expect(within(items[1]!).getByText('This backup failed: disk full')).toBeInTheDocument()
  expect(within(items[1]!).queryByRole('button', { name: 'Restore' })).toBeNull()
  expect(screen.getByText(/Keeps the newest 7 backups, plus one from each of the last 7 days\./)).toBeInTheDocument()

  const user = userEvent.setup()
  await user.click(within(items[0]!).getByRole('button', { name: 'Restore' }))
  const dialog = screen.getByRole('dialog', { name: 'Restore this backup?' })
  expect(within(dialog).getByRole('switch', { name: 'Back up the current files first' })).toHaveAttribute(
    'aria-checked',
    'true',
  )
  await user.click(within(dialog).getByRole('button', { name: 'Restore' }))
  await waitFor(() => expect(restoreBody).toEqual({ safetyBackup: true }))
})

test('a running server warns before a restore and starts a backup with a note', async () => {
  let created: unknown
  mockApi({
    'GET /api/v1/status': () => json(200, { setupRequired: false }),
    'GET /api/v1/auth/session': () => json(200, admin),
    'GET /api/v1/instances/abc123': () => json(200, server({ state: 'running' })),
    'GET /api/v1/instances/abc123/backups': () => json(200, list([backup()])),
    'POST /api/v1/instances/abc123/backups': async (req) => {
      created = await req.json()
      return json(202, backup({ id: 'b3', status: 'running' }))
    },
  })
  renderAt('/instances/abc123/backups')
  const user = userEvent.setup()
  await user.click(await screen.findByRole('button', { name: 'Restore' }))
  expect(screen.getByText('Stop the server first. A running server can’t be restored.')).toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Cancel' }))

  await user.click(screen.getByRole('button', { name: 'Back up now' }))
  await user.type(screen.getByLabelText('Note (optional)'), ' weekly ')
  await user.click(screen.getByRole('button', { name: 'Start backup' }))
  await waitFor(() => expect(created).toEqual({ note: 'weekly' }))
})

test('restores a backup that is only on the backup disk', async () => {
  let restored = ''
  const session = { ...admin }
  mockApi({
    'GET /api/v1/status': () => json(200, { setupRequired: false }),
    'GET /api/v1/auth/session': () => json(200, session),
    'GET /api/v1/instances/abc123': () => json(200, server()),
    'GET /api/v1/instances/abc123/backups': () =>
      json(200, list([backup({ copied: true })], [backup({ id: 'b9', note: 'long gone' })])),
    'POST /api/v1/instances/abc123/backup-copies/b9/restore': () => {
      restored = 'b9'
      return json(202, server({ busy: 'restoring' }))
    },
  })
  renderAt('/instances/abc123/backups')
  const user = userEvent.setup()
  expect(await screen.findByText('Also on the backup disk')).toBeInTheDocument()
  const gone = within(screen.getByRole('list', { name: 'Only on the backup disk' }))
  expect(gone.getByRole('link', { name: 'Download' })).toHaveAttribute(
    'href',
    '/api/v1/instances/abc123/backup-copies/b9/download',
  )
  expect(gone.queryByRole('button', { name: 'Pin' })).not.toBeInTheDocument()
  expect(gone.getByRole('button', { name: /Delete/ })).toBeInTheDocument()
  await user.click(gone.getByRole('button', { name: 'Restore' }))
  await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Restore' }))
  await waitFor(() => expect(restored).toBe('b9'))
})
