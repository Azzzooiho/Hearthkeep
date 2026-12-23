// SPDX-License-Identifier: AGPL-3.0-or-later
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { TourStep } from '../api/tour'
import { admin, allPerms, host, json, mockApi, renderAt, type Handler } from '../test/helpers'

const server = (over: Record<string, unknown> = {}) => ({
  id: 'moss',
  name: 'Moss',
  templateId: 'minecraft-java',
  templateName: 'Minecraft: Java Edition',
  state: 'stopped',
  ports: [{ name: 'game', port: 25565, protocol: 'tcp', public: true }],
  installed: {},
  permissions: allPerms,
  notices: [],
  ...over,
})
const ids: TourStep['id'][] = ['account', 'machine', 'server', 'play', 'connect', 'invite']
const steps = (done: number, over: Partial<Record<TourStep['id'], Partial<TourStep>>> = {}) =>
  ids.map((id, i) => ({ id, state: i < done ? 'done' : 'todo', ...over[id] }))

function panel(tour: Record<string, unknown>, more: Record<string, Handler> = {}) {
  const sent: Record<string, unknown>[] = []
  let now = tour
  const calls = mockApi({
    'GET /api/v1/status': () => json(200, { setupRequired: false }),
    'GET /api/v1/auth/session': () => json(200, admin),
    'GET /api/v1/host': () => json(200, host),
    'GET /api/v1/instances': () => json(200, { instances: [server()] }),
    'GET /api/v1/instances/moss': () => json(200, server()),
    'GET /api/v1/instances/moss/network': () =>
      json(200, {
        ports: [],
        addresses: [{ place: 'home', address: '192.168.1.50' }],
        forwarding: {},
        outsideTest: '',
      }),
    'GET /api/v1/tour': () => json(200, now),
    'PUT /api/v1/tour': async (req) => {
      const body = (await req.json()) as Record<string, unknown>
      sent.push(body)
      if (typeof body.open === 'boolean') now = { ...now, open: body.open }
      const skipped = body.skipped as string[] | undefined
      if (skipped)
        now = {
          ...now,
          steps: (now.steps as TourStep[]).map((s) =>
            s.state === 'done' ? s : { ...s, state: skipped.includes(s.id) ? 'skipped' : 'todo' },
          ),
        }
      return json(200, now)
    },
    ...more,
  })
  return { sent, calls }
}

test('the tour opens at the next step and moves on when one is skipped', async () => {
  const { sent } = panel({ open: true, server: 'moss', steps: steps(3) })
  const user = userEvent.setup()
  renderAt('/welcome')
  expect(await screen.findByText('3 of 6 steps done')).toBeInTheDocument()
  const play = screen.getByRole('button', { name: /4\. Start it and join from home/ })
  expect(play).toHaveAttribute('aria-expanded', 'true')
  expect(play).toHaveTextContent('To do') // in words, not only an icon
  expect(await screen.findByText('192.168.1.50')).toBeInTheDocument()

  await user.click(screen.getByRole('button', { name: 'Skip this step' }))
  expect(sent).toEqual([{ skipped: ['play'] }])
  await waitFor(() =>
    expect(screen.getByRole('button', { name: /5\. Let friends connect/ })).toHaveAttribute('aria-expanded', 'true'),
  )
  await user.click(screen.getByRole('button', { name: /4\. Start it/ }))
  await user.click(screen.getByRole('button', { name: 'Do this step after all' }))
  expect(sent[1]).toEqual({ skipped: [] })
})

test('the link step says when friends cannot open the link yet', async () => {
  panel(
    { open: true, server: 'moss', steps: steps(5, { invite: { problem: 'site' } }) },
    {
      'GET /api/v1/instances/moss/join': () =>
        json(200, {
          name: 'Moss',
          guides: [],
          place: 'internet',
          places: [],
          token: 'tok',
          hasAllowlist: true,
          allowlistOn: false,
        }),
    },
  )
  renderAt('/welcome')
  expect(await screen.findByText(/\/join\/tok$/)).toBeInTheDocument()
  expect(screen.getByText('This link only opens at home for now')).toBeInTheDocument()
  expect(screen.getByRole('link', { name: 'Set up the public join page' })).toHaveAttribute('href', '/network')
})

test('steps about a server wait until there is one', async () => {
  panel({ open: true, steps: steps(2) }, { 'GET /api/v1/instances': () => json(200, { instances: [] }) })
  const user = userEvent.setup()
  renderAt('/welcome')
  expect(await screen.findByRole('link', { name: 'Create a server' })).toHaveAttribute('href', '/instances/new')
  await user.click(screen.getByRole('button', { name: /5\. Let friends connect/ }))
  expect(screen.getByText(/Create a server first/)).toBeInTheDocument()
})

test('the home page offers the tour until it is hidden', async () => {
  const { sent } = panel({ open: true, server: 'moss', steps: steps(3) })
  const user = userEvent.setup()
  renderAt('/')
  expect(await screen.findByText('3 of 6 done. Next: Start it and join from home')).toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Hide' }))
  await waitFor(() => expect(screen.queryByText('First steps')).not.toBeInTheDocument())
  expect(sent).toEqual([{ open: false }])
})

test('other pages have a way back, and nobody is bothered after the tour', async () => {
  panel({ open: true, server: 'moss', steps: steps(3) })
  renderAt('/instances')
  expect(await screen.findByRole('link', { name: 'Back to the first steps (3 of 6 done)' })).toHaveAttribute(
    'href',
    '/welcome',
  )
})

test('someone who had an account before sees nothing, and can replay it', async () => {
  const { sent } = panel({ open: false, steps: [] })
  const user = userEvent.setup()
  renderAt('/account')
  const replay = await screen.findByRole('button', { name: 'Take the tour again' })
  expect(screen.queryByText(/Back to the first steps/)).not.toBeInTheDocument()
  await user.click(replay)
  expect(sent).toEqual([{ replay: true }])
})

test('a friend sees only what they may do', async () => {
  panel(
    { open: true, steps: [] },
    {
      'GET /api/v1/auth/session': () =>
        json(200, { ...admin, user: { id: 2, username: 'mara', isAdmin: false }, permissions: [] }),
      'GET /api/v1/instances': () => json(200, { instances: [server({ permissions: ['instance.view', 'power'] })] }),
    },
  )
  renderAt('/welcome')
  const can = (await screen.findByRole('heading', { name: 'What you can do' })).closest('section')!
  expect(within(can).getByText('Start and stop servers')).toBeInTheDocument()
  expect(within(can).queryByText(/settings/)).not.toBeInTheDocument()
  expect(screen.getByRole('link', { name: 'How to join, step by step' })).toHaveAttribute(
    'href',
    '/instances/moss/join',
  )
})
