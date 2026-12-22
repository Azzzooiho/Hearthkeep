// SPDX-License-Identifier: AGPL-3.0-or-later
import type { Gamerule, GameruleChange, GameruleSet } from '../api/gamerules'
import { known, t } from './i18n'

export type Value = boolean | number

/** A rule as the page shows it: in one dimension, or in all of them. */
export interface Row {
  name: string
  group: Gamerule['group']
  title: string
  help: string
  value: Value
  standard?: Value
  waiting: boolean
  /** The dimensions a change applies to. */
  dimensions: string[]
  /** The value is not the same in all of them. */
  differs: boolean
  changed: boolean
}

export const valueOf = (r: Gamerule): Value => r.enabled ?? r.number ?? 0
const standardOf = (r: Gamerule): Value | undefined => r.defaultEnabled ?? r.defaultNumber

/** The rules of one dimension, or of all when `dimension` is ''. */
export function rows(sets: GameruleSet[], dimension: string): Row[] {
  const picked = dimension ? sets.filter((s) => s.dimension === dimension) : sets
  const out = new Map<string, Row>()
  for (const s of picked)
    for (const r of s.rules) {
      const value = valueOf(r)
      const standard = standardOf(r)
      const changed = standard !== undefined && value !== standard
      const row = out.get(r.name)
      if (row) {
        row.dimensions.push(s.dimension)
        row.differs ||= value !== row.value
        row.waiting ||= r.waiting
        row.changed ||= changed
        continue
      }
      out.set(r.name, {
        name: r.name,
        group: r.group,
        title: r.words ? t(`gamerules:name_${r.words}`) : r.name,
        // Many rules need no more words than their name.
        help: r.words && known(`gamerules:help_${r.words}`) ? t(`gamerules:help_${r.words}`) : '',
        value,
        standard,
        waiting: r.waiting,
        dimensions: [s.dimension],
        differs: false,
        changed,
      })
    }
  return [...out.values()]
}

/** The changes that give a rule a value everywhere the row stands for. */
export const changesFor = (row: Row, value: Value): GameruleChange[] =>
  row.dimensions.map((dimension) => ({
    ...(dimension && { dimension }),
    rule: row.name,
    ...(typeof value === 'boolean' ? { enabled: value } : { number: value }),
  }))
