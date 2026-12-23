// SPDX-License-Identifier: AGPL-3.0-or-later
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ChampionshipPlan, Plan } from '../api/racing'
import { gameWord, lapTime, setSeats, setValue, shortTime } from '../lib/racing'
import { admin, allPerms, json, mockApi, renderAt } from '../test/helpers'

const field = (key: string, step: string, kind = 'int', extra: object = {}) => ({
  key,
  step,
  kind,
  min: 0,
  max: 100,
  options: [],
  more: false,
  ...extra,
})

const weekend = {
  game: 'assettocorsa',
  running: false,
  now: {
    track: 'magione',
    layout: '',
    values: { practice_minutes: '10', race_laps: '5', race_minutes: '0', abs: '1', loop: 'true' },
    grid: [{ model: 'mx5', skin: '' }],
  },
  tracks: [
    { id: 'magione', name: 'Magione', layouts: [{ id: '', name: 'Magione', pits: 2 }] },
    {
      id: 'spa',
      name: 'Spa',
      layouts: [
        { id: 'short', name: 'Short', pits: 10 },
        { id: 'long', name: 'Long', pits: 30 },
      ],
    },
  ],
  cars: [
    { id: 'mx5', name: 'Mazda MX-5', skins: ['red'] },
    { id: 'gt3', name: 'Fast GT3', skins: [] },
  ],
  fields: [
    field('practice_minutes', 'sessions'),
    field('race_laps', 'sessions'),
    field('race_minutes', 'sessions'),
    field('loop', 'sessions', 'bool', { more: true }),
    field('abs', 'rules', 'choice', { options: ['0', '1', '2'] }),
  ],
  presets: [{ id: 'quick', values: { practice_minutes: '5', race_laps: '8' } }],
  saved: [],
}

const person = (name: string, extra: object = {}) => ({ key: `id-${name}`, name, account: '', me: false, ...extra })
const row = (position: number, driver: number, extra: object = {}) => ({
  position,
  out: false,
  disqualified: false,
  drivers: [driver],
  number: 0,
  car: 'Mazda MX-5',
  team: '',
  laps: 3,
  best: 83_456,
  total: 260_000,
  gap: 0,
  gapLaps: 0,
  correction: 0,
  fastest: false,
  places: [2, 1, 1],
  ...extra,
})
const race = {
  id: 7,
  kind: 'race',
  at: '2026-12-20T20:00:00Z',
  track: 'magione',
  layout: '',
  drivers: 2,
  winner: 'Ana',
  uploaded: false,
  corrected: false,
  qualifying: 6,
  file: 'x.json',
  people: [person('Ana'), person('Ben')],
  rows: [row(1, 0, { fastest: true }), row(2, 1, { gap: 2_345, places: [1, 2, 2] })],
  laps: [{ row: 0, driver: 0, time: 83_456, sectors: [40_000, 43_456], cuts: 0, valid: true }],
  penalties: [{ row: 1, driver: 1, kind: 'DriveThrough', reason: 'PitSpeeding', value: 3, lap: 2, after: false }],
  corrections: [],
}

function open(path: string, routes: Parameters<typeof mockApi>[0], inst: object = {}) {
  const calls = mockApi({
    'GET /api/v1/status': () => json(200, { setupRequired: false }),
    'GET /api/v1/auth/session': () => json(200, admin),
    'GET /api/v1/templates': () =>
      json(200, {
        templates: [
          {
            id: 'ac',
            name: 'Assetto Corsa',
            requirements: { minMemoryMiB: 512, recommendedMemoryMiB: 1024 },
            console: { input: 'none' },
            features: { racing: true, content: false },
            ports: [],
            configFiles: [],
            settings: [],
          },
        ],
      }),
    'GET /api/v1/instances/abc123': () =>
      json(200, {
        id: 'abc123',
        name: 'Friday cup',
        templateId: 'ac',
        templateName: 'Assetto Corsa',
        state: 'stopped',
        ports: [],
        installed: {},
        createdAt: '2026-12-01T09:00:00Z',
        permissions: allPerms,
        ...inst,
      }),
    ...routes,
  })
  renderAt(`/instances/abc123${path}`)
  return calls
}

test('a weekend is planned step by step and used', async () => {
  let checked: Plan | undefined
  let used: { weekend: Plan; restart: boolean } | undefined
  open('/racing', {
    'GET /api/v1/instances/abc123/race-weekend': () => json(200, weekend),
    'POST /api/v1/instances/abc123/race-weekend/check': async (req) => {
      checked = (await req.json()) as Plan
      const cars = checked.grid?.length ?? 0
      return json(200, {
        issues:
          checked.track === 'magione' && cars > 2
            ? [{ code: 'tooManyCars', step: 'grid', blocks: true, values: { cars: String(cars), pits: '2' } }]
            : [],
        files: [{ path: 'cfg/server_cfg.ini', text: '[SERVER]', changed: true }],
      })
    },
    'PUT /api/v1/instances/abc123/race-weekend': async (req) => {
      used = await req.json()
      return new Response(null, { status: 204 })
    },
  })
  const user = userEvent.setup()
  await user.click(await screen.findByRole('button', { name: 'Quick race night' }))
  await user.click(screen.getByRole('button', { name: /2\. Cars/ }))
  await user.click(screen.getByRole('button', { name: 'One Fast GT3 more' }))
  await user.click(screen.getByRole('button', { name: 'One Fast GT3 more' }))
  expect(screen.getByText('3 cars on the grid. The track has room for 2.')).toBeVisible()
  await user.click(screen.getByRole('button', { name: /7\. Review/ }))
  expect(await screen.findByText(/There are 3 cars, but room for only 2/)).toBeVisible()
  expect(screen.getByRole('button', { name: 'Use this weekend now' })).toBeDisabled()

  await user.click(screen.getByRole('button', { name: /1\. Track/ }))
  await user.click(screen.getByRole('radio', { name: /Spa/ }))
  await user.selectOptions(screen.getByLabelText('Layout'), 'long')
  await user.click(screen.getByRole('button', { name: /3\. Sessions/ }))
  expect(screen.getByLabelText('Race (laps)')).toHaveValue(8)
  await user.clear(screen.getByLabelText('Race (minutes)'))
  await user.type(screen.getByLabelText('Race (minutes)'), '20')
  expect(screen.getByLabelText('Race (laps)')).toHaveValue(0)

  await user.click(screen.getByRole('button', { name: /7\. Review/ }))
  const go = screen.getByRole('button', { name: 'Use this weekend now' })
  await waitFor(() => expect(go).toBeEnabled())
  await user.click(go)
  expect(await screen.findByText('The weekend is set')).toBeVisible()
  expect(used?.restart).toBe(false)
  expect(used?.weekend).toMatchObject({
    track: 'spa',
    layout: 'long',
    values: { practice_minutes: '5', race_laps: '0', race_minutes: '20', loop: 'true' },
  })
  expect(used?.weekend.grid?.map((s) => s.model)).toEqual(['mx5', 'gt3', 'gt3'])
  expect(checked).toEqual(used?.weekend)
})

test('a running session is only ended after asking', async () => {
  let used = 0
  open(
    '/racing',
    {
      'GET /api/v1/instances/abc123/race-weekend': () => json(200, { ...weekend, running: true }),
      'POST /api/v1/instances/abc123/race-weekend/check': () => json(200, { issues: [], files: [] }),
      'PUT /api/v1/instances/abc123/race-weekend': () => {
        used++
        return new Response(null, { status: 204 })
      },
    },
    { state: 'running' },
  )
  const user = userEvent.setup()
  await user.click(await screen.findByRole('button', { name: /7\. Review/ }))
  const go = screen.getByRole('button', { name: 'Use this weekend now' })
  await waitFor(() => expect(go).toBeEnabled())
  await user.click(go)
  const dialog = await screen.findByRole('dialog')
  expect(within(dialog).getByText(/everyone who is driving is disconnected/)).toBeVisible()
  expect(used).toBe(0)
  await user.click(within(dialog).getByRole('button', { name: 'Restart with this weekend' }))
  await waitFor(() => expect(used).toBe(1))
})

test('a result shows gaps, laps and penalties, and can be corrected', async () => {
  let sent: unknown
  open('/results/7', {
    'GET /api/v1/instances/abc123/races/7': () => json(200, race),
    'POST /api/v1/instances/abc123/races/7/corrections': async (req) => {
      sent = await req.json()
      return json(200, race)
    },
  })
  const user = userEvent.setup()
  expect(await screen.findByText('+2.345')).toBeVisible()
  expect(screen.getAllByText('1:23.456')[0]).toBeVisible()
  expect(screen.getByText('fastest lap')).toBeVisible()
  expect(screen.getByText(/Drive through the pits/)).toBeVisible()
  await user.click(screen.getByRole('button', { name: 'Ben' }))
  expect(screen.getByText('from place 1 to place 2')).toBeVisible()

  await user.click(screen.getByRole('button', { name: 'Correct the result' }))
  const dialog = await screen.findByRole('dialog')
  const save = within(dialog).getByRole('button', { name: 'Save the correction' })
  await user.selectOptions(within(dialog).getByLabelText('Driver'), 'id-Ana')
  expect(save).toBeDisabled()
  await user.type(within(dialog).getByLabelText('Reason'), 'Jump start')
  await user.click(save)
  await waitFor(() => expect(sent).toEqual({ driver: 'id-Ana', kind: 'time', seconds: 5, reason: 'Jump start' }))
})

test('results say why a file could not be read', async () => {
  open('/results', {
    'GET /api/v1/instances/abc123/races': () =>
      json(200, {
        races: [race],
        more: false,
        automatic: true,
        problems: [{ file: 'broken.json', code: '', values: [], text: 'It is cut off.' }],
      }),
    'GET /api/v1/instances/abc123/race-records': () =>
      json(200, {
        records: [
          {
            driver: person('Ana'),
            track: 'magione',
            trackName: 'Magione',
            layout: '',
            model: 'mx5',
            car: 'Mazda',
            time: 83_456,
            race: 7,
          },
          {
            driver: person('Ana'),
            track: 'magione',
            trackName: 'Magione',
            layout: '',
            model: 'gt3',
            car: 'GT3',
            time: 90_000,
            race: 7,
          },
        ],
      }),
  })
  expect(await screen.findByText('broken.json: It is cut off.')).toBeVisible()
  expect(screen.getByRole('link', { name: /Race · magione/ })).toHaveAttribute('href', '/instances/abc123/results/7')
  // Everyone is in the list once, with their best.
  expect(await screen.findByText('1:23.456')).toBeVisible()
  expect(screen.queryByText('1:30.000')).toBeNull()
  await userEvent.selectOptions(screen.getByLabelText('Car'), 'gt3')
  expect(screen.getByText('1:30.000')).toBeVisible()
})

test('a championship is started with the race and its qualifying', async () => {
  let sent: ChampionshipPlan | undefined
  open('/championships', {
    'GET /api/v1/instances/abc123/championships': () =>
      json(200, {
        championships: [],
        points: {
          classic: { positions: [10, 6], pole: 0, fastest: 0 },
          grandPrix: { positions: [25, 18], pole: 0, fastest: 1 },
        },
      }),
    'GET /api/v1/instances/abc123/races': () =>
      json(200, { races: [race], more: false, automatic: true, problems: [] }),
    'POST /api/v1/instances/abc123/championships': async (req) => {
      sent = (await req.json()) as ChampionshipPlan
      return json(200, { id: 3 })
    },
    'GET /api/v1/instances/abc123/championships/3': () =>
      json(200, {
        id: 3,
        plan: sent,
        teams: [],
        drivers: [
          {
            driver: person('Ana'),
            name: 'Ana',
            team: '',
            position: 1,
            points: 26,
            wins: 1,
            podiums: 1,
            rounds: [{ raced: true, points: 26, position: 1 }],
          },
        ],
      }),
  })
  const user = userEvent.setup()
  await user.click(await screen.findByRole('button', { name: 'Start a championship' }))
  await user.type(screen.getByLabelText('Name'), 'Winter cup')
  await screen.findByRole('option', { name: /magione.*Ana/ })
  await user.selectOptions(screen.getByLabelText('Its result'), '7')
  await user.clear(screen.getByLabelText('Points per place'))
  await user.type(screen.getByLabelText('Points per place'), '3, x')
  expect(screen.getByRole('button', { name: 'Save the championship' })).toBeDisabled()
  await user.selectOptions(screen.getByLabelText('Points system'), 'grandPrix')
  await user.click(screen.getByRole('button', { name: 'Save the championship' }))
  expect(await screen.findByRole('table', { name: 'Drivers' })).toBeVisible()
  expect(sent).toMatchObject({
    name: 'Winter cup',
    points: { positions: [25, 18], pole: 0, fastest: 1 },
    rounds: [{ name: 'magione', race: 7, qualify: 6 }],
  })
})

test('times, seats and penalties read well', () => {
  expect(lapTime(3_723_004)).toBe('1:02:03.004')
  expect(shortTime(61_500)).toBe('1:01.500')
  expect(gameWord('penalty', 'StopAndGo_30')).toBe('Stop in the pits, 30 seconds')
  expect(gameWord('penalty', 'PostRaceTime', 15)).toBe('Extra time, 15 seconds')
  expect(gameWord('reason', 'SomethingNew')).toBe('Something New')
  // Booked seats are the last to go.
  const grid = [{ model: 'a', guid: '1' }, { model: 'a' }, { model: 'b' }] as Parameters<typeof setSeats>[0]
  expect(setSeats(grid, 'a', 1)).toEqual([grid[0], grid[2]])
  const plan = { track: '', values: { race_laps: '5', race_minutes: '0' }, grid: [] } as unknown as Plan
  expect(setValue(plan, 'race_minutes', '10').values).toEqual({ race_laps: '0', race_minutes: '10' })
})
