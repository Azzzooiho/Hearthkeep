// SPDX-License-Identifier: AGPL-3.0-or-later
import { t } from './i18n'

type Unit = 'count' | 'seconds' | 'meters' | 'hearts'

const number = (n: number, digits = 0) => new Intl.NumberFormat('en', { maximumFractionDigits: digits }).format(n)

/** A number from the leaderboards the way people say it. */
export function statValue(v: number, unit: Unit): string {
  if (unit === 'seconds') {
    const minutes = Math.floor(v / 60)
    if (minutes < 60) return t('leaderboards:minutes', { minutes })
    return t('leaderboards:hours', { hours: number(v / 3600, v < 36_000 ? 1 : 0) })
  }
  if (unit === 'meters')
    return v < 1000
      ? t('leaderboards:meters', { meters: number(v) })
      : t('leaderboards:kilometers', { kilometers: number(v / 1000, v < 100_000 ? 1 : 0) })
  if (unit === 'hearts') return t('leaderboards:hearts', { count: v, hearts: number(v) })
  return number(v)
}

/** "minecraft:deepslate_diamond_ore" as "Deepslate diamond ore". */
export function thingName(id: string): string {
  const s = id.replace(/^[^:]*:/, '').replaceAll('_', ' ')
  return s.charAt(0).toUpperCase() + s.slice(1)
}

/** Where the face of a Java account is. Only they have skins we can fetch. */
export const faceOf = (id: string, account?: string) =>
  account && account[14] === '4' ? `/api/v1/instances/${encodeURIComponent(id)}/faces/${account}` : undefined
