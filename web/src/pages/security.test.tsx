// SPDX-License-Identifier: AGPL-3.0-or-later
import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { admin, json, mockApi, renderAt } from '../test/helpers'

const status = { 'GET /api/v1/status': () => json(200, { setupRequired: false }) }

test('sign-in asks for the two-step code when the account needs one', async () => {
  const bodies: Record<string, unknown>[] = []
  mockApi({
    ...status,
    'GET /api/v1/auth/session': () => json(401, { title: 'Unauthorized', status: 401 }),
    'POST /api/v1/auth/login': async (req) => {
      const b = (await req.json()) as Record<string, unknown>
      bodies.push(b)
      if (!b.code) {
        return json(401, {
          title: 'Two-step code required',
          status: 401,
          detail: 'enter the code from your authenticator app',
          errors: [{ location: 'body.code', message: 'required' }],
        })
      }
      return json(200, { ...admin, user: { ...admin.user, twoFactor: true }, twoFactorSetupRequired: false })
    },
    'GET /api/v1/instances': () => json(200, { instances: [] }),
    'GET /api/v1/host': () => json(200, { host: {}, docker: {}, warnings: [] }),
  })
  renderAt('/login')
  const user = userEvent.setup()
  await user.type(await screen.findByLabelText('Username'), 'admin')
  await user.type(screen.getByLabelText('Password'), 'a-long-password')
  await user.click(screen.getByRole('button', { name: 'Sign in' }))
  const code = await screen.findByLabelText('Two-step code')
  // Asking for the code is not shown as an error.
  expect(screen.queryByRole('alert')).toBeNull()
  await user.type(code, '123456')
  await user.click(screen.getByRole('button', { name: 'Sign in' }))
  await vi.waitFor(() => expect(bodies).toHaveLength(2))
  expect(bodies[1]).toEqual({ username: 'admin', password: 'a-long-password', code: '123456' })
})

test('turning on two-step login shows the QR code and then the recovery codes', async () => {
  let enabled = false
  mockApi({
    ...status,
    'GET /api/v1/auth/session': () => json(200, { ...admin, twoFactorSetupRequired: false }),
    'GET /api/v1/auth/two-factor': () => json(200, { enabled, required: false, recoveryCodesLeft: enabled ? 10 : 0 }),
    'POST /api/v1/auth/two-factor/setup': () =>
      json(200, { secret: 'ABCD EFGH', uri: 'otpauth://totp/x', qrCode: 'data:image/png;base64,AAAA' }),
    'POST /api/v1/auth/two-factor/enable': async (req) => {
      expect(await req.json()).toEqual({ code: '654321' })
      enabled = true
      return json(200, { recoveryCodes: ['aaaaa-bbbbb', 'ccccc-ddddd'] })
    },
  })
  renderAt('/account')
  const user = userEvent.setup()
  await user.click(await screen.findByRole('button', { name: 'Turn on' }))
  let dialog = await screen.findByRole('dialog')
  await user.type(within(dialog).getByLabelText('Password'), 'a-long-password')
  await user.click(within(dialog).getByRole('button', { name: 'Continue' }))
  dialog = await screen.findByRole('dialog', { name: 'Scan with your authenticator app' })
  expect(within(dialog).getByRole('img', { name: /QR code/ })).toHaveAttribute('src', 'data:image/png;base64,AAAA')
  await user.type(within(dialog).getByLabelText('Code from the app'), '654321')
  await user.click(within(dialog).getByRole('button', { name: 'Turn on' }))
  dialog = await screen.findByRole('dialog', { name: 'Save your recovery codes' })
  expect(within(dialog).getByText('aaaaa-bbbbb')).toBeVisible()
  await user.click(within(dialog).getByRole('button', { name: 'I saved them' }))
  expect(await screen.findByText('10 of 10 recovery codes left.')).toBeVisible()
})

test('a required but missing two-step login keeps the user on the account page', async () => {
  mockApi({
    ...status,
    'GET /api/v1/auth/session': () =>
      json(200, { ...admin, user: { ...admin.user, isAdmin: false }, twoFactorSetupRequired: true }),
    'GET /api/v1/auth/two-factor': () => json(200, { enabled: false, required: true, recoveryCodesLeft: 0 }),
  })
  const router = renderAt('/instances')
  expect(await screen.findByText('Turn on two-step login to continue')).toBeVisible()
  expect(router.state.location.pathname).toBe('/account')
})

test('the Security page sets the policy and filters the activity log', async () => {
  let policy = 'off'
  const queries: string[] = []
  mockApi({
    ...status,
    'GET /api/v1/auth/session': () => json(200, { ...admin, user: { ...admin.user, twoFactor: true } }),
    'GET /api/v1/security': () => json(200, { requireTwoFactor: policy }),
    'PUT /api/v1/security': async (req) => {
      policy = ((await req.json()) as { requireTwoFactor: string }).requireTwoFactor
      return json(200, { requireTwoFactor: policy })
    },
    'GET /api/v1/audit': (req) => {
      queries.push(new URL(req.url).search)
      return json(200, {
        entries: [
          {
            id: 2,
            time: '2026-12-20T10:00:00Z',
            username: 'bob',
            ip: '10.0.0.9',
            action: 'auth.login_failed',
            target: '',
            details: {},
          },
          {
            id: 1,
            time: '2026-12-20T09:00:00Z',
            username: 'admin',
            ip: '10.0.0.2',
            action: 'auth.login',
            target: '',
            details: {},
          },
        ],
      })
    },
  })
  renderAt('/security')
  const user = userEvent.setup()
  expect(await screen.findByText('bob · Failed sign-in')).toBeVisible()
  await user.selectOptions(await screen.findByLabelText('Who must use it'), 'everyone')
  await vi.waitFor(() => expect(policy).toBe('everyone'))
  await user.selectOptions(screen.getByLabelText('Show'), 'auth.')
  await user.type(screen.getByLabelText('Username'), 'bob')
  await user.click(screen.getByRole('button', { name: 'Filter' }))
  await vi.waitFor(() => expect(queries.at(-1)).toContain('username=bob'))
  expect(queries.at(-1)).toContain('action=auth.')
})

test('admins see a banner when a newer release exists, and can hide it', async () => {
  mockApi({
    ...status,
    'GET /api/v1/auth/session': () => json(200, { ...admin, twoFactorSetupRequired: false }),
    'GET /api/v1/instances': () => json(200, { instances: [] }),
    'GET /api/v1/host': () => json(200, { host: {}, docker: {}, warnings: [] }),
    'GET /api/v1/system/update': () =>
      json(200, {
        current: '1.0.0',
        enabled: true,
        latest: '1.1.0',
        available: true,
        url: 'https://github.com/Azzzooiho/hearthkeep/releases/tag/v1.1.0',
      }),
  })
  localStorage.clear()
  renderAt('/')
  const user = userEvent.setup()
  const banner = await screen.findByText('Hearthkeep 1.1.0 is available')
  expect(
    within(banner.closest('[role=status]') as HTMLElement).getByRole('link', { name: 'How to update' }),
  ).toBeTruthy()
  await user.click(screen.getByRole('button', { name: 'Hide until the next release' }))
  expect(screen.queryByText('Hearthkeep 1.1.0 is available')).toBeNull()
  expect(localStorage.getItem('hearthkeep.update-dismissed')).toBe('1.1.0')
})
