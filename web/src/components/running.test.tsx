// SPDX-License-Identifier: AGPL-3.0-or-later
import { render, screen } from '@testing-library/react'
import { timeLeft } from '../lib/instances'
import { StartProgress } from './Running'

const inst = { name: 'Cobble & Co', state: 'starting' as const, startedAt: new Date(Date.now() - 10_000).toISOString() }

test('a start shows about how long it still takes, from earlier starts', () => {
  render(<StartProgress inst={{ ...inst, typicalStart: 50 }} />)
  expect(screen.getByRole('status')).toHaveTextContent('Cobble & Co is waking up, about 40 seconds')
})

test('without history there is no estimate', () => {
  render(<StartProgress inst={inst} />)
  expect(screen.getByRole('status')).toHaveTextContent(/^Cobble & Co is waking up$/)
})

test('the time left is rounded and never negative', () => {
  expect(timeLeft(1)).toBe('about 5 seconds')
  expect(timeLeft(70)).toBe('about a minute')
  expect(timeLeft(170)).toBe('about 3 minutes')
  expect(timeLeft(-3)).toBe('a little longer than usual')
})
