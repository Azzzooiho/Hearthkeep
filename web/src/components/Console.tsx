// SPDX-License-Identifier: AGPL-3.0-or-later
import clsx from 'clsx'
import { ArrowDown, Eraser, SendHorizontal } from 'lucide-react'
import { useEffect, useLayoutEffect, useRef, useState, type FormEvent, type KeyboardEvent } from 'react'
import { useConsole } from '../lib/useConsole'
import { Alert, Button } from './ui'
import { t } from '../lib/i18n'

const HISTORY_MAX = 50

function time(item: number) {
  return new Date(item).toLocaleTimeString(undefined, {
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    hour12: false,
  })
}

const streamClass: Record<string, string> = {
  stderr: 'text-danger',
  stdin: 'text-accent',
  panel: 'text-info italic',
}

/** Live console with history and command input. */
export function Console({ id, canSend, inputHint }: { id: string; canSend: boolean; inputHint?: string }) {
  const { lines, status, error, send, clear } = useConsole(id)
  const box = useRef<HTMLDivElement>(null)
  const [follow, setFollow] = useState(true)
  const [cmd, setCmd] = useState('')
  const history = useRef<string[]>([])
  const pos = useRef(-1)

  // Keep the newest line in view unless the user scrolled up to read.
  useLayoutEffect(() => {
    if (follow && box.current) box.current.scrollTop = box.current.scrollHeight
  }, [lines, follow])

  useEffect(() => {
    const el = box.current
    if (!el) return
    const onScroll = () => setFollow(el.scrollHeight - el.scrollTop - el.clientHeight < 24)
    el.addEventListener('scroll', onScroll, { passive: true })
    return () => el.removeEventListener('scroll', onScroll)
  }, [])

  const submit = (e: FormEvent) => {
    e.preventDefault()
    const line = cmd.trim()
    if (!line) return
    if (send(line)) {
      history.current = [line, ...history.current.filter((h) => h !== line)].slice(0, HISTORY_MAX)
      pos.current = -1
      setCmd('')
      setFollow(true)
    }
  }

  const onKey = (e: KeyboardEvent<HTMLInputElement>) => {
    const h = history.current
    if (e.key === 'ArrowUp' && h.length) {
      e.preventDefault()
      pos.current = Math.min(h.length - 1, pos.current + 1)
      setCmd(h[pos.current]!)
    } else if (e.key === 'ArrowDown') {
      e.preventDefault()
      pos.current = Math.max(-1, pos.current - 1)
      setCmd(pos.current < 0 ? '' : h[pos.current]!)
    }
  }

  return (
    <div className="flex flex-col gap-2">
      {error && <Alert tone="warning">{error}</Alert>}
      <div className="relative">
        <div
          ref={box}
          role="log"
          aria-live="polite"
          aria-label={t('console:serverConsole')}
          className="h-[55vh] min-h-64 overflow-y-auto rounded-lg border border-border bg-[#14110f] p-3 font-mono text-[12px] leading-5 text-[#e9e2da] sm:text-[13px]"
        >
          {lines.length === 0 ? (
            <p className="text-[#a99d92]">
              {status === 'connecting' ? t('console:connecting') : t('console:noOutputYetStartThe')}
            </p>
          ) : (
            lines.map((l) => (
              <div key={l.id} className={clsx('break-words whitespace-pre-wrap', streamClass[l.s])}>
                <span className="mr-2 hidden text-[#7d7268] select-none sm:inline">{time(l.t)}</span>
                {l.s === 'stdin' && <span className="select-none">{t('console:text')}</span>}
                {l.x}
              </div>
            ))
          )}
        </div>
        {!follow && (
          <Button
            variant="secondary"
            className="absolute right-3 bottom-3 shadow"
            icon={<ArrowDown className="size-4" />}
            onClick={() => setFollow(true)}
          >
            {t('console:latest')}
          </Button>
        )}
      </div>
      <form onSubmit={submit} className="flex gap-2">
        <label htmlFor={`cmd-${id}`} className="sr-only">
          {t('console:command')}
        </label>
        <input
          id={`cmd-${id}`}
          value={cmd}
          onChange={(e) => setCmd(e.target.value)}
          onKeyDown={onKey}
          disabled={!canSend || status !== 'open'}
          placeholder={canSend ? t('console:typeACommandEG') : (inputHint ?? t('console:startTheServerToSend'))}
          autoComplete="off"
          autoCapitalize="off"
          spellCheck={false}
          enterKeyHint="send"
          maxLength={4096}
          className="min-h-11 min-w-0 flex-1 rounded-lg border border-border bg-surface px-3 font-mono text-base focus:border-accent focus:outline-none disabled:opacity-60 sm:text-sm"
        />
        <Button
          type="submit"
          aria-label={t('console:send')}
          disabled={!canSend || status !== 'open' || !cmd.trim()}
          className="px-3"
        >
          <SendHorizontal className="size-4" />
        </Button>
        <Button variant="ghost" aria-label={t('console:clearTheView')} onClick={clear} className="px-3">
          <Eraser className="size-4" />
        </Button>
      </form>
      <p className="text-xs text-muted">
        {t('console:forEarlierCommands', {
          value:
            status === 'open'
              ? t('console:live')
              : status === 'connecting'
                ? t('console:connecting')
                : t('console:disconnectedRetrying'),
        })}
      </p>
    </div>
  )
}
