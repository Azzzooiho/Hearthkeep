// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQueryClient } from '@tanstack/react-query'
import { useCallback, useEffect, useRef, useState } from 'react'
import { instanceQuery, type Instance } from '../api/instances'

export interface ConsoleLine {
  id: number
  /** Unix milliseconds. */
  t: number
  /** stdout, stderr, stdin (typed in the panel) or panel (panel messages). */
  s: string
  x: string
}

export type ConsoleStatus = 'connecting' | 'open' | 'closed'

/** Lines kept in the browser; older ones scroll away. */
export const MAX_LINES = 2000

type ServerMessage =
  | { type: 'lines'; lines: Omit<ConsoleLine, 'id'>[] }
  | { type: 'instance'; instance: Instance }
  | { type: 'error'; message: string }

// Colour and cursor escape sequences some servers print.
// eslint-disable-next-line no-control-regex
const ansi = /\x1b\[[0-9;?]*[A-Za-z]/g

export function stripAnsi(s: string): string {
  return s.replace(ansi, '')
}

export function consoleUrl(id: string, loc: Location = window.location): string {
  const proto = loc.protocol === 'https:' ? 'wss:' : 'ws:'
  return `${proto}//${loc.host}/api/v1/instances/${encodeURIComponent(id)}/console`
}

/**
 * Follow an instance's console over a WebSocket. Reconnects with backoff;
 * the server replays recent history on every connect, so the buffer is
 * replaced rather than appended to after a reconnect.
 */
export function useConsole(id: string) {
  const qc = useQueryClient()
  const [lines, setLines] = useState<ConsoleLine[]>([])
  const [status, setStatus] = useState<ConsoleStatus>('connecting')
  const [error, setError] = useState('')
  const ws = useRef<WebSocket | null>(null)
  const nextId = useRef(0)

  useEffect(() => {
    let stopped = false
    let retry = 0
    let timer: ReturnType<typeof setTimeout> | undefined
    const connect = () => {
      setStatus('connecting')
      const sock = new WebSocket(consoleUrl(id))
      ws.current = sock
      let fresh = true
      sock.onopen = () => {
        retry = 0
        setStatus('open')
        setError('')
      }
      sock.onmessage = (ev) => {
        let msg: ServerMessage
        try {
          msg = JSON.parse(String(ev.data)) as ServerMessage
        } catch {
          return
        }
        if (msg.type === 'lines') {
          const add = (msg.lines ?? []).map((l) => ({ ...l, x: stripAnsi(l.x), id: nextId.current++ }))
          const reset = fresh
          fresh = false
          setLines((prev) => {
            const all = reset ? add : prev.concat(add)
            return all.length > MAX_LINES ? all.slice(all.length - MAX_LINES) : all
          })
        } else if (msg.type === 'instance') {
          qc.setQueryData(instanceQuery(id).queryKey, msg.instance)
        } else if (msg.type === 'error') {
          setError(msg.message)
        }
      }
      sock.onclose = () => {
        if (ws.current === sock) ws.current = null
        if (stopped) return
        setStatus('closed')
        const delay = Math.min(30_000, 1000 * 2 ** retry++)
        timer = setTimeout(connect, delay)
      }
    }
    connect()
    return () => {
      stopped = true
      clearTimeout(timer)
      ws.current?.close()
      ws.current = null
    }
  }, [id, qc])

  const send = useCallback((line: string) => {
    const sock = ws.current
    if (!sock || sock.readyState !== WebSocket.OPEN) return false
    sock.send(JSON.stringify({ type: 'command', line }))
    return true
  }, [])

  const clear = useCallback(() => setLines([]), [])

  return { lines, status, error, send, clear }
}
