// SPDX-License-Identifier: AGPL-3.0-or-later
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, test } from 'vitest'
import { admin, allPerms, host, json, mockApi, renderAt, type Handler } from '../test/helpers'

const B = '/api/v1/instances/abc123'
const template = {
  id: 'minecraft-java',
  name: 'Minecraft: Java Edition',
  summary: '',
  description: '',
  category: 'Games',
  icon: 'server',
  source: 'built-in',
  requirements: { minMemoryMiB: 512, recommendedMemoryMiB: 1024 },
  console: { input: 'stdin' },
  features: { gamerules: true },
  ports: [],
  configFiles: [],
  settings: [],
}
const instance = {
  id: 'abc123',
  name: 'Survival',
  templateId: 'minecraft-java',
  templateName: 'Minecraft: Java Edition',
  state: 'running',
  installedAt: '2026-12-01T09:00:00Z',
  autostart: false,
  eulaAccepted: true,
  ports: [],
  installed: { version: '26.4.1', flavor: 'paper' },
  oomKilled: false,
  createdAt: '2026-12-01T09:00:00Z',
  permissions: allPerms,
}
const crops = (over = {}) => ({
  supported: true,
  tooOld: false,
  since: '1.21.5',
  enabled: false,
  restart: false,
  maxHours: 24,
  percent: 100,
  off: [],
  kinds: ['wheat', 'cactus', 'cocoa'],
  ...over,
})
const routes = (over: Record<string, Handler>): Record<string, Handler> => ({
  'GET /api/v1/status': () => json(200, { setupRequired: false }),
  'GET /api/v1/auth/session': () => json(200, admin),
  'GET /api/v1/host': () => json(200, host),
  'GET /api/v1/templates': () => json(200, { templates: [template] }),
  [`GET ${B}`]: () => json(200, instance),
  [`GET ${B}/gamerules`]: () => json(200, { world: 'world', sets: [] }),
  ...over,
})

test('crops are turned on after a question, and set up', async () => {
  const user = userEvent.setup()
  const sent: Record<string, unknown>[] = []
  mockApi(
    routes({
      [`GET ${B}/crops`]: () => json(200, crops()),
      [`PUT ${B}/crops`]: async (req) => {
        const body = (await req.json()) as Record<string, unknown>
        sent.push(body)
        return json(200, crops({ ...body, restart: true }))
      },
    }),
  )
  renderAt('/instances/abc123/gamerules')
  await user.click(await screen.findByRole('switch', { name: 'Let fields catch up' }))
  expect(sent).toHaveLength(0)
  await user.click(screen.getByRole('button', { name: 'Add the plugin' }))
  expect(await screen.findByText(/after the next restart of the server/)).toBeVisible()
  expect(sent[0]).toEqual({ enabled: true, maxHours: 24, percent: 100, off: [] })

  const hours = screen.getByLabelText('Longest time to catch up, in hours')
  await user.clear(hours)
  await user.type(hours, '200')
  expect(screen.getByText('Choose 1 to 168 hours.')).toBeVisible()
  expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled()
  await user.clear(hours)
  await user.type(hours, '48')
  await user.click(screen.getByRole('checkbox', { name: 'Cactus' }))
  await user.click(screen.getByRole('button', { name: 'Save' }))
  await waitFor(() => expect(sent[1]).toEqual({ enabled: true, maxHours: 48, percent: 100, off: ['cactus'] }))
})

test('a server that cannot do it says why', async () => {
  mockApi(routes({ [`GET ${B}/crops`]: () => json(200, crops({ supported: false, tooOld: true })) }))
  renderAt('/instances/abc123/gamerules')
  expect(await screen.findByText('This needs Minecraft 1.21.5 or newer.')).toBeVisible()
  expect(screen.queryByRole('switch', { name: 'Let fields catch up' })).toBeNull()
})
