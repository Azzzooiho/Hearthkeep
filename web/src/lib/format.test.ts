// SPDX-License-Identifier: AGPL-3.0-or-later
import { formatBytes, usedPercent } from './format'
import { problemMessage } from '../api/client'
import { safeRedirect } from '../router'

test('formatBytes', () => {
  expect(formatBytes(0)).toBe('0 B')
  expect(formatBytes(1536)).toBe('1.5 KiB')
  expect(formatBytes(16 * 1024 ** 3)).toBe('16.0 GiB')
  expect(formatBytes(-1)).toBe('–')
})

test('usedPercent', () => {
  expect(usedPercent(100, 25)).toBe(75)
  expect(usedPercent(0, 0)).toBe(0)
})

test('problemMessage prefers field errors for 422', () => {
  expect(
    problemMessage({ detail: 'validation failed', errors: [{ message: 'too short', location: 'body.password' }] }, 422),
  ).toBe('password: too short')
  expect(problemMessage({ detail: 'nope' }, 401)).toBe('nope')
  expect(problemMessage(undefined, 500)).toBe('Request failed (500)')
})

test('safeRedirect only allows local paths', () => {
  expect(safeRedirect('/host')).toBe('/host')
  expect(safeRedirect('//evil.example')).toBe('/')
  expect(safeRedirect('https://evil.example')).toBe('/')
  expect(safeRedirect(undefined)).toBe('/')
})
