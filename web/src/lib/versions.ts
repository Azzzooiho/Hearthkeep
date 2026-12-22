// SPDX-License-Identifier: AGPL-3.0-or-later
import type { GameVersion, ModCheck, VersionCheck } from '../api/instances'

/** What a server type's add-ons are called. */
export const addonWord = (flavor: string) => (flavor === 'paper' || flavor === 'purpur' ? 'plugins' : 'mods')

export function filterVersions(all: GameVersion[], search: string, experimental: boolean) {
  const q = search.trim().toLowerCase()
  return all.filter(
    (v) => (experimental || !v.experimental) && (!q || (v.label ?? '').toLowerCase().includes(q) || v.id.includes(q)),
  )
}

/** Groups versions by major release, keeping their order. */
export function groupVersions(list: GameVersion[]) {
  const out: { group: string; versions: GameVersion[] }[] = []
  const at = new Map<string, GameVersion[]>()
  for (const v of list) {
    const g = v.group ?? ''
    const cur = at.get(g)
    if (cur) cur.push(v)
    else {
      const versions = [v]
      at.set(g, versions)
      out.push({ group: g, versions })
    }
  }
  return out
}

export interface CheckSummary {
  total: number
  works: number
  updates: ModCheck[]
  added: ModCheck[]
  missing: ModCheck[]
  unknown: ModCheck[]
  unused: ModCheck[]
}

export function summarize(c: VersionCheck): CheckSummary {
  const by = (s: ModCheck['status']) => c.mods.filter((m) => m.status === s)
  return {
    total: c.mods.filter((m) => m.file).length,
    works: by('works').length,
    updates: by('update'),
    added: by('new'),
    // One that is already off cannot stop working.
    missing: by('missing').filter((m) => m.enabled),
    unknown: by('unknown'),
    unused: by('unused'),
  }
}

export const versionName = (v: VersionCheck['to']) => [v.flavorName, v.version].filter(Boolean).join(' ')
