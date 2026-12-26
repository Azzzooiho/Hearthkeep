// SPDX-License-Identifier: AGPL-3.0-or-later
import { render, screen } from '@testing-library/react'
import { expect, test } from 'vitest'
import type { Instance } from '../api/instances'
import { StateBadge } from './InstanceBits'

test.each([
  ['running', 'ok', 'Awake'],
  ['starting', 'busy', 'Waking up'],
  ['stopped', 'idle', 'Resting'],
])('a %s server has its lantern and the word', (state, tone, word) => {
  const { container } = render(<StateBadge inst={{ state } as Instance} />)
  expect(screen.getByText(word)).toBeInTheDocument()
  const lantern = container.querySelector('.lantern')!
  expect(lantern).toHaveAttribute('data-tone', tone)
  expect(lantern).toHaveAttribute('aria-hidden', 'true')
})
