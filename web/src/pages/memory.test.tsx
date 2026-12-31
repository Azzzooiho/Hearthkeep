// SPDX-License-Identifier: AGPL-3.0-or-later
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, test } from 'vitest'
import type { MemoryAdvice, Shelf } from '../api/memory'
import { admin, allPerms, json, mockApi, renderAt } from '../test/helpers'

const GB = 1024 ** 3

const template = {
  id: 'minecraft-java',
  name: 'Minecraft: Java Edition',
  summary: '',
  description: '',
  category: 'Minecraft',
  icon: 'pickaxe',
  source: 'built-in',
  requirements: { minMemoryMiB: 1024, recommendedMemoryMiB: 4096 },
  console: { input: 'stdin' },
  features: { playerAccess: false, packs: false, entryList: false, content: false },
  ports: [{ name: 'game', label: 'Game', protocol: 'tcp', default: 25565, public: true, description: '' }],
  configFiles: [],
  settings: [],
}

const instance = {
  id: 'abc123',
  name: 'Survival',
  templateId: 'minecraft-java',
  templateName: 'Minecraft: Java Edition',
  state: 'stopped',
  autostart: false,
  eulaAccepted: true,
  ports: [{ name: 'game', label: 'Game', protocol: 'tcp', port: 25565, public: true }],
  installed: { flavor: 'paper', version: '1.21.4', java: '21' },
  oomKilled: false,
  createdAt: '2026-12-01T09:00:00Z',
  permissions: allPerms,
}

const advice = (o: Partial<MemoryAdvice> = {}): MemoryAdvice => ({
  kind: 'java',
  state: 'lower',
  fromMiB: 6144,
  toMiB: 4096,
  needBytes: 2.6 * GB,
  missing: [],
  evidence: { days: 8, ranHours: 14, playedHours: 12, players: 5, usual: 4 },
  signs: { outOfMemory: 0, tidying: 0, full: 0, machineShort: 0, tidyPercent: 0, pauseMs: 0 },
  points: [
    { day: '2026-12-29T00:00:00Z', needBytes: 2 * GB, players: 3 },
    { day: '2026-12-30T00:00:00Z', needBytes: 2.6 * GB, players: 5 },
  ],
  waiting: false,
  goals: { days: 7, playedHours: 10, ranHours: 40 },
  stopWhenEmpty: false,
  ...o,
})

function openServer(first: MemoryAdvice, answers: Record<string, MemoryAdvice> = {}, permissions?: string[]) {
  const sent: unknown[] = []
  const inst = {
    ...instance,
    name: 'Survival',
    installedAt: '2026-12-01T00:00:00Z',
    ...(permissions && { permissions }),
  }
  mockApi({
    'GET /api/v1/status': () => json(200, { setupRequired: false }),
    'GET /api/v1/auth/session': () => json(200, { ...admin, twoFactorSetupRequired: false }),
    'GET /api/v1/instances': () => json(200, { instances: [inst] }),
    [`GET /api/v1/instances/${inst.id}`]: () => json(200, inst),
    'GET /api/v1/templates': () => json(200, { templates: [template] }),
    [`GET /api/v1/instances/${inst.id}/memory-advice`]: () => json(200, { advice: first }),
    [`POST /api/v1/instances/${inst.id}/memory-advice`]: async (r) => {
      const b = (await r.json()) as { do: string }
      sent.push(b)
      const a = answers[b.do]
      return a ? json(200, { advice: a }) : json(409, { status: 409, detail: 'The suggestion has changed.' })
    },
  })
  renderAt(`/instances/${inst.id}`)
  return sent
}

test('a suggestion is followed and undone', async () => {
  const sent = openServer(advice(), {
    apply: advice({ state: 'fine', fromMiB: 4096, undoMiB: 6144, waiting: true }),
    undo: advice({ state: 'fine', fromMiB: 6144, toMiB: 6144 }),
  })
  await screen.findByText(
    'Survival has never needed more than 2.6 GB, even with 5 players. Lower it from 6 GB to 4 GB?',
  )
  expect(screen.getByRole('img', { name: /next to the 6 GB/ })).toBeInTheDocument()
  await userEvent.click(screen.getByRole('button', { name: 'Lower to 4 GB' }))
  await screen.findByText('Changed to 4 GB. It counts from the next restart.')
  await userEvent.click(screen.getByRole('button', { name: 'Undo: back to 6 GB' }))
  await waitFor(() => expect(screen.queryByText(/It counts from the next restart/)).toBeNull())
  expect(sent).toEqual([{ do: 'apply', toMiB: 4096 }, { do: 'undo' }])
})

test('an older suggestion is refused with a reason', async () => {
  openServer(advice())
  await userEvent.click(await screen.findByRole('button', { name: 'Keep 6 GB' }))
  await screen.findByText('The suggestion has changed.')
})

test('while learning it says what is missing', async () => {
  openServer(
    advice({
      state: 'learning',
      toMiB: 6144,
      missing: ['days', 'play', 'players'],
      evidence: { days: 3, ranHours: 9, playedHours: 4.5, players: 2, usual: 5 },
    }),
  )
  await screen.findByText('Still learning')
  expect(screen.getByText('3 of 7')).toBeInTheDocument()
  expect(screen.getByText('4 of 10')).toBeInTheDocument()
  expect(screen.getByText('2, normally 5')).toBeInTheDocument()
  expect(screen.queryByRole('button', { name: /Lower to/ })).toBeNull()
})

test('trouble is explained, and going back is one button', async () => {
  openServer(
    advice({
      state: 'back',
      fromMiB: 4096,
      toMiB: 6144,
      undoMiB: 6144,
      signs: { outOfMemory: 1, tidying: 4, full: 0, machineShort: 0, tidyPercent: 20, pauseMs: 1500 },
    }),
  )
  await screen.findByText('Go back from 4 GB to 6 GB?')
  expect(screen.getByText(/ran out of memory once/)).toBeInTheDocument()
  expect(screen.getByText(/In 4 stretches/)).toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Go back to 6 GB' })).toBeInTheDocument()
  expect(screen.queryByRole('button', { name: /^Undo|^Keep/ })).toBeNull()
})

test('ARK gets advice on when to run it', async () => {
  openServer(
    advice({
      kind: 'fixed',
      state: 'fine',
      fromMiB: 16384,
      toMiB: 16384,
      times: { ranHours: 92, playedHours: 12, fromHour: 18, toHour: 20 },
    }),
  )
  await screen.findByText(/ran for 92 hours and someone played for 12, nearly always between 18:00 and 20:00/)
  expect(screen.getByRole('button', { name: 'Stop after 30 empty minutes' })).toBeInTheDocument()
})

test('without the permission there are no buttons', async () => {
  openServer(advice(), {}, ['instance.view'])
  await screen.findByText(/Lower it from 6 GB/)
  expect(screen.queryByRole('button', { name: /Lower to|Keep/ })).toBeNull()
})

const shelf = (chosen: string[], answer: Shelf['answer']): Shelf => ({
  known: true,
  totalBytes: 16 * GB,
  systemBytes: GB,
  reserveBytes: GB / 2,
  roomBytes: 14.5 * GB,
  servers: [
    {
      id: 'a',
      name: 'Survival',
      templateId: 'minecraft-java',
      running: true,
      sizeBytes: 6 * GB,
      smallerBytes: 4 * GB,
      compress: false,
    },
    {
      id: 'b',
      name: 'Island',
      templateId: 'ark-survival-ascended',
      running: false,
      sizeBytes: 11 * GB,
      compress: true,
    },
  ],
  combinations: [['a'], ['b']],
  chosen,
  answer,
})

test('the shelf shows what runs, and answers for what is ticked', async () => {
  const asked: string[] = []
  mockApi({
    'GET /api/v1/status': () => json(200, { setupRequired: false }),
    'GET /api/v1/auth/session': () => json(200, { ...admin, twoFactorSetupRequired: false }),
    'GET /api/v1/instances': () => json(200, { instances: [] }),
    'GET /api/v1/memory/shelf': (r) => {
      const q = new URL(r.url).searchParams
      asked.push(decodeURIComponent(new URL(r.url).search))
      const ids = q.has('choose') ? (q.get('servers') ?? '').split(',').filter(Boolean) : ['a']
      return json(
        200,
        ids.length === 2
          ? shelf(ids, { fit: 'no', needBytes: 17 * GB, squeezedBytes: 0, leftBytes: -2.5 * GB })
          : shelf(ids, { fit: 'fits', needBytes: 6 * GB, squeezedBytes: 0, leftBytes: 8.5 * GB }),
      )
    },
  })
  renderAt('/shelf')
  await screen.findByText('It fits')
  expect(screen.getByRole('checkbox', { name: /Survival/ })).toBeChecked()
  expect(screen.getByText('Could be 4 GB')).toBeInTheDocument()
  await userEvent.click(screen.getByRole('checkbox', { name: /Island/ }))
  const status = screen.getByRole('status')
  await within(status).findByText("They don't fit")
  expect(within(status).getByText(/2.5 GB too much/)).toBeInTheDocument()
  expect(asked.at(-1)).toBe('?servers=a,b&choose=true')
  expect(screen.getByRole('img', { name: /Survival 6 GB, Island 11 GB\. They don't fit/ })).toBeInTheDocument()
  await userEvent.click(screen.getByRole('button', { name: 'Show what runs now' }))
  await within(status).findByText('It fits')
  await userEvent.click(screen.getByRole('checkbox', { name: /Survival/ }))
  await within(status).findByText('The shelf is empty')
  expect(asked.at(-1)).toContain('choose=true')
})
