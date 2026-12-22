// SPDX-License-Identifier: AGPL-3.0-or-later
import type { Instance } from '../api/instances'
import { t } from '../lib/i18n'
import type { SceneProps } from './Room'

const colors = ['#a63d2b', '#2f6f6a', '#8a5a1f', '#5b4a8a', '#3f6b35', '#9a3f63', '#345f8c', '#7a4b2e']

/** The same name always gets the same colour. */
export function colorOf(name: string): string {
  let n = 0
  for (const c of name) n = (n * 31 + c.codePointAt(0)!) >>> 0
  return colors[n % colors.length] as string
}

const awake = (i: Instance) => i.state === 'running'
const list = (names: string[]) =>
  new Intl.ListFormat(document.documentElement.lang || 'en', { type: 'conjunction' }).format(names)

/** Turns the servers into what the scene shows and what is written beside it. */
export function gathering(servers: Instance[]): SceneProps & { title: string; text: string } {
  const up = servers.filter(awake)
  const waking = servers.some((s) => s.state === 'starting')
  const players = up.reduce((n, s) => n + (s.players?.online ?? 0), 0)
  // Some games tell only how many are playing, not who.
  const friends = up
    .flatMap((s) => {
      const names = s.players?.names ?? []
      const rest = Math.max(0, (s.players?.online ?? 0) - names.length)
      return [
        ...names.map((name) => ({ key: s.id + name, letter: [...name][0]!.toUpperCase(), color: colorOf(name) })),
        ...Array.from({ length: rest }, (_, i) => ({ key: `${s.id}#${i}`, letter: '', color: colorOf(`${s.id}${i}`) })),
      ]
    })
    .slice(0, 12)
  const fire = up.length ? Math.min(1, 0.24 + players * 0.11) : waking ? 0.12 : 0.03

  let title: string
  if (players > 0) title = t('hearth:friendsByTheFire', { count: players })
  else if (up.length) title = t('hearth:aSmallFlame')
  else if (waking) title = t('hearth:catching')
  else title = t('hearth:embers')

  const lines = up
    .filter((s) => (s.players?.online ?? 0) > 0)
    .map((s) => {
      const names = s.players?.names ?? []
      const more = (s.players?.online ?? 0) - names.length
      return names.length && more <= 0 && names.length <= 4
        ? t('hearth:areIn', { count: names.length, names: list(names), server: s.name })
        : t('hearth:friendsIn', { count: s.players!.online, server: s.name })
    })
  let text: string
  if (lines.length) text = lines.join(' ')
  else if (up.length) text = t('hearth:awakeAndEmpty', { count: up.length, names: list(up.map((s) => s.name)) })
  else if (waking) text = t('hearth:someoneIsWaking')
  else if (servers.length) text = t('hearth:allResting')
  else text = t('hearth:noServers')

  return {
    fire,
    friends,
    servers: servers.slice(0, 6).map((s) => ({
      id: s.id,
      state: awake(s) ? 'awake' : s.state === 'starting' ? 'waking' : 'resting',
    })),
    title,
    text,
  }
}
