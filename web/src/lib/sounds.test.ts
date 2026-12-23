// SPDX-License-Identifier: AGPL-3.0-or-later
import { expect, test, vi } from 'vitest'
import type { Instance } from '../api/instances'
import { fireNoise, getSounds, play, setSounds, soundFor } from './sounds'

const s = (id: string, state: string) => ({ id, state }) as Instance
const before = new Map([
  ['a', 'starting'],
  ['b', 'running'],
] as [string, Instance['state']][])

test('a chime when a server is ready, a low tone when one fails', () => {
  expect(soundFor(before, [s('a', 'starting'), s('b', 'running')])).toBeNull()
  expect(soundFor(before, [s('a', 'running'), s('b', 'running')])).toBe('ready')
  expect(soundFor(before, [s('a', 'running'), s('b', 'crashed')])).toBe('trouble')
  expect(soundFor(before, [s('b', 'stopped')])).toBeNull()
  // A server seen for the first time did not just change.
  expect(soundFor(before, [s('new', 'running')])).toBeNull()
})

test('sounds are off until turned on, and then remembered', () => {
  const made = vi.fn()
  vi.stubGlobal(
    'AudioContext',
    class {
      constructor() {
        made()
        throw new Error('no sound here')
      }
    },
  )
  expect(getSounds().on).toBe(false)
  play('ready')
  expect(made).not.toHaveBeenCalled()
  vi.unstubAllGlobals()
  setSounds({ on: true, volume: 0.2 }) // no sound system in this test: must not fail
  play('trouble')
  expect(JSON.parse(localStorage.getItem('hearthkeep.sounds')!)).toEqual({ on: true, volume: 0.2 })
  setSounds({ on: false })
})

test('the crackle is soft and repeats without a click', () => {
  const rate = 8000
  const x = fireNoise(rate, 4)
  expect(x).toHaveLength(4 * rate)
  expect(x.reduce((m, v) => Math.max(m, Math.abs(v)), 0)).toBeLessThan(1)
  let step = 0
  for (let i = 1; i < 400; i++) step = Math.max(step, Math.abs(x[i]! - x[i - 1]!))
  expect(Math.abs(x[0]! - x[x.length - 1]!)).toBeLessThanOrEqual(step * 1.5)
})
