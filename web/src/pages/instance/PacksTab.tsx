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
                  Add a pack
                </Button>
              </>
            )
          }
        >
          Add-on packs
        </CardTitle>
        <p className="mb-3 text-sm text-muted">
          Upload a .mcpack or .mcaddon file (from a site such as the Minecraft Marketplace or MCPEDL). The panel puts
          each pack in the right folder and turns it on for your world. Restart the server to use new or changed packs.
        </p>
        {progress && (
          <p className="mb-3 text-sm text-muted" role="status">
            Uploading… {formatBytes(progress.sent)} of {formatBytes(progress.total)}
          </p>
        )}
        {install.error && (
          <div className="mb-3">
            <Alert tone="critical" title="The pack was not installed">
              {install.error.message}
            </Alert>
          </div>
        )}
        {installed && (
          <div className="mb-3">
            <Alert tone="info" title={`Installed ${installed.length === 1 ? 'one pack' : `${installed.length} packs`}`}>
              {installed.map((p) => p.name).join(', ')}.{running && ' Restart the server to use them.'}
            </Alert>
          </div>
        )}
        {packs.isPending ? (
          <Spinner label="Loading packs" />
        ) : packs.error ? (
          <Alert tone="critical">{packs.error.message}</Alert>
        ) : packs.data.length === 0 ? (
          <p className="text-sm text-muted">No add-on packs yet. The game's own packs are not listed.</p>
        ) : (
          <ul className="divide-y divide-border rounded-lg border border-border">
            {packs.data.map((p) => (
              <li key={`${p.kind}-${p.id}`} className="flex flex-wrap items-center gap-3 px-3 py-3">
                <div className="min-w-0 flex-1">
                  <p className="font-medium">
                    {p.name} <span className="text-sm font-normal text-muted">{p.version}</span>
                  </p>
                  <p className="text-sm text-muted">
                    {p.kind === 'behavior' ? 'Behaviour pack' : 'Resource pack'}
                    {p.description && ` · ${p.description}`}
                  </p>
                </div>
                <Toggle
                  label="On"
                  checked={p.attached}
                  disabled={!editable || attach.isPending}
                  onChange={(attached) => attach.mutate({ pack: p.id, attached })}
                />
                {editable && (
                  <Button
                    variant="ghost"
                    aria-label={`Remove ${p.name}`}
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
        title={`Remove ${removing?.name ?? 'pack'}?`}
        confirmLabel="Remove"
        danger
        onClose={() => setRemoving(null)}
        onConfirm={() => {
          if (removing) remove.mutate(removing.id)
          setRemoving(null)
        }}
      >
        The pack is turned off for the world and its folder is deleted. Things in the world that came from it may
        disappear.
      </ConfirmDialog>
    </div>
  )
}
