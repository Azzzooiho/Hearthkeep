// SPDX-License-Identifier: AGPL-3.0-or-later
import { statValue, thingName } from './stats'

test('numbers are said the way people say them', () => {
  expect(statValue(59, 'seconds')).toBe('0 min')
  expect(statValue(5400, 'seconds')).toBe('1.5 h')
  expect(statValue(360_000, 'seconds')).toBe('100 h')
  expect(statValue(950, 'meters')).toBe('950 m')
  expect(statValue(12_340, 'meters')).toBe('12.3 km')
  expect(statValue(1, 'hearts')).toBe('1 heart')
  expect(statValue(1500, 'hearts')).toBe('1,500 hearts')
  expect(statValue(12_000, 'count')).toBe('12,000')
  expect(thingName('minecraft:deepslate_diamond_ore')).toBe('Deepslate diamond ore')
})
