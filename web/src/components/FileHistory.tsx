// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import clsx from 'clsx'
import { Undo2 } from 'lucide-react'
import { useState } from 'react'
import { historyQuery, useRestoreVersion, versionChangesQuery, type FileVersion } from '../api/content'
import { timeAgo } from '../lib/format'
import { Alert, Button, Spinner } from './ui'

function who(v: FileVersion): string {
  switch (v.source) {
    case 'form':
      return `${v.by || 'Someone'} changed the settings`
    case 'editor':
      return `${v.by || 'Someone'} edited the file`
    case 'undo':
      return `${v.by || 'Someone'} went back to an earlier version`
    case 'panel':
      return 'Written by the panel'
    case 'outside':
      return 'Changed by the game, or outside the panel'
    default:
      return 'As it was before the first change'
  }
}

/** The versions of one text file: what changed, by whom, and a way back. */
export function FileHistory({ id, path, editable }: { id: string; path: string; editable: boolean }) {
  const list = useQuery(historyQuery(id, path))
  const restore = useRestoreVersion(id)
  const [open, setOpen] = useState<number | null>(null)
  if (list.isPending) return <Spinner label="Loading the history" />
  if (list.error) return <Alert tone="critical">{list.error.message}</Alert>
  if (list.data.length === 0) {
    return <p className="text-sm text-muted">Nothing here yet. Changes appear here from now on.</p>
  }
  return (
    <div className="flex flex-col gap-3">
      <p className="text-sm text-muted">
        Newest first. The last 50 changes are kept, and going back can be undone too. Passwords are hidden.
      </p>
      {restore.error && <Alert tone="critical">{restore.error.message}</Alert>}
      {restore.isSuccess && (
        <Alert tone="info">The file is back to that version. If the server is running, restart it to use it.</Alert>
      )}
      <ol className="divide-y divide-border rounded-lg border border-border">
        {list.data.map((v) => (
          <li key={v.id} className="px-3 py-2">
            <div className="flex flex-wrap items-center gap-2">
              <div className="min-w-0 flex-1 basis-56">
                <p className="font-medium">{who(v)}</p>
                <p className="text-sm text-muted">
                  <time dateTime={v.at} title={new Date(v.at).toLocaleString()}>
                    {timeAgo(v.at)}
                  </time>
                  {v.current && ' · in use now'}
                </p>
              </div>
              {v.source !== 'before' && (
                <Button
                  variant="ghost"
                  aria-expanded={open === v.id}
                  onClick={() => setOpen(open === v.id ? null : v.id)}
                >
                  {open === v.id ? 'Hide changes' : 'See changes'}
                </Button>
              )}
              {editable && !v.current && (
                <Button
                  variant="secondary"
                  icon={<Undo2 className="size-4" />}
                  loading={restore.isPending && restore.variables === v.id}
                  disabled={restore.isPending}
                  onClick={() => restore.mutate(v.id)}
                >
                  Go back to this
                </Button>
              )}
            </div>
            {open === v.id && <Changes id={id} version={v.id} />}
          </li>
        ))}
      </ol>
    </div>
  )
}

function Changes({ id, version }: { id: string; version: number }) {
  const q = useQuery(versionChangesQuery(id, version))
  if (q.isPending) return <Spinner label="Comparing" />
  if (q.error) return <Alert tone="critical">{q.error.message}</Alert>
  if (q.data.length === 0) return <p className="py-2 text-sm text-muted">Only the order or comments changed.</p>
  return (
    <div className="my-2 overflow-x-auto rounded-lg border border-border bg-bg font-mono text-sm">
      <div className="w-max min-w-full py-1">
        {q.data.map((l, i) =>
          l.kind === 'gap' ? (
            <div key={i} className="px-3 text-muted" aria-hidden>
              ⋯
            </div>
          ) : (
            <div
              key={i}
              className={clsx(
                'px-3 whitespace-pre',
                l.kind === 'added' && 'bg-ok/15',
                l.kind === 'removed' && 'bg-danger/15',
                l.kind === 'same' && 'text-muted',
              )}
            >
              <span aria-hidden>{l.kind === 'added' ? '+ ' : l.kind === 'removed' ? '− ' : '  '}</span>
              {l.kind !== 'same' && <span className="sr-only">{l.kind === 'added' ? 'New: ' : 'Before: '}</span>}
              {l.text}
            </div>
          ),
        )}
      </div>
    </div>
  )
}
