// SPDX-License-Identifier: AGPL-3.0-or-later
import type { Memory, SeasonDetail } from '../api/seasons'
import { t } from './i18n'

const text = (v: unknown) => (typeof v === 'string' || typeof v === 'number' ? String(v) : '')

/** What happened: someone's own words, or the panel's for moments it found. */
export function memoryTitle(m: Memory): string {
  if (m.title) return m.title
  const d = m.data
  const player = text(d.player)
  switch (m.kind) {
    case 'first':
      return t(`memories:first_${text(d.what)}`, { player })
    case 'played':
      return t('memories:played', { player, hours: text(d.hours) })
    case 'joined':
      return t('memories:joined', { player })
    case 'race':
      return t('memories:race', { player, track: text(d.track) })
    case 'title':
      return t('memories:champion', { player, name: text(d.name) })
    default:
      return t('memories:seasonEnded', { name: text(d.name) || t('seasons:season', { n: text(d.number) }) })
  }
}

/** The month a memory belongs to, as a heading. */
export const monthOf = (at: string) => new Date(at).toLocaleDateString(undefined, { month: 'long', year: 'numeric' })

export const dayOf = (at: string) => new Date(at).toLocaleDateString(undefined, { dateStyle: 'medium' })

/** A date for a date field, in this place's time. */
export function dateField(at: string | Date): string {
  const d = new Date(at)
  return [d.getFullYear(), d.getMonth() + 1, d.getDate()].map((n) => String(n).padStart(2, '0')).join('-')
}

export const seasonTitle = (s: Pick<SeasonDetail, 'number' | 'name'>) => s.name || t('seasons:season', { n: s.number })
