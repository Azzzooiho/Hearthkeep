// SPDX-License-Identifier: AGPL-3.0-or-later
/// <reference types="node" />
import { readFileSync } from 'node:fs'
import { expect, test } from 'vitest'
import { accentFor, backgrounds, contrast, readable } from './accent'
import { icons } from './look'
import { banners, sceneUrl } from './scenes'

test('any color becomes readable in both themes, and a good one stays', () => {
  expect(contrast('#000000', '#ffffff')).toBeCloseTo(21)
  const steps = ['00', '40', '80', 'c0', 'ff']
  for (const r of steps)
    for (const g of steps)
      for (const b of steps)
        for (const dark of [false, true]) {
          const { accent, on } = accentFor(`#${r}${g}${b}`, dark)
          for (const bg of backgrounds[dark ? 'dark' : 'light'])
            expect(contrast(accent, bg), `${r}${g}${b} as ${accent} on ${bg}`).toBeGreaterThanOrEqual(readable)
          expect(contrast(on, accent), `${on} on ${accent}`).toBeGreaterThanOrEqual(readable)
        }
  expect(accentFor('#7a2d10', false).accent).toBe('#7a2d10')
  expect(accentFor('nonsense', false).accent).toMatch(/^#[0-9a-f]{6}$/)
})

test('the backgrounds are the ones in index.css', () => {
  const css = readFileSync('src/index.css', 'utf8')
  for (const c of [...backgrounds.light, ...backgrounds.dark]) expect(css).toContain(c)
})

test('the server knows the same pictures, and every scene draws', () => {
  const go = readFileSync('../internal/controller/templates/look.go', 'utf8')
  const list = (name: string) =>
    [...(new RegExp(`${name}\\s+= \\[\\]string\\{(.*)\\}`).exec(go)?.[1] ?? '').matchAll(/"(\w+)"/g)].map((m) => m[1])
  expect(list('LookBanners')).toEqual([...banners])
  expect(list('LookIcons')).toEqual(Object.keys(icons))
  for (const b of banners) {
    const svg = decodeURIComponent(sceneUrl(b).split(',').slice(1).join(','))
    expect(svg).not.toMatch(/NaN|undefined/)
    expect(new DOMParser().parseFromString(svg, 'image/svg+xml').querySelector('parsererror')).toBeNull()
  }
})
