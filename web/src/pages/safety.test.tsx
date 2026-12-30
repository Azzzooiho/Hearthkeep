// SPDX-License-Identifier: AGPL-3.0-or-later
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, test } from 'vitest'
import { admin, json, mockApi, renderAt, type Handler } from '../test/helpers'
import english from '../locales/en/safety.json'

type Obj = Record<string, unknown>
const check = (id: string, status = 'ok', code = 'asked', more: Obj = {}) => ({ id, status, code, items: [], ...more })
const fine = [
  check('panel', 'ok', 'closed', { values: { port: 8420 } }),
  check('address', 'ok', 'hidden'),
  check('ports', 'ok', 'listed', {
    values: { count: 1, private: 2, short: 0 },
    items: [
      {
        status: 'ok',
        code: 'port_server',
        values: { port: 25565, protocol: 'tcp', who: 'Survival', network: 'all', outside: 'closed' },
      },
    ],
  }),
  check('admin'),
  check('fence', 'ok', 'closed'),
  check('minecraft'),
  check('accounts'),
  check('router', 'ok', 'silent'),
  check('updates'),
]
const report = (over: Obj[] = [], done: Obj[] = []) => ({
  status: 'ok',
  unknown: 0,
  checks: fine.map((c) => over.find((o) => o.id === c.id) ?? c),
  done,
})
const gate = (more: Obj = {}) => json(200, { fence: true, panelLocal: false, firewall: 'ok', ...more })

function open(first: Obj, routes: Record<string, Handler> = {}) {
  const calls = mockApi({
    'GET /api/v1/status': () => json(200, { setupRequired: false }),
    'GET /api/v1/auth/session': () => json(200, { ...admin, twoFactorSetupRequired: false }),
    'GET /api/v1/instances': () => json(200, { instances: [] }),
    'GET /api/v1/safety': () => json(200, first),
    'GET /api/v1/safety/gate': () => gate(),
    ...routes,
  })
  renderAt('/safety')
  return calls
}

test('all good says so, in words and in the picture', async () => {
  open(report())
  expect(await screen.findByText("Nothing is open that shouldn't be")).toBeInTheDocument()
  expect(
    screen.getByRole('img', { name: /Front door: Shut to strangers. Fence: Up. House number: Not visible/ }),
  ).toBeInTheDocument()
  expect(screen.getByText('Home network and Tailscale. Not reachable from the internet.')).toBeInTheDocument()
})

test('what could not be checked is never called good', async () => {
  open(report([check('router', 'unknown', 'not_looked')]))
  expect(await screen.findByText('Nothing wrong found, but not everything could be checked')).toBeInTheDocument()
  expect(screen.getByText('One could not be checked.')).toBeInTheDocument()
  expect(screen.getByText("Couldn't check")).toBeInTheDocument()
})

test('ports are only tried from the internet when that is chosen', async () => {
  const sent: unknown[] = []
  open(report(), {
    'POST /api/v1/safety/check': async (r) => {
      sent.push(await r.json())
      return json(200, report())
    },
  })
  const button = await screen.findByRole('button', { name: 'Check everything again' })
  await userEvent.click(button)
  await userEvent.click(screen.getByRole('checkbox', { name: /try the ports from the internet/ }))
  await userEvent.click(button)
  await waitFor(() => expect(sent).toEqual([{ outside: false }, { outside: true }]))
})

test('the whitelist fix shows who gets in, and can be undone', async () => {
  let sent: unknown
  const done = [
    { id: 'x1', kind: 'whitelist', target: 'a', name: 'Survival', at: new Date().toISOString(), by: 'admin' },
  ]
  const player = (name: string, more: Obj = {}) => ({
    name,
    allowed: false,
    banned: false,
    online: false,
    operator: false,
    playSeconds: 1,
    ...more,
  })
  open(
    report([
      check('minecraft', 'warn', 'asked', {
        items: [
          {
            status: 'warn',
            code: 'mc_everyone',
            instanceId: 'a',
            values: { server: 'Survival' },
            fix: { kind: 'whitelist', target: 'a' },
          },
        ],
      }),
    ]),
    {
      'GET /api/v1/instances/a/people': () =>
        json(200, {
          players: [
            player('Mia', { allowed: true }),
            player('Tom'),
            player('Eve'),
            player('Griefer', { banned: true }),
          ],
        }),
      'POST /api/v1/safety/fix': async (r) => {
        sent = await r.json()
        return json(200, report([], done))
      },
      'POST /api/v1/safety/undo/x1': () => json(200, report()),
    },
  )
  await userEvent.click(await screen.findByRole('button', { name: 'Turn on the whitelist' }))
  const dialog = screen.getByRole('dialog')
  expect(await within(dialog).findByText('One person is on it already: Mia.')).toBeInTheDocument()
  expect(within(dialog).queryByText('Griefer')).not.toBeInTheDocument()
  await userEvent.click(within(dialog).getByRole('checkbox', { name: 'Eve' }))
  await userEvent.click(within(dialog).getByRole('button', { name: 'Turn on the whitelist' }))
  await waitFor(() => expect(sent).toEqual({ kind: 'whitelist', target: 'a', people: ['Tom'] }))
  await userEvent.click(await screen.findByRole('button', { name: 'Undo: Turned on the whitelist of Survival' }))
  await waitFor(() => expect(screen.queryByText('What you fixed here')).not.toBeInTheDocument())
})

test('locking the panel is tried first and has to be confirmed', async () => {
  let state: Obj = {}
  open(report([check('panel', 'warn', 'open', { fix: { kind: 'panel' } })]), {
    'GET /api/v1/safety/gate': () => gate(state),
    'POST /api/v1/safety/gate/close-panel': () =>
      gate((state = { trialUntil: new Date(0).toISOString(), trialSeconds: 60 })),
    'POST /api/v1/safety/gate/confirm': () => gate((state = { panelLocal: true })),
  })
  await userEvent.click(await screen.findByRole('button', { name: 'Lock the front door' }))
  expect(screen.getByText(/You can't lock yourself out/)).toBeInTheDocument()
  await userEvent.click(screen.getByRole('button', { name: 'Close it for one minute' }))
  // Counted by the server's clock: this one is wrong.
  expect(await screen.findByText(/Opens again by itself in (60|59|58) seconds/)).toBeInTheDocument()
  await userEvent.click(screen.getByRole('button', { name: 'Keep it locked' }))
  expect(await screen.findByText('sudo hearthkeep open-panel')).toBeInTheDocument()
})

test('a trial nobody confirmed says that nothing changed', async () => {
  let state: Obj = { trialUntil: new Date().toISOString(), trialSeconds: 5 }
  open(report([check('panel', 'warn', 'open', { fix: { kind: 'panel' } })]), {
    'GET /api/v1/safety/gate': () => gate(state),
    'POST /api/v1/safety/gate/confirm': () => json(409, { status: 409, detail: 'Too late.' }),
  })
  await userEvent.click(await screen.findByRole('button', { name: 'Keep it locked' }))
  expect(await screen.findByText('Too late.')).toBeInTheDocument()
  await new Promise((r) => setTimeout(r, 600))
  state = {}
  expect(await screen.findByText(/Nobody confirmed/, {}, { timeout: 7000 })).toBeInTheDocument()
}, 12_000)

// Every code the server can send must have words (internal/controller/safety).
test('every answer has words', () => {
  const judge = Object.values(
    import.meta.glob<string>('../../../internal/controller/safety/judge.go', {
      eager: true,
      query: '?raw',
      import: 'default',
    }),
  )[0]
  const words = new Set(Object.keys(english).map((k) => k.replace(/_(one|other)$/, '')))
  const items = [
    ...(judge ?? '').matchAll(
      /(?:Code: |it\.Code(?:, it\.Values\["who"\])? = |sftp\.Code(?:, sftp\.Fix)? = |add\(|some\(\w+, )"(\w+)"/g,
    ),
  ].map((m) => m[1] ?? '')
  expect(items.length).toBeGreaterThan(35)
  const plain = ['listed', 'asked', 'nobody', 'closed', 'silent']
  expect(items.filter((c) => !words.has(`item_${c}`) && !plain.includes(c) && !c.endsWith('_'))).toEqual([])
  for (const id of ['admin', 'minecraft', 'accounts', 'updates', 'ports'])
    for (const s of ['ok', 'warn', 'bad', 'unknown']) expect(words).toContain(`answer_${id}_${s}`)
})
