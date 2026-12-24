// SPDX-License-Identifier: AGPL-3.0-or-later
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { admin, json, mockApi, renderAt } from '../test/helpers'

const view = (over: Record<string, unknown> = {}) => ({
  connected: true,
  joinRequests: true,
  crashes: true,
  backups: true,
  ...over,
})

test('connects a Discord channel, chooses messages and disconnects', async () => {
  const link = 'https://discord.com/api/webhooks/1/secret'
  const sent: unknown[] = []
  let connected = false
  mockApi({
    'GET /api/v1/status': () => json(200, { setupRequired: false }),
    'GET /api/v1/auth/session': () => json(200, admin),
    'GET /api/v1/messages/discord': () => json(200, view({ connected })),
    'PUT /api/v1/messages/discord/link': async (req) => {
      sent.push(await req.json())
      if (sent.length === 1) return json(422, { detail: 'This is not a Discord webhook link.' })
      connected = true
      return json(200, view())
    },
    'PUT /api/v1/messages/discord': async (req) => {
      const body = await req.json()
      sent.push(body)
      return json(200, view(body as Record<string, unknown>))
    },
    'POST /api/v1/messages/discord/test': () => json(200, view({ sentAt: new Date().toISOString() })),
    'DELETE /api/v1/messages/discord/link': () => json(200, view({ connected: false })),
  })
  renderAt('/messages')
  const user = userEvent.setup()
  const field = await screen.findByLabelText('Webhook link')
  // A secret: not readable over someone's shoulder.
  expect(field).toHaveAttribute('type', 'password')
  await user.type(field, link)
  await user.click(screen.getByRole('button', { name: 'Connect' }))
  expect(await screen.findByText('This is not a Discord webhook link.')).toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Connect' }))
  expect(await screen.findByText('Connected')).toBeInTheDocument()
  expect(sent[1]).toEqual({ link })

  await user.click(screen.getByRole('switch', { name: 'A server crashes' }))
  await waitFor(() => expect(sent[2]).toEqual({ joinRequests: true, crashes: false, backups: true }))
  await user.click(screen.getByRole('button', { name: 'Send a test message' }))
  expect(await screen.findByText('Sent. Look in Discord.')).toBeInTheDocument()

  await user.click(screen.getByRole('button', { name: 'Disconnect' }))
  await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Disconnect' }))
  expect(await screen.findByLabelText('Webhook link')).toBeInTheDocument()
})
