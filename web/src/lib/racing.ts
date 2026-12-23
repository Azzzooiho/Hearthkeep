// SPDX-License-Identifier: AGPL-3.0-or-later
import type { Plan, RaceKind, Seat, WeekendInfo } from '../api/racing'
import { known, t } from './i18n'

/** 83456 is "1:23.456"; races over an hour get hours too. */
export function lapTime(ms: number): string {
  if (!ms) return '–'
  const h = Math.floor(ms / 3_600_000)
  const m = Math.floor(ms / 60_000) % 60
  const s = ((ms % 60_000) / 1000).toFixed(3).padStart(6, '0')
  return h ? `${h}:${String(m).padStart(2, '0')}:${s}` : `${m}:${s}`
}

/** A short time such as a sector or a gap: "32.104" or "1:02.300". */
export const shortTime = (ms: number) => (ms < 60_000 ? (ms / 1000).toFixed(3) : lapTime(ms))

export const sessionName = (kind: string) => t(`races:kind_${kind as RaceKind}`)

export const trackLabel = (track: string, layout: string) => (layout ? `${track} · ${layout}` : track)

/** Words for one of the games' codes, or the code itself made readable. */
export function gameWord(prefix: 'penalty' | 'reason', code: string, value = 0): string {
  const [, name = code, inName] = /^(.*?)(?:_([0-9]+))?$/.exec(code) ?? []
  const n = inName ?? (name === 'PostRaceTime' && value ? value : 0)
  const key = prefix === 'penalty' ? `races:penalty_${name}` : `races:reason_${name}`
  const words = known(key) ? t(key) : name.replace(/_/g, ' ').replace(/([a-z])([A-Z])/g, '$1 $2')
  return n ? t('races:seconds', { words, n }) : words
}

export const emptySeat: Seat = { model: '', skin: '', driverName: '', team: '', guid: '', ballast: 0, restrictor: 0 }

/** How many seats each car has. */
export function seatsOf(grid: Seat[]): Record<string, number> {
  const out: Record<string, number> = {}
  for (const s of grid) out[s.model] = (out[s.model] ?? 0) + 1
  return out
}

/** Gives a car more or fewer seats. Free seats go first, then the last ones. */
export function setSeats(grid: Seat[], model: string, count: number): Seat[] {
  const out = [...grid]
  let have = out.filter((s) => s.model === model).length
  for (; have < count; have++) out.push({ ...emptySeat, model })
  for (; have > count; have--) {
    let i = out.findLastIndex((s) => s.model === model && !s.guid && !s.driverName)
    if (i < 0) i = out.findLastIndex((s) => s.model === model)
    out.splice(i, 1)
  }
  return out
}

/** Changes one option. A race goes by laps or by minutes, not both. */
export function setValue(plan: Plan, field: string, value: string): Plan {
  const values = { ...plan.values, [field]: value }
  if (value !== '0' && field === 'race_laps' && 'race_minutes' in values) values.race_minutes = '0'
  if (value !== '0' && field === 'race_minutes' && 'race_laps' in values) values.race_laps = '0'
  return { ...plan, values }
}

/** The pit boxes of the chosen track; 0 when it is not known. */
export function pitsOf(info: WeekendInfo, plan: Plan): number {
  const track = info.tracks.find((x) => x.id === plan.track)
  return track?.layouts.find((l) => l.id === (plan.layout ?? ''))?.pits ?? 0
}
