// SPDX-License-Identifier: AGPL-3.0-or-later

/** Splits a comma-separated ID list, dropping empty and repeated IDs. */
export function parseModIds(v: unknown): string[] {
  const out: string[] = []
  for (const part of String(v ?? '').split(',')) {
    const id = part.trim()
    if (id && !out.includes(id)) out.push(id)
  }
  return out
}

/** Image hosts the panel's Content-Security-Policy allows for mod icons. */
const iconHosts = ['cdn.modrinth.com', 'hangarcdn.papermc.io', 'media.forgecdn.net']

/** The icon URL if the browser may load it, else undefined. */
export function modIcon(url: string | undefined): string | undefined {
  if (!url) return undefined
  try {
    const u = new URL(url)
    return u.protocol === 'https:' && iconHosts.includes(u.hostname) ? url : undefined
  } catch {
    return undefined
  }
}
