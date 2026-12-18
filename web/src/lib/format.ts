// SPDX-License-Identifier: AGPL-3.0-or-later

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

/** Percentage of used = total - free, 0..100. */
export function usedPercent(total: number, free: number): number {
  if (total <= 0) return 0
  return Math.min(100, Math.max(0, ((total - free) / total) * 100))
}
