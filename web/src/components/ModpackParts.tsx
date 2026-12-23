// SPDX-License-Identifier: AGPL-3.0-or-later
import { ChevronRight, ExternalLink, FileUp } from 'lucide-react'
import { useId, useRef, useState, type ReactNode } from 'react'
import { type ModpackChoice, type ModpackLeft, useUploadModpack } from '../api/modpacks'
import { t } from '../lib/i18n'
import { DropZone } from './DropZone'
import { Alert, Button } from './ui'

const reasons: ModpackLeft['why'][] = ['blocked', 'site', 'client', 'looks']

/** Takes a pack file from the computer. */
export function PackUpload({ help, onPack }: { help: string; onPack: (pack: ModpackChoice) => void }) {
  const [percent, setPercent] = useState(0)
  const upload = useUploadModpack(setPercent)
  const input = useRef<HTMLInputElement>(null)
  const label = useId()
  const send = (files: FileList | null) => {
    const file = files?.[0]
    if (!file) return
    setPercent(0)
    upload.mutate(file, { onSuccess: onPack })
  }
  return (
    <DropZone
      onFiles={send}
      disabled={upload.isPending}
      className="flex flex-col items-start gap-3 rounded-xl border border-dashed border-border p-4"
    >
      <p id={label} className="text-sm text-muted">
        {help}
      </p>
      <input
        ref={input}
        type="file"
        accept=".mrpack,.zip"
        className="sr-only"
        tabIndex={-1}
        aria-labelledby={label}
        onChange={(e) => {
          send(e.target.files)
          e.target.value = ''
        }}
      />
      <Button
        type="button"
        variant="secondary"
        icon={<FileUp className="size-4" />}
        loading={upload.isPending}
        onClick={() => input.current?.click()}
      >
        {upload.isPending ? t('modpacks:uploading', { percent }) : t('modpacks:chooseFile')}
      </Button>
      {upload.error && <Alert tone="critical">{upload.error.message}</Alert>}
    </DropZone>
  )
}

/** What a pack has that does not go on the server. Blocked files need the reader, so they come first. */
export function LeftOut({ left }: { left: ModpackLeft[] }) {
  if (left.length === 0) return null
  const blocked = left.some((l) => l.why === 'blocked')
  return (
    <Fold title={t('modpacks:leftOut', { count: left.length })} open={blocked}>
      {reasons.map((why) => {
        const files = left.filter((l) => l.why === why)
        if (files.length === 0) return null
        return (
          <div key={why} className="flex flex-col gap-1">
            <p>{t(`modpacks:why_${why}`)}</p>
            <ul className="flex flex-col gap-0.5 text-muted">
              {files.map((f) => (
                <li key={f.path} className="min-w-0 break-all">
                  {f.path.replace(/^mods\//, '')}
                  {f.page && (
                    <a
                      href={f.page}
                      target="_blank"
                      rel="noreferrer noopener"
                      className="ml-2 inline-flex items-center gap-0.5 font-medium text-accent underline"
                    >
                      {t('modpacks:getIt')} <ExternalLink className="size-3.5" aria-hidden />
                    </a>
                  )}
                </li>
              ))}
            </ul>
          </div>
        )
      })}
    </Fold>
  )
}

export function Fold({ title, open, children }: { title: ReactNode; open?: boolean; children: ReactNode }) {
  return (
    <details open={open} className="group rounded-lg border border-border px-3 text-sm">
      <summary className="flex min-h-11 cursor-pointer items-center gap-2 font-medium">
        <ChevronRight className="size-4 shrink-0 text-muted transition group-open:rotate-90" aria-hidden />
        {title}
      </summary>
      <div className="flex flex-col gap-3 pb-3">{children}</div>
    </details>
  )
}
