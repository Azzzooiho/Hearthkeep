// SPDX-License-Identifier: AGPL-3.0-or-later
import { t } from './i18n'

/** Format a byte count with binary units, e.g. 1.5 GiB. */
export function formatBytes(n: number, digits = 1): string {
  if (!Number.isFinite(n) || n < 0) return '–'
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB']
  let i = 0
  let v = n
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024
    i++
  }
  return `${i === 0 ? v : v.toFixed(digits)} ${units[i]}`
}

/** Memory that is shown live: fine enough steps to see it move, e.g. 1.52 GiB. */
export function formatLiveBytes(n: number): string {
  return formatBytes(n, n >= 1024 ** 3 ? 2 : 0)
}

/** Memory the way people say it: 4096 is "4 GB". */
export function formatMiB(mib: number): string {
  return mib < 1024 ? `${mib} MB` : `${Math.round((mib / 1024) * 10) / 10} GB`
}

/** The same for bytes: 2.5 GB, 700 MB. */
export function formatMemory(bytes: number): string {
  const mib = Math.round(bytes / 1024 ** 2)
  return formatMiB(mib >= 1000 && mib < 1024 ? 1024 : mib)
}

/** Percentage of used = total - free, 0..100. */
export function usedPercent(total: number, free: number): number {
  if (total <= 0) return 0
  return Math.min(100, Math.max(0, ((total - free) / total) * 100))
}

const units: [Intl.RelativeTimeFormatUnit, number][] = [
  ['year', 31_536_000],
  ['month', 2_592_000],
  ['day', 86_400],
  ['hour', 3600],
  ['minute', 60],
]

/** A time in the past in words, such as "2 hours ago". */
export function timeAgo(at: string, now = Date.now()): string {
  const s = Math.max(0, (now - new Date(at).getTime()) / 1000)
  const f = new Intl.RelativeTimeFormat('en', { numeric: 'auto' })
  for (const [unit, len] of units) if (s >= len) return f.format(-Math.floor(s / len), unit)
  return t('format:justNow')
}
