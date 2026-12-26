// SPDX-License-Identifier: AGPL-3.0-or-later
/// <reference types="node" />
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { readFileSync } from 'node:fs'
import { describeActivity, groupActivity } from '../lib/activity'
import type { Activity } from '../api/activity'
import { score } from '../lib/search'
import { getTheme, setTheme } from '../lib/theme'
import { admin, allPerms, host, json, mockApi, renderAt, type Handler } from '../test/helpers'

const friend = { ...admin, user: { id: 2, username: 'tom', isAdmin: false }, permissions: [] }
const server = (more: object = {}) => ({
  id: 'abc123',
  name: 'Survival',
  templateId: 'minecraft-java',
  templateName: 'Minecraft Java',
  state: 'stopped',
  autostart: false,
  restartOnCrash: true,
  crashLoop: false,
  eulaAccepted: true,
  ports: [],
  installed: {},
  installedAt: '2026-01-01T00:00:00Z',
  oomKilled: false,
  createdAt: '2026-01-01T00:00:00Z',
  permissions: allPerms,
  notices: [],
  stopWhenEmpty: 0,
  wakeOnJoin: false,
  maintenance: false,
  ...more,
})
const template = {
  id: 'minecraft-java',
  name: 'Minecraft Java',
  features: { worlds: true, players: true, stopWhenEmpty: true, wakeOnJoin: true, countdown: true },
  settings: [
    { key: 'motd', label: 'Message', type: 'string', group: 'General', default: '' },
    { key: 'pvp', label: 'Players can fight', type: 'bool', group: 'General', default: true, advanced: true },
  ],
  configFiles: [{ path: 'server.properties', format: 'properties', managedKeys: [] }],
  ports: [],
  hasVersions: false,
}
const entry = (id: number, action: string, more: object = {}): Activity => ({
  id,
  time: new Date(Date.now() - id * 310_000).toISOString(),
  username: 'tom',
  action,
  instanceId: 'abc123',
  instance: 'ARK',
  details: {},
  ...more,
})

const base = (
  session: object,
  inst: object,
  off: { on: boolean; by?: string } = { on: false },
): Record<string, Handler> => ({
  'GET /api/v1/status': () => json(200, { setupRequired: false }),
  'GET /api/v1/auth/session': () => json(200, session),
  'GET /api/v1/host': () => json(200, host),
  'GET /api/v1/templates': () => json(200, { templates: [template] }),
  'GET /api/v1/instances': () => json(200, { instances: [inst] }),
  'GET /api/v1/instances/abc123': () => json(200, inst),
  'GET /api/v1/instances/abc123/settings': () =>
    json(200, { values: { motd: 'Hi', pvp: true }, fileErrors: {}, restartRequired: false, updateRequired: false }),
  'GET /api/v1/activity': () => json(200, { entries: [] }),
  'GET /api/v1/system/maintenance': () => json(200, off),
  'GET /api/v1/search/files': () => json(200, { files: [] }),
})

afterEach(() => setTheme('system'))

test('the feed says who did what, and repeats once', () => {
  expect(describeActivity(entry(1, 'instance.restart'))).toEqual({ who: 'tom', text: 'restarted ARK' })
  expect(describeActivity(entry(1, 'instance.crashed', { username: '' }))).toEqual({ who: '', text: 'ARK crashed' })
  const g = groupActivity([
    entry(1, 'file.write', { details: { path: 'a.txt' } }),
    entry(2, 'file.write', { details: { path: 'a.txt' } }),
    entry(3, 'file.write', { details: { path: 'b.txt' } }),
  ])
  expect(g.map((x) => x.count)).toEqual([2, 1])
})

test('every action of the feed has its own words', () => {
  const go = readFileSync('../internal/controller/api/activity.go', 'utf8')
  const actions = [...go.matchAll(/^\t"([a-z_.]+)":\s+\{/gm)].map((m) => m[1]!)
  expect(actions.length).toBeGreaterThan(30)
  for (const a of actions) expect(describeActivity(entry(1, a)).text, a).not.toContain('did something')
})

test('the dashboard shows the activity', async () => {
  mockApi({
    ...base(friend, server()),
    'GET /api/v1/activity': () => json(200, { entries: [entry(1, 'instance.restart')] }),
  })
  renderAt('/')
  const line = await screen.findByRole('link', { name: 'tom restarted ARK' })
  expect(line).toHaveAttribute('href', '/instances/abc123')
  expect(screen.getByText('5 minutes ago')).toBeInTheDocument()
})

test('maintenance keeps a friend from starting, not an admin', async () => {
  mockApi(base(friend, server({ maintenance: true })))
  renderAt('/instances/abc123')
  expect(await screen.findByText(/you can't start it right now/)).toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Start' })).toBeDisabled()
  expect(screen.queryByRole('switch', { name: 'Maintenance mode' })).toBeNull()
})

test('an admin switches maintenance for a server and the panel', async () => {
  let body: unknown
  mockApi({
    ...base(admin, server(), { on: true, by: 'admin' }),
    'PUT /api/v1/instances/abc123/maintenance': async (r) => {
      body = await r.json()
      return json(200, server({ maintenance: true }))
    },
    'PUT /api/v1/system/maintenance': () => json(200, { on: false }),
  })
  renderAt('/instances/abc123')
  const sw = await screen.findByRole('switch', { name: 'Maintenance mode' })
  await waitFor(() => expect(screen.getByRole('button', { name: 'Start' })).toBeEnabled())
  await userEvent.click(sw)
  await waitFor(() => expect(body).toEqual({ on: true }))
  await userEvent.click(await screen.findByRole('button', { name: 'Turn off' }))
  await waitFor(() => expect(screen.queryByText('Maintenance mode is on.')).toBeNull())
})

test('a friend sees the panel banner without the switch', async () => {
  mockApi(base(friend, server(), { on: true, by: 'admin' }))
  renderAt('/')
  expect(await screen.findByText(/admin is working on the servers/)).toBeInTheDocument()
  expect(screen.queryByRole('button', { name: 'Turn off' })).toBeNull()
})

test('quick search ranks and needs every word', () => {
  expect(score('set surv', 'Settings', 'Survival')).toBeGreaterThan(0)
  expect(score('set creative', 'Settings', 'Survival')).toBe(0)
  expect(score('net', 'Network')).toBeGreaterThan(score('net', 'Internet address'))
})

test('Ctrl+K jumps to a setting, even an advanced one', async () => {
  mockApi(base(admin, server()))
  const router = renderAt('/')
  await screen.findByRole('heading', { name: 'Home' })
  await userEvent.keyboard('{Control>}k{/Control}')
  await userEvent.type(await screen.findByRole('combobox'), 'fight')
  expect(await screen.findByRole('option', { name: /Players can fight/ })).toHaveAttribute('aria-selected', 'true')
  await userEvent.keyboard('{Enter}')
  await waitFor(() => expect(router.state.location.search).toEqual({ find: 'pvp' }))
  expect(screen.queryByRole('dialog', { name: 'Quick search' })).toBeNull()
  await waitFor(() => expect(screen.getByRole('switch', { name: 'Players can fight' })).toHaveFocus())
  expect(screen.getByRole('switch', { name: 'Players can fight' }).closest('details')).toHaveAttribute('open')
})

test('quick search finds files and opens them', async () => {
  const calls = mockApi({
    ...base(admin, server()),
    'GET /api/v1/search/files': () =>
      json(200, { files: [{ instanceId: 'abc123', instance: 'Survival', path: 'config/paper.yml', isDir: false }] }),
  })
  const router = renderAt('/')
  await userEvent.click((await screen.findAllByRole('button', { name: 'Quick search' }))[0]!)
  await userEvent.type(screen.getByRole('combobox'), 'paper')
  await userEvent.click(await screen.findByRole('option', { name: /config\/paper\.yml/ }))
  await waitFor(() => expect(router.state.location.search).toEqual({ path: 'config', edit: 'config/paper.yml' }))
  // Asked once, after typing stopped.
  expect(calls.filter((c) => c.url.includes('/search/files'))).toHaveLength(1)
})

test('quick search offers a friend only what they may open', async () => {
  mockApi(base(friend, server({ permissions: ['instance.view'] })))
  renderAt('/')
  await screen.findByRole('heading', { name: 'Home' })
  await userEvent.keyboard('{Control>}k{/Control}')
  const box = await screen.findByRole('combobox')
  for (const word of ['users', 'console', 'fight', 'settings']) {
    await userEvent.clear(box)
    await userEvent.type(box, word)
    expect(within(screen.getByRole('listbox')).queryAllByRole('option'), word).toHaveLength(0)
  }
  await userEvent.keyboard('{Escape}')
  expect(screen.queryByRole('combobox')).toBeNull()
})

test('the theme switch overrides the device and is remembered', async () => {
  mockApi(base(admin, server()))
  renderAt('/')
  await userEvent.click((await screen.findAllByRole('button', { name: 'Dark' }))[0]!)
  expect(document.documentElement.dataset.theme).toBe('dark')
  expect(localStorage.getItem('hearthkeep.theme')).toBe('dark')
  await userEvent.click(screen.getAllByRole('button', { name: 'Same as the device' })[0]!)
  expect(getTheme()).toBe('system')
  expect(localStorage.getItem('hearthkeep.theme')).toBeNull()
})

test('both dark colour lists are the same', () => {
  const css = readFileSync('src/index.css', 'utf8')
  const lists = [...css.matchAll(/color-scheme: dark;([^}]*)\}/g)].map((m) => m[1]!.replace(/\s+/g, ' ').trim())
  expect(lists).toHaveLength(2)
  expect(lists[0]).toBe(lists[1])
})

test('the service worker never answers for the API', () => {
  const sw = readFileSync('public/sw.js', 'utf8')
  type FetchEvent = { request: object; respondWith: () => void }
  const on: Record<string, (e: FetchEvent) => void> = {}
  const self = {
    location: { origin: 'https://p.test' },
    addEventListener: (n: string, f: (e: FetchEvent) => void) => (on[n] = f),
  }
  new Function('self', 'caches', 'fetch', sw)(self, {}, () => Promise.resolve())
  const handled = (url: string, mode: string, method = 'GET') => {
    let hit = false
    on.fetch!({ request: { url, mode, method }, respondWith: () => (hit = true) })
    return hit
  }
  expect(handled('https://p.test/instances', 'navigate')).toBe(true)
  expect(handled('https://p.test/api/v1/instances', 'cors')).toBe(false)
  expect(handled('https://p.test/api/v1/instances/a/backups/1/download', 'navigate')).toBe(false)
  expect(handled('https://p.test/assets/x.js', 'no-cors')).toBe(false)
  expect(handled('https://p.test/login', 'navigate', 'POST')).toBe(false)
})

test('the frame around the pages has the dark colours by day', () => {
  const css = readFileSync('src/index.css', 'utf8')
  expect(css).toMatch(/:root\[data-theme='dark'\],\s*\.timber \{/)
  // Every colour a class can use must be worked out again inside the frame.
  const names = [...css.matchAll(/^\s+(--color-[a-z0-9-]+): var\(--hk/gm)].map((m) => m[1]!)
  const twice = new Set(names.filter((n, i) => names.indexOf(n) !== i))
  expect([...new Set(names)].filter((n) => !twice.has(n))).toEqual([])
})
