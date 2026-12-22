// SPDX-License-Identifier: AGPL-3.0-or-later
// Lets browsers install the panel as an app, and says so when the panel
// cannot be reached. It stores two files and nothing else: no page of the
// panel and no answer of its API is ever kept on the device.
const CACHE = 'hearthkeep-offline-1'
const FILES = ['/offline.html', '/icon-192.png']

self.addEventListener('install', (e) => {
  e.waitUntil(caches.open(CACHE).then((c) => c.addAll(FILES)))
  self.skipWaiting()
})

self.addEventListener('activate', (e) => {
  e.waitUntil(
    caches
      .keys()
      .then((keys) => Promise.all(keys.filter((k) => k !== CACHE).map((k) => caches.delete(k))))
      .then(() => self.clients.claim()),
  )
})

self.addEventListener('fetch', (e) => {
  const url = new URL(e.request.url)
  if (e.request.method !== 'GET' || url.origin !== self.location.origin) return
  if (e.request.mode === 'navigate' && !url.pathname.startsWith('/api/')) {
    e.respondWith(fetch(e.request).catch(() => caches.match('/offline.html')))
  }
})
