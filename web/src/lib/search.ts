// SPDX-License-Identifier: AGPL-3.0-or-later

/**
 * How well a result fits, or 0 when it does not. Every word must appear in
 * the label or the context (such as the server's name); a match at the
 * start of the label counts most.
 */
export function score(query: string, label: string, context = ''): number {
  const l = label.toLowerCase()
  const all = `${l} ${context.toLowerCase()}`
  const words = query.toLowerCase().split(/\s+/).filter(Boolean)
  if (!words.length || !words.every((w) => all.includes(w))) return 0
  let n = 1
  for (const w of words) {
    if (l === w) n += 8
    else if (l.startsWith(w)) n += 5
    else if (l.includes(` ${w}`)) n += 3
    else if (l.includes(w)) n += 2
  }
  // Short labels first: "Settings" before "Allow cheats in settings".
  return n + 1 / (1 + l.length)
}
