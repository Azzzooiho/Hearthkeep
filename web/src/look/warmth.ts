// SPDX-License-Identifier: AGPL-3.0-or-later
import type { Instance } from '../api/instances'
import './warmth.css'

/** How warm a server's card looks. */
export function warmthOf(state: Instance['state']): 'awake' | 'waking' | 'resting' {
  if (state === 'running') return 'awake'
  return state === 'starting' ? 'waking' : 'resting'
}
