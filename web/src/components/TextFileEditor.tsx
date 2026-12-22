// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { RotateCcw, Save } from 'lucide-react'
import { lazy, Suspense, useEffect, useState, type ReactNode } from 'react'
import { ApiError } from '../api/client'
import { textFileQuery, useSaveTextFile } from '../api/instances'
import { formatBytes } from '../lib/format'
import { Alert, Button, Spinner } from './ui'
import { t } from '../lib/i18n'

const CodeEditor = lazy(() => import('./CodeEditor'))

/** Open, edit and save one text file, detecting changes made elsewhere. */
export function TextFileEditor({
  id,
  path,
  toolbar,
  notice,
  onSaved,
  readOnly,
}: {
  id: string
  path: string
  toolbar?: ReactNode
  notice?: ReactNode
  onSaved?: () => void
  /** Show the file without letting it be changed. */
  readOnly?: boolean
}) {
  const qc = useQueryClient()
  const file = useQuery(textFileQuery(id, path))
  const save = useSaveTextFile(id)
  // Edits belong to the copy they were made on: when the server's copy is
  // reloaded (or replaced after a save) the editor shows it again.
  const [draft, setDraft] = useState<{ src: unknown; text: string } | null>(null)
  const [saved, setSaved] = useState(false)
  const text = draft && draft.src === file.data ? draft.text : (file.data?.content ?? null)
  const dirty = file.data !== undefined && text !== file.data.content

  // Warn before leaving the page with unsaved edits.
  useEffect(() => {
    if (!dirty) return
    const h = (e: BeforeUnloadEvent) => e.preventDefault()
    window.addEventListener('beforeunload', h)
    return () => window.removeEventListener('beforeunload', h)
  }, [dirty])

  const conflict = save.error instanceof ApiError && save.error.status === 409

  const doSave = (overwrite = false) => {
    if (readOnly || text === null || !dirty || !file.data) return
    setSaved(false)
    save.mutate(
      { path, content: text, hash: overwrite ? '' : file.data.hash },
      {
        onSuccess: (r) => {
          // The saved text is now the server's copy.
          qc.setQueryData(textFileQuery(id, path).queryKey, (old) =>
            old ? { ...old, content: text, hash: r.hash } : old,
          )
          setSaved(true)
          onSaved?.()
        },
      },
    )
  }

  const reload = () => {
    save.reset()
    void qc.invalidateQueries({ queryKey: textFileQuery(id, path).queryKey })
  }

  if (file.isPending) return <Spinner label={t('textFileEditor:opening', { path })} />
  if (file.error) {
    const missing = file.error instanceof ApiError && file.error.status === 404
    return (
      <Alert
        tone={missing ? 'info' : 'critical'}
        title={missing ? t('textFileEditor:doesNotExistYet', { path }) : t('textFileEditor:couldNotOpen', { path })}
      >
        {missing ? t('textFileEditor:itIsCreatedWhenThe') : file.error.message}
      </Alert>
    )
  }

  return (
    <div className="flex min-h-0 flex-col gap-2">
      <div className="flex flex-wrap items-center gap-2">
        {toolbar}
        <span className="text-xs text-muted tabular-nums">
          {t('textFileEditor:changed', {
            size: formatBytes(file.data.file.size),
            value: new Date(file.data.file.modifiedAt).toLocaleString(),
            value2: encodingLabel(file.data.encoding) && ` · ${encodingLabel(file.data.encoding)}`,
          })}
        </span>
        <div className="ml-auto flex gap-2">
          <Button variant="ghost" icon={<RotateCcw className="size-4" />} onClick={reload} disabled={save.isPending}>
            {t('textFileEditor:reload')}
          </Button>
          {!readOnly && (
            <Button
              icon={<Save className="size-4" />}
              onClick={() => doSave()}
              loading={save.isPending}
              disabled={!dirty}
            >
              {t('textFileEditor:save')}
            </Button>
          )}
        </div>
      </div>
      {notice}
      {conflict && (
        <Alert tone="warning" title={t('textFileEditor:theFileChangedSinceYou')}>
          <p>{t('textFileEditor:somethingElseTheServerSftp')}</p>
          <div className="mt-2 flex flex-wrap gap-2">
            <Button variant="secondary" onClick={reload}>
              {t('textFileEditor:discardMyEditsAndReload')}
            </Button>
            <Button variant="danger" onClick={() => doSave(true)}>
              {t('textFileEditor:overwriteWithMyVersion')}
            </Button>
          </div>
        </Alert>
      )}
      {save.error && !conflict && <Alert tone="critical">{save.error.message}</Alert>}
      {saved && !dirty && !save.error && (
        <p role="status" className="text-sm text-ok">
          {t('textFileEditor:saved')}
        </p>
      )}
      <div className="h-[60vh] min-h-72 overflow-hidden rounded-lg border border-border">
        <Suspense fallback={<Spinner label={t('textFileEditor:loadingTheEditor')} />}>
          {text !== null && (
            <CodeEditor
              path={path}
              value={text}
              onChange={(v) => {
                if (v === text) return
                setSaved(false)
                setDraft({ src: file.data, text: v })
              }}
              onSave={() => doSave()}
              readOnly={readOnly}
            />
          )}
        </Suspense>
      </div>
    </div>
  )
}

/** Names a file's text encoding when it is not plain UTF-8. Saving keeps it. */
function encodingLabel(enc?: string): string {
  switch (enc) {
    case 'utf8bom':
      return t('textFileEditor:utf8WithBom')
    case 'utf16le':
    case 'utf16le-nobom':
      return t('textFileEditor:utf16KeptWhenSaving')
    case 'utf16be':
      return t('textFileEditor:utf16BeKeptWhen')
    default:
      return ''
  }
}
