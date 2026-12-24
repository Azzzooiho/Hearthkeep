// SPDX-License-Identifier: AGPL-3.0-or-later
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { admin, json, mockApi, renderAt } from '../test/helpers'

const disk = (over: Record<string, unknown> = {}) => ({
  enabled: true,
  state: 'ready',
  total: 1_000_000_000_000,
  free: 750_000_000_000,
  retention: { keepLast: 10, keepDaily: 30 },
  waiting: 0,
  servers: [
    {
      id: 'here',
      name: 'Survival',
      game: 'Minecraft: Java Edition',
      canAdd: true,
      known: true,
      copies: 4,
      size: 4096,
      newest: '2026-12-10T10:00:00Z',
    },
    {
      id: 'gone',
      name: 'Old world',
      game: 'Minecraft: Java Edition',
      canAdd: true,
      known: false,
      eula: 'https://example.com/eula',
      copies: 1,
      size: 2048,
      newest: '2026-12-09T10:00:00Z',
    },
  ],
  ...over,
})

const base = {
  'GET /api/v1/status': () => json(200, { setupRequired: false }),
  'GET /api/v1/auth/session': () => json(200, admin),
}

test('explains how to set up a disk', async () => {
  let looked = false
  mockApi({
    ...base,
    'GET /api/v1/backup-disk': () => json(200, disk({ enabled: false, state: 'absent', servers: [] })),
    'POST /api/v1/backup-disk/check': () => {
      looked = true
      return json(200, disk({ servers: [] }))
    },
  })
  renderAt('/backup-disk')
  expect(await screen.findByText('hearthkeep backup-disk')).toBeInTheDocument()
  expect(screen.getByText(/erases everything on it/)).toBeInTheDocument()
  await userEvent.click(screen.getByRole('button', { name: 'Look again' }))
  expect(await screen.findByText('Connected')).toBeInTheDocument()
  expect(looked).toBe(true)
})

test('brings a server back and changes how much is kept', async () => {
  let brought: unknown
  let saved: unknown
  mockApi({
    ...base,
    'GET /api/v1/backup-disk': () => json(200, disk()),
    'PUT /api/v1/backup-disk': async (req) => {
      saved = await req.json()
      return json(200, disk({ retention: { keepLast: 3, keepDaily: 30 } }))
    },
    'POST /api/v1/backup-disk/servers/gone': async (req) => {
      brought = await req.json()
      return json(422, { detail: 'You must accept the licence first.' })
    },
  })
  renderAt('/backup-disk')
  const user = userEvent.setup()
  expect(await screen.findByText('Every backup is copied.')).toBeInTheDocument()
  const items = within(screen.getByRole('list', { name: 'Servers on this disk' })).getAllByRole('listitem')
  // Servers the panel still has can't be deleted or made twice.
  expect(within(items[0]!).queryByRole('button')).not.toBeInTheDocument()
  await user.click(within(items[1]!).getByRole('button', { name: 'Bring back' }))
  const dialog = within(screen.getByRole('dialog'))
  await user.click(dialog.getByRole('button', { name: 'Bring back' }))
  expect(await dialog.findByText('You must accept the licence first.')).toBeInTheDocument()
  expect(brought).toEqual({ acceptEula: false })
  await user.click(dialog.getByRole('checkbox'))
  await user.click(dialog.getByRole('button', { name: 'Bring back' }))
  await waitFor(() => expect(brought).toEqual({ acceptEula: true }))
  await user.click(dialog.getByRole('button', { name: 'Cancel' }))

  const newest = screen.getByLabelText('Newest copies')
  expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled()
  await user.clear(newest)
  expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled()
  await user.type(newest, '3')
  await user.click(screen.getByRole('button', { name: 'Save' }))
  await waitFor(() => expect(saved).toEqual({ enabled: true, retention: { keepLast: 3, keepDaily: 30 } }))
})

test('says what is wrong with the disk and what to do', async () => {
  mockApi({
    ...base,
    'GET /api/v1/backup-disk': () => json(200, disk({ state: 'absent', problem: 'missing', servers: [] })),
  })
  renderAt('/backup-disk')
  expect(await screen.findByRole('alert')).toHaveTextContent(/Plug the disk in again/)
  expect(screen.getByRole('switch', { name: 'Copy every backup to this disk' })).toBeChecked()
  expect(screen.getByRole('button', { name: 'Look again' })).toBeInTheDocument()
})
