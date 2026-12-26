// SPDX-License-Identifier: AGPL-3.0-or-later
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, test } from 'vitest'
import { admin, json, mockApi, renderAt } from '../test/helpers'

const none = { sizeBytes: 0, storedBytes: 0, usedBytes: 0 }
const some = { sizeBytes: 7e9, storedBytes: 3 * 1024 ** 3, usedBytes: 1024 ** 3 }

function open(first: Record<string, unknown>, change = () => json(200, first)) {
  mockApi({
    'GET /api/v1/status': () => json(200, { setupRequired: false }),
    'GET /api/v1/auth/session': () => json(200, { ...admin, twoFactorSetupRequired: false }),
    'GET /api/v1/instances': () => json(200, { instances: [] }),
    'GET /api/v1/system/compressed-memory': () => json(200, first),
    'PUT /api/v1/system/compressed-memory': change,
  })
  renderAt('/memory')
  return screen.findByRole('switch', { name: 'Compress memory on this machine' })
}

test('compressed memory is turned on with a switch', async () => {
  const toggle = await open({ on: false, canChange: true, running: [], compressed: none }, () =>
    json(200, { on: true, canChange: true, running: [], compressed: some }),
  )
  expect(toggle).not.toBeChecked()
  await userEvent.click(toggle)
  await screen.findByText(/3.0 GiB is squeezed into 1.0 GiB/)
  expect(toggle).toBeChecked()
})

test('it is not turned off under a running server', async () => {
  const toggle = await open({ on: true, canChange: true, running: ['Island'], compressed: some })
  expect(toggle).toBeDisabled()
  expect(screen.getByText(/first stop: Island/)).toBeInTheDocument()
})

test('a machine that cannot do it says why', async () => {
  const toggle = await open({ on: false, canChange: false, reason: 'lxc', running: [], compressed: none })
  expect(toggle).toBeDisabled()
  expect(screen.getByText(/Proxmox container/)).toBeInTheDocument()
})

test('a problem is shown and the switch stays off', async () => {
  const toggle = await open({ on: false, canChange: true, running: [], compressed: none }, () =>
    json(409, { status: 409, detail: 'This machine does not allow it.' }),
  )
  await userEvent.click(toggle)
  await screen.findByText('This machine does not allow it.')
  await waitFor(() => expect(toggle).not.toBeChecked())
})
