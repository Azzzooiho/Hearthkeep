// SPDX-License-Identifier: AGPL-3.0-or-later
import { expect, test } from 'vitest'
import type { Instance } from '../api/instances'
import { gathering } from './gathering'

const server = (name: string, state: string, names: string[] = [], online = names.length) =>
  ({ id: name, name, state, players: { online, max: 20, names, at: '' } }) as unknown as Instance

test('the fire follows the group', () => {
  const none = gathering([])
  expect(none.title).toBe('The embers are resting')
  expect(none.text).toMatch(/first server/)

  const resting = gathering([server('Moss', 'stopped'), server('Oak', 'sleeping')])
  expect(resting.fire).toBeLessThan(0.1)
  expect(resting.text).toMatch(/All your servers are resting/)

  const waking = gathering([server('Moss', 'starting')])
  expect(waking.servers[0]!.state).toBe('waking')
  expect(waking.title).toBe('The fire is catching')

  const empty = gathering([server('Moss', 'running'), server('Oak', 'stopped')])
  expect(empty.text).toBe('Moss is awake. Nobody has arrived yet.')
  expect(empty.friends).toEqual([])

  const party = gathering([server('Moss', 'running', ['Maya', 'Theo']), server('Oak', 'running', ['Iris'])])
  expect(party.title).toBe('3 friends by the fire')
  expect(party.text).toBe('Maya and Theo are in Moss. Iris is in Oak.')
  expect(party.friends.map((f) => f.letter)).toEqual(['M', 'T', 'I'])
  expect(empty.fire).toBeLessThan(party.fire)

  // Some games tell only how many are playing.
  const count = gathering([server('Moss', 'running', [], 30)])
  expect(count.text).toBe('30 friends are in Moss.')
  expect(count.fire).toBe(1)
  expect(count.friends).toHaveLength(12)

  // The last list of players says nothing once the server has stopped.
  expect(gathering([server('Moss', 'stopped', ['Maya'])]).friends).toEqual([])
})
