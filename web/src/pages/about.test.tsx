// SPDX-License-Identifier: AGPL-3.0-or-later
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { UpdateInfo } from '../api/updates'
import { reloadPage } from '../lib/reload'
import { admin, json, mockApi, renderAt } from '../test/helpers'

vi.mock('../lib/reload', () => ({ reloadPage: vi.fn() }))
beforeEach(() => vi.mocked(reloadPage).mockClear())

const base: UpdateInfo = {
  current: '0.2.0',
  enabled: true,
  available: true,
  canInstall: true,
  latest: '0.3.0',
  latestBeta: false,
  notes: '### Added\n- A **version** picker\n- [docs](https://example.org) <img src=x>\n- [bad](javascript:alert)',
  beta: false,
  auto: false,
}
type Progress = NonNullable<UpdateInfo['progress']>
const progress = (phase: Progress['phase'], more: Partial<Progress> = {}): Progress => ({
  phase,
  from: '0.2.0',
  to: '0.3.0',
  startedAt: '2026-12-21T04:00:00Z',
  ...more,
})

function serve(get: () => UpdateInfo | null, more: Parameters<typeof mockApi>[0] = {}) {
  mockApi({
    'GET /api/v1/status': () => json(200, { setupRequired: false }),
    'GET /api/v1/auth/session': () => json(200, { ...admin, twoFactorSetupRequired: false }),
    'GET /api/v1/instances': () => json(200, { instances: [] }),
    'GET /api/v1/host': () => json(200, { host: {}, docker: {}, warnings: [] }),
    'GET /api/v1/system/update': () => {
      const v = get()
      return v ? json(200, v) : json(502, { title: 'Bad Gateway', status: 502 })
    },
    ...more,
  })
}

test('admins see a badge that leads to the About page with the release notes', async () => {
  serve(() => base)
  renderAt('/')
  const user = userEvent.setup()
  await user.click((await screen.findAllByRole('link', { name: 'Update available' }))[0]!)
  const notes = await screen.findByRole('region', { name: "What's new" })
  expect(within(notes).getByRole('heading', { name: 'Added' })).toBeTruthy()
  expect(within(notes).getByRole('link', { name: 'docs' }).getAttribute('href')).toBe('https://example.org')
  // Release notes are never treated as HTML, and only https links work.
  expect(notes.querySelector('img')).toBeNull()
  expect(within(notes).getAllByRole('link')).toHaveLength(1)
})

test('updating waits while the panel is away and then loads the new version', async () => {
  let now: UpdateInfo | null = base
  let sent: unknown
  serve(() => now, {
    'POST /api/v1/system/update/install': async (req) => {
      sent = await req.json()
      now = { ...base, progress: progress('installing') }
      return json(200, now)
    },
  })
  renderAt('/about')
  const user = userEvent.setup()
  await user.click(await screen.findByRole('button', { name: 'Update now' }))
  const ask = await screen.findByRole('dialog')
  await user.click(within(ask).getByRole('button', { name: 'Update now' }))
  const overlay = await screen.findByRole('alertdialog')
  expect(sent).toEqual({ version: '0.3.0' })
  now = null
  await within(overlay).findByText(/reconnects by itself/, {}, { timeout: 4000 })
  expect(reloadPage).not.toHaveBeenCalled()
  now = { ...base, current: '0.3.0', available: false, progress: progress('done') }
  await waitFor(() => expect(reloadPage).toHaveBeenCalledOnce(), { timeout: 4000 })
}, 12_000)

test('an undone update says why and does not reload', async () => {
  serve(() => ({ ...base, progress: progress('rolled-back', { error: 'It did not start.', log: 'panic: boom' }) }))
  renderAt('/about')
  expect(await screen.findByText('The update to 0.3.0 was undone')).toBeTruthy()
  expect(screen.getByText('It did not start.')).toBeTruthy()
  expect(screen.getByText('panic: boom')).toBeTruthy()
  expect(screen.queryByRole('alertdialog')).toBeNull()
  expect(reloadPage).not.toHaveBeenCalled()
})

test('without the helper it explains how to update by hand', async () => {
  serve(() => ({ ...base, canInstall: false, reason: 'the update helper is not running' }))
  renderAt('/about')
  expect(await screen.findByText(/the update helper is not running/)).toBeTruthy()
  expect(screen.queryByRole('button', { name: 'Update now' })).toBeNull()
})

test('automatic updates and test versions are off until turned on', async () => {
  let sent: unknown
  serve(() => base, {
    'PUT /api/v1/system/update/preferences': async (req) => {
      sent = await req.json()
      return json(200, { ...base, auto: true })
    },
  })
  renderAt('/about')
  const auto = await screen.findByLabelText(/Install updates automatically at 4 AM/)
  expect(auto.getAttribute('aria-checked')).toBe('false')
  await userEvent.setup().click(auto)
  await waitFor(() => expect(sent).toEqual({ auto: true, beta: false }))
})
