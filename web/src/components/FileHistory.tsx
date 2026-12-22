// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Undo2 } from 'lucide-react'
import { useState } from 'react'
import { historyQuery, useRestoreVersion, versionChangesQuery, type FileVersion } from '../api/content'
import { timeAgo } from '../lib/format'
import { DiffLines } from './DiffLines'
import { Alert, Button, Spinner } from './ui'
import { t } from '../lib/i18n'

function who(v: FileVersion): string {
  switch (v.source) {
    case 'form':
      return t('fileHistory:changedTheSettings', { by: v.by || t('fileHistory:someone') })
    case 'editor':
      return t('fileHistory:editedTheFile', { by: v.by || t('fileHistory:someone') })
    case 'undo':
      return t('fileHistory:wentBackToAnEarlier', { by: v.by || t('fileHistory:someone') })
    case 'panel':
      return t('fileHistory:writtenByThePanel')
    case 'outside':
      return t('fileHistory:changedByTheGameOr')
    default:
      return t('fileHistory:asItWasBeforeThe')
  }
}

/** The versions of one text file: what changed, by whom, and a way back. */
export function FileHistory({ id, path, editable }: { id: string; path: string; editable: boolean }) {
  const list = useQuery(historyQuery(id, path))
  const restore = useRestoreVersion(id)
  const [open, setOpen] = useState<number | null>(null)
  if (list.isPending) return <Spinner label={t('fileHistory:loadingTheHistory')} />
  if (list.error) return <Alert tone="critical">{list.error.message}</Alert>
  if (list.data.length === 0) {
    return <p className="text-sm text-muted">{t('fileHistory:nothingHereYetChangesAppear')}</p>
  }
  return (
    <div className="flex flex-col gap-3">
      <p className="text-sm text-muted">{t('fileHistory:newestFirstTheLast50')}</p>
      {restore.error && <Alert tone="critical">{restore.error.message}</Alert>}
      {restore.isSuccess && <Alert tone="info">{t('fileHistory:theFileIsBackTo')}</Alert>}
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
                  {v.current && ' ' + t('fileHistory:inUseNow')}
                </p>
              </div>
              {v.source !== 'before' && (
                <Button
                  variant="ghost"
                  aria-expanded={open === v.id}
                  onClick={() => setOpen(open === v.id ? null : v.id)}
                >
                  {open === v.id ? t('fileHistory:hideChanges') : t('fileHistory:seeChanges')}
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
                  {t('fileHistory:goBackToThis')}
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
  if (q.isPending) return <Spinner label={t('fileHistory:comparing')} />
  if (q.error) return <Alert tone="critical">{q.error.message}</Alert>
  if (q.data.length === 0) return <p className="py-2 text-sm text-muted">{t('fileHistory:onlyTheOrderOrComments')}</p>
  return <DiffLines lines={q.data} />
}
