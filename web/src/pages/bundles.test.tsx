// SPDX-License-Identifier: AGPL-3.0-or-later
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, test } from 'vitest'
import { admin, allPerms, host, json, mockApi, renderAt } from '../test/helpers'

const B = '/api/v1/instances/abc123'
const plugin = (name: string, over = {}) => ({
  project: name.toLowerCase(),
  name,
  help: `${name} helps.`,
  state: 'ready',
  version: '1.0',
  fromBundle: false,
  data: [],
  ...over,
})

test('a bundle is installed in part and removed with its data', async () => {
  const user = userEvent.setup()
  let plugins = [
    plugin('GSit'),
    plugin('AxGraves', { similarTo: 'AngelChest' }),
    plugin('HeadDB', { state: 'not_ready', version: undefined }),
    plugin('Mine', { state: 'installed' }),
  ]
  const calls = mockApi({
    'GET /api/v1/status': () => json(200, { setupRequired: false }),
    'GET /api/v1/auth/session': () => json(200, admin),
    'GET /api/v1/host': () => json(200, host),
    'GET /api/v1/templates': () => json(200, { templates: [] }),
    [`GET ${B}`]: () =>
      json(200, {
        id: 'abc123',
        name: 'Survival',
        templateId: 'minecraft-java',
        templateName: 'Minecraft: Java Edition',
        state: 'stopped',
        installedAt: '2026-12-01T09:00:00Z',
        ports: [],
        installed: {},
        permissions: allPerms,
      }),
    [`GET ${B}/mods`]: () => json(200, { available: true, label: 'Plugins', dir: 'plugins', sources: [], mods: [] }),
    [`GET ${B}/mods/updates`]: () => json(200, { updates: [], errors: {}, checkedAt: '2026-12-22T09:00:00Z' }),
    [`GET ${B}/bundles`]: () =>
      json(200, {
        bundles: [
          {
            id: 'cosy-extras',
            title: 'Cosy extras',
            summary: 'Small.',
            installed: plugins.some((p) => p.fromBundle),
            plugins,
          },
        ],
      }),
    [`POST ${B}/bundles/cosy-extras`]: () => {
      plugins = [plugin('GSit', { state: 'installed', fromBundle: true, data: ['GSit'] }), ...plugins.slice(1)]
      return json(200, { names: ['GSit'] })
    },
    [`DELETE ${B}/bundles/cosy-extras`]: () => json(200, { names: ['GSit'] }),
  })
  renderAt('/instances/abc123/mods')

  await user.click(await screen.findByRole('button', { name: 'Choose plugins from Cosy extras' }))
  let dialog = screen.getByRole('dialog')
  expect(within(dialog).getByRole('checkbox', { name: /GSit/ })).toBeChecked()
  // A plugin that does the same job is there already: not chosen for you.
  expect(within(dialog).getByRole('checkbox', { name: /AxGraves/ })).not.toBeChecked()
  expect(within(dialog).getByText(/You already have AngelChest/)).toBeInTheDocument()
  expect(within(dialog).getByRole('checkbox', { name: /HeadDB/ })).toBeDisabled()
  await user.click(within(dialog).getByRole('button', { name: 'Install 1 plugin' }))
  expect(await screen.findByText(/Added GSit/)).toBeInTheDocument()
  expect(await calls.find((c) => c.method === 'POST')!.json()).toEqual({ projects: ['gsit'] })

  await user.click(await screen.findByRole('button', { name: 'Remove Cosy extras' }))
  dialog = screen.getByRole('dialog')
  expect(within(dialog).getByText(/so they stay: Mine/)).toBeInTheDocument()
  await user.click(within(dialog).getByRole('switch', { name: 'Also delete what the plugins saved' }))
  expect(within(dialog).getByText(/cannot be undone/)).toBeInTheDocument()
  await user.click(within(dialog).getByRole('button', { name: 'Remove plugins and data' }))
  await waitFor(() => expect(calls.some((c) => c.method === 'DELETE' && c.url.endsWith('deleteData=true'))).toBe(true))
})
