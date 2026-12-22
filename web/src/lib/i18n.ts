// SPDX-License-Identifier: AGPL-3.0-or-later
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'

// Every word the panel shows lives in src/locales/<language>/<area>.json.
// They are part of the bundle, so text is there from the first paint and t()
// also works outside components. Changing the language reloads the page.
const files = import.meta.glob<Record<string, unknown>>('../locales/*/*.json', { eager: true, import: 'default' })

const resources: Record<string, Record<string, Record<string, unknown>>> = {}
for (const [path, words] of Object.entries(files)) {
  if (path.endsWith('/templates.json')) continue // see games.ts
  const [, language = '', area = ''] = /([^/]+)\/([^/]+)\.json$/.exec(path) ?? []
  ;(resources[language] ??= {})[area] = words
}

export const languages = Object.keys(resources)

function chosenLanguage(): string {
  let saved: string | null = null
  try {
    saved = localStorage.getItem('hearthkeep-language')
  } catch {
    // Storage can be blocked; the browser's language is good enough.
  }
  const wanted = [saved, ...navigator.languages].filter((l): l is string => !!l)
  for (const l of wanted) {
    const found = languages.find((have) => have === l || have === l.split('-')[0])
    if (found) return found
  }
  return 'en'
}

void i18next.use(initReactI18next).init({
  resources,
  lng: chosenLanguage(),
  fallbackLng: 'en',
  defaultNS: 'common',
  ns: Object.keys(resources.en ?? {}),
  initAsync: false,
  interpolation: { escapeValue: false }, // React escapes already
  returnNull: false,
})
document.documentElement.lang = i18next.language

export const i18nLanguage = () => i18next.language

/** Optional parts of a sentence are often `cond && text`: show nothing for false. */
export function tidy(values: Record<string, unknown> = {}): Record<string, unknown> {
  return Object.fromEntries(Object.entries(values).map(([k, v]) => [k, v === false || v == null ? '' : v]))
}

/** The words for a key such as "worlds:inUse", with values filled in. */
export function t(key: string, values?: Record<string, unknown>): string {
  return i18next.t(key, tidy(values))
}

/** Whether there are words for a key, in the reader's language or English. */
export function known(key: string): boolean {
  return i18next.exists(key)
}
