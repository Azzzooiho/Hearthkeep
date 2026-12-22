// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { useParams } from '@tanstack/react-router'
import { Trash2, Upload } from 'lucide-react'
import { useRef, useState } from 'react'
import { packsQuery, useInstallPacks, usePackOps, type Pack } from '../../api/games'
import { instanceQuery } from '../../api/instances'
import { ConfirmDialog } from '../../components/Dialog'
import { Toggle } from '../../components/forms'
import { Alert, Button, Card, CardTitle, Spinner } from '../../components/ui'
import { formatBytes } from '../../lib/format'
import { can } from '../../lib/permissions'
import { t } from '../../lib/i18n'

/** Bedrock behaviour and resource packs. */
export function PacksTab() {
  const { id } = useParams({ from: '/app/instances/$id' })
  const { data: inst } = useQuery(instanceQuery(id))
  const packs = useQuery(packsQuery(id))
  const install = useInstallPacks(id)
  const { attach, remove } = usePackOps(id)
  const fileRef = useRef<HTMLInputElement>(null)
  const [progress, setProgress] = useState<{
    sent: number
    total: number
  } | null>(null)
  const [installed, setInstalled] = useState<Pack[] | null>(null)
  const [removing, setRemoving] = useState<Pack | null>(null)
  const editable = can(inst, 'files.write')
  const running = inst?.state === 'running' || inst?.state === 'starting'

  const onFile = (file: File | undefined) => {
    if (!file) return
    setInstalled(null)
    setProgress({ sent: 0, total: file.size })
    install.mutate(
      {
        file,
        attach: true,
        onProgress: (sent) => setProgress({ sent, total: file.size }),
      },
      {
        onSuccess: (list) => setInstalled(list),
        onSettled: () => setProgress(null),
      },
    )
  }

  return (
    <div className="flex flex-col gap-4">
      <Card>
        <CardTitle
          action={
            editable && (
              <>
                <input
                  ref={fileRef}
                  type="file"
                  accept=".mcpack,.mcaddon,.zip"
                  className="hidden"
                  onChange={(e) => {
                    onFile(e.target.files?.[0])
                    e.target.value = ''
                  }}
                />
                <Button
                  icon={<Upload className="size-4" />}
                  loading={install.isPending}
                  onClick={() => fileRef.current?.click()}
                >
                  {t('packs:addAPack')}
                </Button>
              </>
            )
          }
        >
          {t('packs:addOnPacks')}
        </CardTitle>
        <p className="mb-3 text-sm text-muted">{t('packs:uploadAMcpackOrMcaddon')}</p>
        {progress && (
          <p className="mb-3 text-sm text-muted" role="status">
            {t('packs:uploadingOf', { sent: formatBytes(progress.sent), total: formatBytes(progress.total) })}
          </p>
        )}
        {install.error && (
          <div className="mb-3">
            <Alert tone="critical" title={t('packs:thePackWasNotInstalled')}>
              {install.error.message}
            </Alert>
          </div>
        )}
        {installed && (
          <div className="mb-3">
            <Alert tone="info" title={t('packs:installedPacks', { count: installed.length })}>
              {installed.map((p) => p.name).join(', ')}.{running && ' ' + t('packs:restartTheServerToUse')}
            </Alert>
          </div>
        )}
        {packs.isPending ? (
          <Spinner label={t('packs:loadingPacks')} />
        ) : packs.error ? (
          <Alert tone="critical">{packs.error.message}</Alert>
        ) : packs.data.length === 0 ? (
          <p className="text-sm text-muted">{t('packs:noAddOnPacksYet')}</p>
        ) : (
          <ul className="divide-y divide-border rounded-lg border border-border">
            {packs.data.map((p) => (
              <li key={`${p.kind}-${p.id}`} className="flex flex-wrap items-center gap-3 px-3 py-3">
                <div className="min-w-0 flex-1">
                  <p className="font-medium">
                    {p.name} <span className="text-sm font-normal text-muted">{p.version}</span>
                  </p>
                  <p className="text-sm text-muted">
                    {p.kind === 'behavior' ? t('packs:behaviourPack') : t('packs:resourcePack')}
                    {p.description && ` · ${p.description}`}
                  </p>
                </div>
                <Toggle
                  label={t('packs:on')}
                  checked={p.attached}
                  disabled={!editable || attach.isPending}
                  onChange={(attached) => attach.mutate({ pack: p.id, attached })}
                />
                {editable && (
                  <Button
                    variant="ghost"
                    aria-label={t('packs:remove', { name: p.name })}
                    icon={<Trash2 className="size-4" />}
                    onClick={() => setRemoving(p)}
                  />
                )}
              </li>
            ))}
          </ul>
        )}
        {(attach.error || remove.error) && (
          <div className="mt-3">
            <Alert tone="critical">{(attach.error ?? remove.error)?.message}</Alert>
          </div>
        )}
      </Card>
      <ConfirmDialog
        open={!!removing}
        title={t('packs:remove2', { name: removing?.name ?? 'pack' })}
        confirmLabel={t('packs:remove3')}
        danger
        onClose={() => setRemoving(null)}
        onConfirm={() => {
          if (removing) remove.mutate(removing.id)
          setRemoving(null)
        }}
      >
        {t('packs:thePackIsTurnedOff')}
      </ConfirmDialog>
    </div>
  )
}
