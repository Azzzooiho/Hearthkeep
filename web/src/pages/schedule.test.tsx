// SPDX-License-Identifier: AGPL-3.0-or-later
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { admin, allPerms, json, mockApi, renderAt } from '../test/helpers'

const server = (permissions: string[]) => ({
  id: 'abc123',
  name: 'Survival',
  templateId: 'minecraft-java',
  templateName: 'Minecraft: Java Edition',
  state: 'running',
  autostart: false,
  eulaAccepted: true,
  ports: [],
  oomKilled: false,
  createdAt: '2026-12-01T09:00:00Z',
  permissions,
})

const task = {
  id: 1,
  name: 'Nightly restart',
  cron: '0 4 * * *',
  action: 'restart',
  warnMinutes: 5,
  onlyWhenEmpty: true,
  enabled: true,
  running: false,
  nextRuns: ['2026-12-20T04:00:00Z'],
  lastRunAt: '2026-12-19T04:00:00Z',
  lastResult: 'skipped',
  lastMessage: 'Skipped: 2 players are online.',
  createdBy: 'admin',
}

const routes = (permissions: string[], onCreate?: (b: unknown) => void) => ({
  'GET /api/v1/status': () => json(200, { setupRequired: false }),
  'GET /api/v1/auth/session': () => json(200, admin),
  'GET /api/v1/instances/abc123': () => json(200, server(permissions)),
  'GET /api/v1/instances/abc123/schedules': () =>
    json(200, { schedules: [task], timeZone: 'Europe/Paris', canWarn: true }),
  'GET /api/v1/schedule-preview': () => json(200, { nextRuns: ['2026-12-20T06:30:00Z'], timeZone: 'Europe/Paris' }),
  'POST /api/v1/instances/abc123/schedules': async (req: Request) => {
    onCreate?.(await req.json())
    return json(201, task)
  },
})

test('shows tasks in words and adds a weekly backup', async () => {
  let created: unknown
  mockApi(routes(allPerms, (b) => (created = b)))
  renderAt('/instances/abc123/schedule')
  const item = within(await screen.findByRole('list', { name: 'Scheduled tasks' })).getByRole('listitem')
  expect(
    within(item).getByText(/Every day at 04:00 · warns 5 min before · only when nobody is online/),
  ).toBeInTheDocument()
  expect(within(item).getByText(/Skipped: 2 players are online\./)).toBeInTheDocument()
  expect(screen.getByText(/Europe\/Paris/)).toBeInTheDocument()

  const user = userEvent.setup()
  await user.click(screen.getByRole('button', { name: 'Add task' }))
  const dialog = screen.getByRole('dialog', { name: 'Add task' })
  await user.selectOptions(within(dialog).getByLabelText('What to do'), 'backup')
  expect(within(dialog).queryByLabelText('Warn players before')).toBeNull()
  await user.type(within(dialog).getByLabelText('Name'), 'Weekly backup')
  await user.selectOptions(within(dialog).getByLabelText('How often'), 'weekly')
  await user.selectOptions(within(dialog).getByLabelText('Day'), '0')
  await user.clear(within(dialog).getByLabelText('Time'))
  await user.type(within(dialog).getByLabelText('Time'), '06:30')
  await user.click(within(dialog).getByRole('button', { name: 'Save' }))
  await waitFor(() =>
    expect(created).toMatchObject({
      name: 'Weekly backup',
      action: 'backup',
      cron: '30 6 * * 0',
      warnMinutes: 0,
      enabled: true,
    }),
  )
})

test('offers only tasks the user may do by hand', async () => {
  mockApi(routes(['instance.view', 'schedule', 'backups']))
  renderAt('/instances/abc123/schedule')
  const item = within(await screen.findByRole('list', { name: 'Scheduled tasks' })).getByRole('listitem')
  // Someone else's restart: visible, but not editable.
  expect(within(item).queryByRole('button', { name: 'Edit' })).toBeNull()
  await userEvent.setup().click(screen.getByRole('button', { name: 'Add task' }))
  const options = within(screen.getByLabelText('What to do'))
    .getAllByRole('option')
    .map((o) => o.textContent)
  expect(options).toEqual(['Back up the server', 'Check for a newer version'])
})
