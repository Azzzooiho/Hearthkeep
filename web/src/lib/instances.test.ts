// SPDX-License-Identifier: AGPL-3.0-or-later
import { describe, expect, it } from 'vitest'
import type { Setting } from '../api/instances'
import {
  availableActions,
  coerceValue,
  formatDuration,
  groupSettings,
  joinPath,
  looksLikeText,
  parentPath,
  settingVisible,
  validateSetting,
} from './instances'

const int = (over: Partial<Setting> = {}): Setting =>
  ({ key: 'n', label: 'N', group: 'G', type: 'int', default: 1, advanced: false, reinstall: false, ...over }) as Setting

describe('availableActions', () => {
  it('offers start only when stopped and idle', () => {
    expect(availableActions({ state: 'stopped' }).start).toBe(true)
    expect(availableActions({ state: 'stopped', busy: 'install' }).start).toBe(false)
    expect(availableActions({ state: 'running' }).start).toBe(false)
  })
  it('offers stop, restart and kill while running', () => {
    const a = availableActions({ state: 'running' })
    expect([a.stop, a.restart, a.kill, a.install]).toEqual([true, true, true, false])
  })
  it('allows kill while stopping', () => {
    expect(availableActions({ state: 'stopping' }).kill).toBe(true)
  })
})

describe('settingVisible', () => {
  it('honours when conditions', () => {
    const s = { when: { flavor: ['fabric', 'forge'] } }
    expect(settingVisible(s, { flavor: 'fabric' })).toBe(true)
    expect(settingVisible(s, { flavor: 'vanilla' })).toBe(false)
    expect(settingVisible({}, {})).toBe(true)
  })
})

describe('validateSetting', () => {
  it('checks integer bounds', () => {
    const s = int({ min: 1, max: 10 })
    expect(validateSetting(s, '5')).toBe('')
    expect(validateSetting(s, '0')).toMatch(/At least 1/)
    expect(validateSetting(s, '11')).toMatch(/At most 10/)
    expect(validateSetting(s, '1.5')).toMatch(/whole/)
    expect(validateSetting(s, '')).toMatch(/number/)
  })
  it('anchors patterns', () => {
    const s = { ...int(), type: 'string', pattern: '[a-z]+' } as Setting
    expect(validateSetting(s, 'abc')).toBe('')
    expect(validateSetting(s, 'abc1')).not.toBe('')
  })
})

describe('coerceValue', () => {
  it('turns form strings into API types', () => {
    expect(coerceValue(int(), '42')).toBe(42)
    expect(coerceValue({ ...int(), type: 'bool' } as Setting, 'true')).toBe(true)
  })
})

describe('groupSettings', () => {
  it('keeps template order', () => {
    const g = groupSettings([{ group: 'B' }, { group: 'A' }, { group: 'B' }, { group: '' }])
    expect(g.map(([k, v]) => [k, v.length])).toEqual([
      ['B', 2],
      ['A', 1],
      ['General', 1],
    ])
  })
})

describe('paths', () => {
  it('joins and splits', () => {
    expect(joinPath('', 'a')).toBe('a')
    expect(joinPath('a/b', 'c')).toBe('a/b/c')
    expect(parentPath('a/b/c')).toBe('a/b')
    expect(parentPath('a')).toBe('')
  })
  it('guesses text files', () => {
    expect(looksLikeText('server.properties')).toBe(true)
    expect(looksLikeText('eula')).toBe(true)
    expect(looksLikeText('server.jar')).toBe(false)
  })
})

describe('formatDuration', () => {
  it('formats', () => {
    expect(formatDuration(30_000)).toBe('under a minute')
    expect(formatDuration(5 * 60_000)).toBe('5 min')
    expect(formatDuration(192 * 60_000)).toBe('3 h 12 min')
    expect(formatDuration(26 * 3600_000)).toBe('1 d 2 h')
  })
})
