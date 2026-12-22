// SPDX-License-Identifier: AGPL-3.0-or-later
import { useSyncExternalStore } from 'react'

export type Theme = 'system' | 'light' | 'dark'

const KEY = 'hearthkeep.theme' // also in public/theme.js
const listeners = new Set<() => void>()
const systemDark = () => window.matchMedia?.('(prefers-color-scheme: dark)')

export function getTheme(): Theme {
  const t = document.documentElement.dataset.theme
  return t === 'light' || t === 'dark' ? t : 'system'
}

/** Applies a theme on this device and remembers it. */
export function setTheme(t: Theme) {
  if (t === 'system') delete document.documentElement.dataset.theme
  else document.documentElement.dataset.theme = t
  try {
    if (t === 'system') localStorage.removeItem(KEY)
    else localStorage.setItem(KEY, t)
  } catch {
    // Storage is off: the choice lasts until the page is closed.
  }
  syncBar()
  listeners.forEach((f) => f())
}

export function isDark(): boolean {
  const t = getTheme()
  return t === 'dark' || (t === 'system' && !!systemDark()?.matches)
}

/** Colours the phone's status bar like the page. */
export function syncBar() {
  document.querySelectorAll<HTMLMetaElement>('meta[name="theme-color"]').forEach((m) => {
    const dark = getTheme() === 'system' ? !!m.media.includes('dark') : isDark()
    m.content = dark ? '#16120f' : '#faf7f4'
  })
}

function subscribe(f: () => void) {
  const q = systemDark()
  listeners.add(f)
  q?.addEventListener('change', f)
  return () => {
    listeners.delete(f)
    q?.removeEventListener('change', f)
  }
}

export const useTheme = () => useSyncExternalStore(subscribe, getTheme)
export const useDark = () => useSyncExternalStore(subscribe, isDark)
