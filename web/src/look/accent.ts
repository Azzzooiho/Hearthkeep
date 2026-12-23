// SPDX-License-Identifier: AGPL-3.0-or-later

type RGB = [number, number, number]

const parse = (hex: string): RGB => [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16)) as RGB
const format = (c: RGB) => '#' + c.map((v) => Math.round(v).toString(16).padStart(2, '0')).join('')

function luminance(c: RGB) {
  const [r, g, b] = c.map((v) => {
    const s = v / 255
    return s <= 0.04045 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4
  }) as RGB
  return 0.2126 * r + 0.7152 * g + 0.0722 * b
}

/** WCAG contrast between two colours, from 1 to 21. */
export function contrast(a: string, b: string) {
  const x = luminance(parse(a))
  const y = luminance(parse(b))
  return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05)
}

/** The backgrounds an accent has to stand out from; see index.css. */
export const backgrounds = {
  light: ['#f8eedd', '#fffaf1', '#f3e5cd'],
  dark: ['#1a0e0a', '#28160f', '#3a2117'],
}

/** WCAG AA for normal text. */
export const readable = 4.5

/** The nearest shade of a colour that can be read as text, and what to write on it. */
export function accentFor(hex: string, dark: boolean) {
  const base = parse(/^#[0-9a-f]{6}$/i.test(hex) ? hex : '#b84f17')
  const target = dark ? 255 : 0
  const against = backgrounds[dark ? 'dark' : 'light']
  let accent = format(base)
  for (let i = 1; i <= 50 && against.some((b) => contrast(accent, b) < readable); i++) {
    accent = format(base.map((v) => v + ((target - v) * i) / 50) as RGB)
  }
  return { accent, on: contrast(accent, '#ffffff') >= contrast(accent, '#1a0e0a') ? '#ffffff' : '#1a0e0a' }
}
