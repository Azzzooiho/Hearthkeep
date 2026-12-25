// SPDX-License-Identifier: AGPL-3.0-or-later
import { screen } from '@testing-library/react'
import { admin, json, mockApi, renderAt } from '../test/helpers'

const docker: Parameters<typeof mockApi>[0] = {
  'GET /api/v1/status': () => json(200, { setupRequired: false, container: true }),
  'GET /api/v1/auth/session': () => json(200, { ...admin, twoFactorSetupRequired: false }),
  'GET /api/v1/instances': () => json(200, { instances: [] }),
}

test('in Docker, the first page shows the command for Docker', async () => {
  mockApi({
    'GET /api/v1/status': () => json(200, { setupRequired: true, container: true }),
    'GET /api/v1/auth/session': () => json(401, { detail: 'no' }),
  })
  renderAt('/setup')
  await screen.findByText('docker compose exec hearthkeep hearthkeep setup-token')
  expect(screen.queryByText('sudo hearthkeep setup-token')).toBeNull()
})

test('in Docker, Tailscale is set up with commands instead of buttons', async () => {
  mockApi({
    ...docker,
    'GET /api/v1/system/remote': () => json(200, { state: 'missing', online: false, problems: [], canChange: false }),
  })
  renderAt('/remote')
  await screen.findByText('sudo tailscale up')
  expect(screen.queryByRole('button', { name: 'Install Tailscale' })).toBeNull()
  expect(screen.queryByText(/helper service/)).toBeNull()
})

test('in Docker, a fixed version is explained with the command that always works', async () => {
  mockApi({
    ...docker,
    'GET /api/v1/system/update': () =>
      json(200, {
        current: '2.4.0',
        latest: '2.5.0',
        available: true,
        canInstall: false,
        reason: 'compose.yaml asks for one fixed version',
        auto: false,
        beta: false,
      }),
  })
  renderAt('/about')
  await screen.findByText('docker compose pull && docker compose up -d')
  expect(screen.queryByRole('button', { name: 'Update now' })).toBeNull()
})
