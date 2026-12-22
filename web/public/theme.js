// SPDX-License-Identifier: AGPL-3.0-or-later
// Runs before the page is drawn, so a chosen theme does not flash. The
// content security policy forbids inline scripts. See src/lib/theme.ts.
try {
  var t = localStorage.getItem('hearthkeep.theme')
  if (t === 'light' || t === 'dark') document.documentElement.dataset.theme = t
} catch {
  // No storage: follow the system.
}
