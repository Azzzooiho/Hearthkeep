// SPDX-License-Identifier: AGPL-3.0-or-later
import { i18nLanguage } from './i18n'

// Texts of games (setting names, help, start steps, known problems) come
// from their templates in English. A translation is looked up by the whole
// English text in src/locales/<language>/templates.json; src/locales/templates.json
// lists every text of the built-in games. Without one, English is shown.
// Names of games and servers stay as they are.
const files = import.meta.glob<Record<string, string>>('../locales/*/templates.json', {
  eager: true,
  import: 'default',
})

const fields = new Set(['label', 'help', 'summary', 'description', 'instructions', 'title', 'fix', 'message', 'note'])

/** Translates the game texts in an answer of the server. */
export function gameWords<T>(data: T, words = files[`../locales/${i18nLanguage()}/templates.json`]): T {
  if (!words) return data
  const walk = (v: unknown): unknown => {
    if (Array.isArray(v)) return v.map(walk)
    if (!v || typeof v !== 'object') return v
    return Object.fromEntries(
      Object.entries(v).map(([k, x]) => [k, typeof x === 'string' ? (fields.has(k) ? (words[x] ?? x) : x) : walk(x)]),
    )
  }
  return walk(data) as T
}

/** The heading of a group of settings. Its English name is also its identity. */
export function groupTitle(group: string, words = files[`../locales/${i18nLanguage()}/templates.json`]): string {
  return words?.[group] ?? group
}
