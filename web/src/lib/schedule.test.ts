// SPDX-License-Identifier: AGPL-3.0-or-later
import { describeCron, fromCron, toCron, type When } from './schedule'

test('simple schedules round-trip through cron', () => {
  const cases: [When, string][] = [
    [{ kind: 'daily', time: '04:00' }, '0 4 * * *'],
    [{ kind: 'daily', time: '23:45' }, '45 23 * * *'],
    [{ kind: 'weekly', day: 1, time: '06:30' }, '30 6 * * 1'],
    [{ kind: 'hours', every: 1 }, '0 * * * *'],
    [{ kind: 'hours', every: 6 }, '0 */6 * * *'],
  ]
  for (const [w, cron] of cases) {
    expect(toCron(w)).toBe(cron)
    expect(fromCron(cron)).toEqual(w)
  }
})

test('anything else stays custom', () => {
  for (const cron of ['*/15 * * * *', '0 4 1 * *', '0 4 * * 1-5', '@daily', '0 */5 * * *']) {
    expect(fromCron(cron)).toEqual({ kind: 'custom', cron })
  }
  expect(toCron({ kind: 'custom', cron: '  */15   * * * * ' })).toBe('*/15 * * * *')
  expect(toCron({ kind: 'daily', time: '25:00' })).toBe('')
})

test('describes schedules in words', () => {
  expect(describeCron('0 4 * * *')).toBe('Every day at 04:00')
  expect(describeCron('30 6 * * 0')).toBe('Every Sunday at 06:30')
  expect(describeCron('0 */6 * * *')).toBe('Every 6 hours')
  expect(describeCron('@weekly')).toBe('Every Sunday at midnight')
  expect(describeCron('*/15 * * * *')).toBe('Custom: */15 * * * *')
})
