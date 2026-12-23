// SPDX-License-Identifier: AGPL-3.0-or-later
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { admin, host, json, mockApi, renderAt } from './test/helpers'

test('fresh install goes to the setup wizard and creates the admin', async () => {
  let setupBody: unknown
  let setupDone = false
  mockApi({
    'GET /api/v1/status': () => json(200, { setupRequired: !setupDone }),
    'GET /api/v1/tour': () =>
      json(200, {
        open: true,
        steps: [
          { id: 'account', state: 'done' },
          { id: 'machine', state: 'todo' },
        ],
      }),
    'POST /api/v1/setup': async (req) => {
      setupBody = await req.json()
      setupDone = true
      return json(200, admin)
    },
    'GET /api/v1/host': () => json(200, host),
  })
  renderAt('/')
  expect(await screen.findByText('Welcome to Hearthkeep')).toBeInTheDocument()

  const user = userEvent.setup()
  await user.type(screen.getByLabelText('Setup token'), 'ABCDE-FGHIJ-KLMNO-PQRST')
  await user.click(screen.getByRole('button', { name: /continue/i }))

  await user.clear(screen.getByLabelText('Username'))
  await user.type(screen.getByLabelText('Username'), 'admin')
  await user.type(screen.getByLabelText('Password'), 'a-long-password')
  await user.type(screen.getByLabelText('Confirm password'), 'a-long-password')
  await user.click(screen.getByRole('button', { name: /create admin account/i }))

  expect(setupBody).toEqual({ token: 'ABCDE-FGHIJ-KLMNO-PQRST', username: 'admin', password: 'a-long-password' })
  expect(await screen.findByRole('heading', { name: 'From here to a friend joining' })).toBeInTheDocument()
  expect(await screen.findByText('Running in a Proxmox LXC container')).toBeInTheDocument()
})

test('signed-out users are sent to login, and a bad password shows an error', async () => {
  const calls = mockApi({
    'GET /api/v1/status': () => json(200, { setupRequired: false }),
    'GET /api/v1/auth/session': () => json(401, { title: 'Unauthorized', status: 401, detail: 'sign in required' }),
    'POST /api/v1/auth/login': () =>
      json(401, { title: 'Unauthorized', status: 401, detail: 'invalid username or password' }),
  })
  renderAt('/host')
  expect(await screen.findByRole('heading', { name: 'Sign in' })).toBeInTheDocument()
  const user = userEvent.setup()
  await user.type(screen.getByLabelText('Username'), 'admin')
  await user.type(screen.getByLabelText('Password'), 'wrong-password')
  await user.click(screen.getByRole('button', { name: /sign in/i }))
  expect(await screen.findByText('invalid username or password')).toBeInTheDocument()
  const login = calls.find((c) => c.method === 'POST')
  expect(login?.headers.get('X-CSRF-Token')).toBeNull()
})

test('mutating requests carry the CSRF token after sign-in', async () => {
  const calls = mockApi({
    'GET /api/v1/status': () => json(200, { setupRequired: false }),
    'GET /api/v1/auth/session': () => json(200, admin),
    'GET /api/v1/host': () => json(200, host),
    'POST /api/v1/auth/logout': () => new Response(null, { status: 204 }),
  })
  renderAt('/')
  expect(await screen.findByRole('heading', { name: 'Home' })).toBeInTheDocument()
  const user = userEvent.setup()
  const signOut = screen.getAllByRole('button', { name: /sign out/i })[0]!
  await user.click(signOut)
  const logout = calls.find((c) => c.method === 'POST' && c.url.endsWith('/auth/logout'))
  expect(logout?.headers.get('X-CSRF-Token')).toBe('csrf-1')
})
