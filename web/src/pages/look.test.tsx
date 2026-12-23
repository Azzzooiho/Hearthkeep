// SPDX-License-Identifier: AGPL-3.0-or-later
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, test } from 'vitest'
import { admin, allPerms, host, json, look, mockApi, renderAt } from '../test/helpers'

const B = '/api/v1/instances/abc123'
const server = (permissions: string[]) => ({
  id: 'abc123',
  name: 'Survival',
  templateId: 'minecraft-java',
  templateName: 'Minecraft: Java Edition',
  state: 'stopped',
  ports: [],
  installed: {},
  notices: [],
  permissions,
})
const routes = (permissions: string[]) => ({
  'GET /api/v1/status': () => json(200, { setupRequired: false }),
  'GET /api/v1/auth/session': () => json(200, admin),
  'GET /api/v1/host': () => json(200, host),
  'GET /api/v1/templates': () => json(200, { templates: [] }),
  [`GET ${B}`]: () => json(200, server(permissions)),
  [`GET ${B}/network`]: () => json(200, { addresses: [], ports: [] }),
  [`GET ${B}/activity`]: () => json(200, { entries: [] }),
  [`GET ${B}/look/server-list`]: () => json(200, { icon: true, message: true, hasIcon: false, current: 'Old text' }),
})

test('the look is changed, with the tagline in the server list', async () => {
  const user = userEvent.setup()
  const calls = mockApi({
    ...routes(allPerms),
    [`PUT ${B}/look`]: () => json(200, { ...look, tagline: 'Friday nights', banner: 'snow', icon: 'castle' }),
  })
  renderAt('/instances/abc123')
  expect((await screen.findAllByText('A world to build in together')).length).toBeGreaterThan(0)
  await user.click(await screen.findByRole('button', { name: 'Change look' }))
  const dialog = screen.getByRole('dialog')
  await user.type(within(dialog).getByLabelText('Tagline'), 'Friday nights')
  await user.click(within(dialog).getByRole('button', { name: 'Snowy cabin' }))
  await user.click(within(dialog).getByRole('button', { name: 'Castle' }))
  expect(within(dialog).getByRole('button', { name: 'Castle' })).toHaveAttribute('aria-pressed', 'true')
  expect(await within(dialog).findByText(/Replaces "Old text"/)).toBeInTheDocument()
  await user.click(within(dialog).getByRole('switch', { name: 'Use the tagline there too' }))
  await user.click(within(dialog).getByRole('button', { name: 'Save look' }))
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  expect(await calls.find((c) => c.method === 'PUT')!.json()).toEqual({
    tagline: 'Friday nights',
    accent: '#3f7d2c',
    banner: 'snow',
    icon: 'castle',
    listMessage: 'Friday nights',
  })
})

test('a friend without the settings permission sees the look but cannot change it', async () => {
  mockApi(routes(['view']))
  renderAt('/instances/abc123')
  expect(await screen.findByText('A world to build in together')).toBeInTheDocument()
  expect(screen.queryByRole('button', { name: 'Change look' })).toBeNull()
})
