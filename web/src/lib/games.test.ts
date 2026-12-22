// SPDX-License-Identifier: AGPL-3.0-or-later
import { expect, test } from 'vitest'
import { gameWords, groupTitle } from './games'

test('game texts are translated by their English text', () => {
  const words = { Memory: 'Mémoire', Game: 'Jeu' }
  const template = {
    id: 'Memory',
    settings: [{ key: 'memory', label: 'Memory', group: 'Game', default: 4096, help: 'New' }],
  }
  expect(gameWords(template, words)).toEqual({
    id: 'Memory',
    settings: [{ key: 'memory', label: 'Mémoire', group: 'Game', default: 4096, help: 'New' }],
  })
  expect(groupTitle('Game', words)).toBe('Jeu')
  // English needs no list.
  expect(gameWords(template)).toBe(template)
  expect(groupTitle('Game')).toBe('Game')
})
