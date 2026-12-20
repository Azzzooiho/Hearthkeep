// SPDX-License-Identifier: AGPL-3.0-or-later
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { admin, allPerms, json, mockApi, renderAt } from '../test/helpers'

const server = (permissions: string[]) => ({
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
  permissions,
})

function setup(sftp: Record<string, unknown>, permissions: string[] = allPerms) {
  mockApi({
    'GET /api/v1/status': () => json(200, { setupRequired: false }),
    'GET /api/v1/auth/session': () => json(200, admin),
    'GET /api/v1/instances/abc123': () => json(200, server(permissions)),
    'GET /api/v1/instances/abc123/files': () => json(200, { path: '', entries: [] }),
    'GET /api/v1/sftp': () => json(200, sftp),
  })
  renderAt('/instances/abc123/files')
}

test('shows how to connect with an SFTP app', async () => {
  setup({ enabled: true, port: 2022, fingerprint: 'SHA256:abcdef', username: 'admin' })
  const user = userEvent.setup()
  await user.click(await screen.findByText('Use an app like FileZilla or WinSCP'))
  expect(screen.getByText('2022')).toBeVisible()
  expect(screen.getByText('admin', { selector: 'dd' })).toBeVisible()
  expect(screen.getByText('SHA256:abcdef')).toBeVisible()
  expect(screen.queryByText(/but not change them/)).toBeNull()
})

test('says when SFTP is turned off', async () => {
  setup({ enabled: false, port: 0, fingerprint: '', username: 'admin' })
  const user = userEvent.setup()
  await user.click(await screen.findByText('Use an app like FileZilla or WinSCP'))
  expect(screen.getByText(/SFTP is turned off on this panel/)).toBeVisible()
})

test('read-only users are told they cannot change files', async () => {
  setup({ enabled: true, port: 2022, fingerprint: 'SHA256:abcdef', username: 'admin' }, ['instance.view', 'files.read'])
  const user = userEvent.setup()
  await user.click(await screen.findByText('Use an app like FileZilla or WinSCP'))
  expect(screen.getByText(/You can download files here but not change them\./)).toBeVisible()
})
