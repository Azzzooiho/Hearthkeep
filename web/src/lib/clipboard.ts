// SPDX-License-Identifier: AGPL-3.0-or-later

/**
 * Copies text. Browsers offer the clipboard API only on https and
 * localhost, and most panels are opened as http://192.168…, so fall back to
 * the older way.
 */
export async function copyText(text: string): Promise<boolean> {
  try {
    if (navigator.clipboard) {
      await navigator.clipboard.writeText(text)
      return true
    }
  } catch {
    // Not allowed: try the older way.
  }
  const el = document.createElement('textarea')
  el.value = text
  el.readOnly = true
  el.style.position = 'fixed'
  el.style.opacity = '0'
  const before = document.activeElement
  // Inside an open dialog, only elements of that dialog can be focused.
  const parent = (before?.closest('dialog') as HTMLElement | null) ?? document.body
  parent.appendChild(el)
  el.focus()
  el.select()
  try {
    return document.execCommand('copy')
  } catch {
    return false
  } finally {
    el.remove()
    if (before instanceof HTMLElement) before.focus()
  }
}
