// SPDX-License-Identifier: AGPL-3.0-or-later
import ts from 'typescript'
import { t } from '../lib/i18n'

const sources = import.meta.glob<string>('../**/*.{ts,tsx}', { eager: true, query: '?raw', import: 'default' })
const locales = import.meta.glob<Record<string, string>>('./*/*.json', { eager: true, import: 'default' })
const code = Object.entries(sources).filter(([f]) => !/\.test\.|\/test\/|schema\.d|vite-env/.test(f))

const english: Record<string, string> = {}
for (const [path, words] of Object.entries(locales)) {
  const m = /\.\/en\/(.+)\.json$/.exec(path)
  if (m) for (const [k, v] of Object.entries(words)) english[`${m[1]}:${k}`] = v
}
const has = (key: string) => key in english || `${key}_other` in english

const shown = new Set(['label', 'title', 'hint', 'placeholder', 'aria-label', 'alt', 'confirmLabel', 'description'])
const isWords = (s: string) => /[A-Za-z]{3,}/.test(s) && !/^(https?:|\/)/.test(s.trim())

/** Text a person would read that is written straight into a component. */
function hardCoded(file: string, text: string): string[] {
  const src = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX)
  const found: string[] = []
  const visit = (n: ts.Node) => {
    const at = () => `${file}:${src.getLineAndCharacterOfPosition(n.getStart()).line + 1}`
    if (ts.isJsxText(n) && isWords(n.text)) found.push(`${at()} ${n.text.trim()}`)
    if (ts.isJsxAttribute(n) && shown.has(n.name.getText()) && n.initializer) {
      const v = n.initializer
      if (ts.isStringLiteral(v) && isWords(v.text)) found.push(`${at()} ${v.text}`)
    }
    // Sentences in ordinary code: several words, starting with a capital.
    if (ts.isStringLiteral(n) && /^[A-Z][a-z']+ [a-z]+/.test(n.text)) found.push(`${at()} ${n.text}`)
    ts.forEachChild(n, visit)
  }
  visit(src)
  return found
}

test('no words are written into the code', () => {
  // The room is a drawing made of numbers; it has no words.
  const written = code.filter(([f]) => !f.endsWith('/roomArt.ts'))
  expect(written.flatMap(([f, text]) => hardCoded(f, text)).join('\n')).toBe('')
})

test('every key used in the code exists, and every key is used', () => {
  const used = new Set<string>()
  for (const [, text] of code) for (const m of text.matchAll(/['"`]([a-z]\w*:\w+)['"`]/gi)) used.add(m[1] ?? '')
  const areas = new Set(Object.keys(english).map((k) => k.split(':')[0]))
  expect([...used].filter((k) => areas.has(k.split(':')[0]) && !has(k))).toEqual([])
  // Keys ending in "_" plus a code are looked up by that code (see byCode).
  const families = [
    ...code
      .map(([, text]) => text)
      .join('\n')
      .matchAll(/`([a-z]\w*:\w+_)\$\{/gi),
  ].map((m) => m[1] ?? '')
  // The server's messages are looked up by code; a Go test checks those.
  const plain = Object.keys(english)
    .filter((k) => !k.startsWith('server:'))
    .map((k) => k.replace(/_(one|other)$/, ''))
  expect(plain.filter((k) => !used.has(k) && !families.some((f) => k.startsWith(f)))).toEqual([])
})

test('other languages have no unknown keys and keep the values', () => {
  const values = (s: string) => [...s.matchAll(/\{\{(\w+)\}\}/g)].map((m) => m[1]).sort()
  const wrong: string[] = []
  for (const [path, words] of Object.entries(locales)) {
    const [, lang, area] = /\.\/(.+)\/(.+)\.json$/.exec(path) ?? []
    if (lang === 'en') continue
    for (const [k, v] of Object.entries(words)) {
      const en = english[`${area}:${k}`] ?? english[`${area}:${k.replace(/_\w+$/, '_other')}`]
      if (!en || values(en).join() !== values(v).join()) wrong.push(`${lang} ${area}:${k}`)
    }
  }
  expect(wrong).toEqual([])
})

test('a missing part of a sentence leaves no trace', () => {
  expect(t('settings:saved', { restart: false, update: undefined })).toBe('Saved.')
})
