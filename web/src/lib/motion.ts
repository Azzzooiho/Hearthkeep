// SPDX-License-Identifier: AGPL-3.0-or-later

/** Marks the page while its tab is hidden, so that CSS pauses every animation. */
export function pauseWhenHidden() {
  const mark = () => document.documentElement.classList.toggle('tab-hidden', document.hidden)
  document.addEventListener('visibilitychange', mark)
  mark()
}
