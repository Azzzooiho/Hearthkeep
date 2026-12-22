// SPDX-License-Identifier: AGPL-3.0-or-later
import { useSyncExternalStore } from 'react'
import { t } from './i18n'

/** Chrome's offer to install the page as an app; not in TypeScript's types. */
interface InstallEvent extends Event {
  prompt: () => Promise<{ outcome: 'accepted' | 'dismissed' }>
}

let offer: InstallEvent | null = null
const listeners = new Set<() => void>()
const set = (e: InstallEvent | null) => {
  offer = e
  listeners.forEach((f) => f())
}

/** Listens for the install offer and registers the service worker. */
export function setUpApp() {
  window.addEventListener('beforeinstallprompt', (e) => {
    e.preventDefault() // shown on the account page instead
    set(e as InstallEvent)
  })
  window.addEventListener('appinstalled', () => set(null))
  // Browsers offer service workers only over HTTPS (and on localhost).
  if (import.meta.env.PROD && 'serviceWorker' in navigator) {
    navigator.serviceWorker.register('/sw.js').catch((e: unknown) => console.warn(t('install:serviceWorker'), e))
  }
}

export function useInstallOffer() {
  return useSyncExternalStore(
    (f) => {
      listeners.add(f)
      return () => listeners.delete(f)
    },
    () => offer,
  )
}

export async function install(e: InstallEvent) {
  await e.prompt()
  set(null) // an offer works once
}

export type InstallWay = 'installed' | 'ios' | 'insecure' | 'menu'

/** How this device can get the app, when the browser makes no offer. */
export function installWay(): InstallWay {
  const nav = navigator as Navigator & { standalone?: boolean }
  if (nav.standalone || window.matchMedia?.('(display-mode: standalone)').matches) return 'installed'
  // iPads say they are Macs, but Macs have no touch screen.
  if (/iPhone|iPad|iPod/.test(nav.userAgent) || (/Macintosh/.test(nav.userAgent) && nav.maxTouchPoints > 1))
    return 'ios'
  return window.isSecureContext ? 'menu' : 'insecure'
}
