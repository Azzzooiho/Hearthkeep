// SPDX-License-Identifier: AGPL-3.0-or-later
import type { Cause, LagReport } from '../api/performance'
import { known, t } from './i18n'
import { thingName } from './stats'

/** A dimension's name, from "minecraft:the_nether" or Paper's "world_nether". */
export function dimensionName(world = ''): string {
  if (world.endsWith('nether')) return t('gamerules:nether')
  if (world.endsWith('the_end')) return t('gamerules:end')
  return t('gamerules:overworld')
}

const values = (c: Cause) => ({
  what: c.kind === 'crowd' ? thingName(c.what ?? '') : (c.what ?? ''),
  count: c.count ?? 0,
  x: String(c.x ?? 0),
  z: String(c.z ?? 0),
  world: dimensionName(c.world),
})

/** A cause of lag as one sentence, and what helps. */
export function causeWords(c: Cause): { title: string; fix: string } {
  const kind = known(`performance:cause_${c.kind}`) ? c.kind : 'unknown'
  return { title: t(`performance:cause_${kind}`, values(c)), fix: t(`performance:fix_${kind}`, values(c)) }
}

/** Causes that a smaller busy area around players helps against. */
export const areaKinds = ['crowd', 'entities', 'villagers', 'blocks', 'fluids', 'blockentities', 'redstone', 'spawning']

/** The next smaller simulation distance worth trying, or undefined. */
export const lowerDistance = (now: unknown): number | undefined =>
  typeof now === 'number' && now > 5 ? Math.max(5, now - 3) : undefined

export const verdictTone = { ok: 'text-ok', slow: 'text-warn', bad: 'text-danger' } as const

/** Where the slowness comes from: the server, the machine or a connection. */
export function verdictWords(r: LagReport): { title: string; body: string } {
  const major = r.causes.filter((c) => c.major)
  const outside = ['host', 'steal']
  if (r.verdict === 'ok')
    return major.some((c) => c.kind === 'ping')
      ? { title: t('performance:okPing'), body: t('performance:okPingBody') }
      : { title: t('performance:ok'), body: t('performance:okBody') }
  const title = r.verdict === 'bad' ? t('performance:bad') : t('performance:slow')
  if (!r.clear) return { title, body: t('performance:unclear') }
  if (major.length && outside.includes(major[0]!.kind)) return { title, body: t('performance:fromTheMachine') }
  return { title, body: t('performance:fromTheServer') }
}
