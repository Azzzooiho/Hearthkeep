// SPDX-License-Identifier: AGPL-3.0-or-later
import clsx from 'clsx'
import type { StateTone } from '../lib/instances'
import './lantern.css'

/**
 * The lantern a server has on the mantelpiece of the home page, small: lit
 * while it is awake, dark while it rests. The state is always written next to
 * it.
 */
export function Lantern({ tone, className = 'h-6 w-5' }: { tone: StateTone; className?: string }) {
  return (
    <svg viewBox="-20 -66 40 68" className={clsx('lantern shrink-0', className)} data-tone={tone} aria-hidden>
      <path d="M-9-58a9 7 0 0 1 18 0" fill="none" stroke="currentColor" strokeWidth="4" />
      <path d="M-18-46 0-59l18 13Z" fill="currentColor" />
      <rect className="pane" x="-14" y="-47" width="28" height="40" />
      <path className="wick" d="M0-12c-7 0-10-6-7-12s6-7 6-14c5 5 10 9 10 16s-3 10-9 10Z" />
      <path d="M-14-46v38M14-46v38" stroke="currentColor" strokeWidth="4" />
      <rect x="-18" y="-10" width="36" height="10" rx="2" fill="currentColor" />
    </svg>
  )
}
