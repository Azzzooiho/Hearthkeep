// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { useEffect, useRef } from 'react'
import { instancesQuery, type Instance } from '../api/instances'
import { play, soundFor, useSounds } from '../lib/sounds'

/** Plays a chime when a server is ready and a low tone when one fails. */
export function SoundWatcher() {
  const { on } = useSounds()
  const { data, dataUpdatedAt } = useQuery({ ...instancesQuery, enabled: on })
  const last = useRef<{ at: number; states: Map<string, Instance['state']> } | null>(null)
  useEffect(() => {
    if (!on || !data) {
      last.current = null
      return
    }
    // After a long pause (a hidden tab), what happened is old news.
    const sound = last.current && dataUpdatedAt - last.current.at < 30_000 ? soundFor(last.current.states, data) : null
    last.current = { at: dataUpdatedAt, states: new Map(data.map((s) => [s.id, s.state])) }
    if (sound) play(sound)
  }, [on, data, dataUpdatedAt])
  return null
}
