// SPDX-License-Identifier: AGPL-3.0-or-later
// The locked-off frame has no storage, and BlueMap's page needs it to start.
// This one forgets everything when the page is closed.
;(() => {
  const kept = new Map()
  const storage = {
    getItem: (k) => (kept.has(String(k)) ? kept.get(String(k)) : null),
    setItem: (k, v) => void kept.set(String(k), String(v)),
    removeItem: (k) => void kept.delete(String(k)),
    clear: () => kept.clear(),
    key: (i) => [...kept.keys()][i] ?? null,
    get length() {
      return kept.size
    },
  }
  Object.defineProperty(window, 'localStorage', { value: storage, configurable: true })
})()
