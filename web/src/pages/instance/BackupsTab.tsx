// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { useParams } from '@tanstack/react-router'
import clsx from 'clsx'
import { ArchiveRestore, Download, Pin, PinOff, Plus, Settings2, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { backupDownloadUrl, backupsQuery, useBackupOps, type Backup, type Retention } from '../../api/backups'
import { instanceQuery, type Instance } from '../../api/instances'
import { ConfirmDialog, Dialog } from '../../components/Dialog'
import { Toggle } from '../../components/forms'
import { Alert, Button, Card, CardTitle, Field, Spinner } from '../../components/ui'
import { formatBytes } from '../../lib/format'

const kindLabel: Record<Backup['kind'], string> = {
  manual: 'Manual',
  scheduled: 'Scheduled',
  'pre-update': 'Before an update',
  'pre-restore': 'Before a restore',
}

function formatWhen(iso: string): string {
  return new Date(iso).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' })
}

/** Copies of the server's files: make, keep, restore and download them. */
export function BackupsTab() {
  const { id } = useParams({ from: '/app/instances/$id' })
  const { data: inst } = useQuery(instanceQuery(id))
  const backups = useQuery(backupsQuery(id))
  const ops = useBackupOps(id)
  const [creating, setCreating] = useState(false)
  const [editingPolicy, setEditingPolicy] = useState(false)
  const [restoring, setRestoring] = useState<Backup | null>(null)
  const [deleting, setDeleting] = useState<Backup | null>(null)
  if (!inst) return null

  const installed = inst.state !== 'new' && inst.state !== 'installing' && inst.state !== 'install_failed'
  const busy = Boolean(inst.busy)
  return (
    <div className="flex flex-col gap-4">
      <Card>
        <CardTitle
          action={
            <Button
              icon={<Plus className="size-4" />}
              onClick={() => setCreating(true)}
              disabled={!installed || busy}
              title={!installed ? 'Install the server first' : busy ? `The server is ${inst.busy}` : undefined}
            >
              Back up now
            </Button>
          }
        >
          Backups
        </CardTitle>
        {backups.data && (
          <div className="flex flex-wrap items-center justify-between gap-2 text-sm text-muted">
            <p>{policyText(backups.data.retention)} Pinned backups are never removed.</p>
            <Button variant="ghost" icon={<Settings2 className="size-4" />} onClick={() => setEditingPolicy(true)}>
              Change
            </Button>
          </div>
        )}
        {inst.state === 'running' && (
          <p className="mt-2 text-sm text-muted">
            The server keeps running during a backup. It saves the world first and pauses autosave until the copy is
            done.
          </p>
        )}
      </Card>

      {backups.isPending ? (
        <Spinner label="Loading backups" />
      ) : backups.error ? (
        <Alert tone="critical">{backups.error.message}</Alert>
      ) : backups.data.backups.length === 0 ? (
        <Card>
          <p className="text-sm text-muted">No backups yet. A backup is also made automatically before each update.</p>
        </Card>
      ) : (
        <ul className="flex flex-col gap-2" aria-label="Backups">
          {backups.data.backups.map((b) => (
            <BackupRow
              key={b.id}
              b={b}
              id={id}
              inst={inst}
              onRestore={() => {
                ops.restore.reset()
                setRestoring(b)
              }}
              onDelete={() => {
                ops.remove.reset()
                setDeleting(b)
              }}
              onPin={() => ops.pin.mutate({ backupId: b.id, pinned: !b.pinned })}
            />
          ))}
        </ul>
      )}
      {ops.pin.error && <Alert tone="critical">{ops.pin.error.message}</Alert>}

      <CreateDialog id={id} open={creating} onClose={() => setCreating(false)} />
      {backups.data && editingPolicy && (
        <PolicyDialog id={id} current={backups.data.retention} onClose={() => setEditingPolicy(false)} />
      )}
      {restoring && <RestoreDialog id={id} inst={inst} backup={restoring} onClose={() => setRestoring(null)} />}
      <ConfirmDialog
        open={deleting !== null}
        onClose={() => setDeleting(null)}
        onConfirm={() => deleting && ops.remove.mutate(deleting.id, { onSuccess: () => setDeleting(null) })}
        title="Delete backup?"
        confirmLabel="Delete"
        danger
        pending={ops.remove.isPending}
        error={ops.remove.error?.message}
      >
        <p>The backup from {deleting && formatWhen(deleting.createdAt)} will be deleted. This cannot be undone.</p>
      </ConfirmDialog>
    </div>
  )
}

function policyText(r: Retention): string {
  const last = `Keeps the newest ${r.keepLast} ${r.keepLast === 1 ? 'backup' : 'backups'}`
  if (r.keepDaily === 0) return `${last}.`
  return `${last}, plus one from each of the last ${r.keepDaily} ${r.keepDaily === 1 ? 'day' : 'days'}.`
}

function BackupRow({
  b,
  id,
  inst,
  onRestore,
  onDelete,
  onPin,
}: {
  b: Backup
  id: string
  inst: Instance
  onRestore: () => void
  onDelete: () => void
  onPin: () => void
}) {
  const ok = b.status === 'ok'
  return (
    <li className="rounded-xl border border-border bg-surface p-3">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div className="min-w-0">
          <p className="flex flex-wrap items-center gap-2 font-medium">
            {formatWhen(b.createdAt)}
            <span className="rounded-full bg-surface-2 px-2 py-0.5 text-xs font-normal text-muted">
              {kindLabel[b.kind]}
            </span>
            {b.pinned && (
              <span className="inline-flex items-center gap-1 text-xs font-normal text-accent">
                <Pin className="size-3" aria-hidden /> Pinned
              </span>
            )}
          </p>
          {b.note && <p className="text-sm">{b.note}</p>}
          <p className={clsx('text-sm', b.status === 'failed' ? 'text-danger' : 'text-muted')}>
            {b.status === 'running'
              ? 'Backing up…'
              : b.status === 'failed'
                ? `Failed: ${b.error || 'unknown error'}`
                : `${formatBytes(b.size)} · ${b.files} files${b.createdBy ? ` · by ${b.createdBy}` : ''}`}
          </p>
        </div>
        {b.status === 'running' && <Spinner label="Backing up" />}
      </div>
      {b.status !== 'running' && (
        <div className="mt-2 flex flex-wrap gap-2">
          {ok && (
            <Button
              variant="secondary"
              icon={<ArchiveRestore className="size-4" />}
              onClick={onRestore}
              disabled={Boolean(inst.busy)}
            >
              Restore
            </Button>
          )}
          {ok && (
            <a
              href={backupDownloadUrl(id, b.id)}
              download
              className="inline-flex min-h-11 items-center gap-2 rounded-lg border border-border bg-surface-2 px-4 text-sm font-medium hover:bg-border/60"
            >
              <Download className="size-4" aria-hidden /> Download
            </a>
          )}
          {ok && (
            <Button
              variant="ghost"
              icon={b.pinned ? <PinOff className="size-4" /> : <Pin className="size-4" />}
              onClick={onPin}
            >
              {b.pinned ? 'Unpin' : 'Pin'}
            </Button>
          )}
          <Button
            variant="ghost"
            icon={<Trash2 className="size-4" />}
            onClick={onDelete}
            aria-label={`Delete the backup from ${formatWhen(b.createdAt)}`}
          >
            Delete
          </Button>
        </div>
      )}
    </li>
  )
}

function CreateDialog({ id, open, onClose }: { id: string; open: boolean; onClose: () => void }) {
  const ops = useBackupOps(id)
  const [note, setNote] = useState('')
  const close = () => {
    setNote('')
    ops.create.reset()
    onClose()
  }
  return (
    <Dialog
      open={open}
      onClose={close}
      title="Back up now"
      footer={
        <>
          <Button variant="secondary" onClick={close}>
            Cancel
          </Button>
          <Button loading={ops.create.isPending} onClick={() => ops.create.mutate(note.trim(), { onSuccess: close })}>
            Start backup
          </Button>
        </>
      }
    >
      <form
        className="flex flex-col gap-3"
        onSubmit={(e) => {
          e.preventDefault()
          ops.create.mutate(note.trim(), { onSuccess: close })
        }}
      >
        <Field
          label="Note (optional)"
          hint="Something to recognise this backup by, like “before the nether update”."
          value={note}
          maxLength={200}
          onChange={(e) => setNote(e.target.value)}
        />
        {ops.create.error && <Alert tone="critical">{ops.create.error.message}</Alert>}
      </form>
    </Dialog>
  )
}

function PolicyDialog({ id, current, onClose }: { id: string; current: Retention; onClose: () => void }) {
  const ops = useBackupOps(id)
  const [keepLast, setKeepLast] = useState(String(current.keepLast))
  const [keepDaily, setKeepDaily] = useState(String(current.keepDaily))
  const last = Number(keepLast)
  const daily = Number(keepDaily)
  const lastErr = Number.isInteger(last) && last >= 1 && last <= 100 ? undefined : 'Between 1 and 100.'
  const dailyErr = Number.isInteger(daily) && daily >= 0 && daily <= 365 ? undefined : 'Between 0 and 365.'
  const save = () => {
    if (lastErr || dailyErr) return
    ops.retention.mutate({ keepLast: last, keepDaily: daily }, { onSuccess: onClose })
  }
  return (
    <Dialog
      open
      onClose={onClose}
      title="How many backups to keep"
      footer={
        <>
          <Button variant="secondary" onClick={onClose}>
            Cancel
          </Button>
          <Button loading={ops.retention.isPending} onClick={save} disabled={Boolean(lastErr || dailyErr)}>
            Save
          </Button>
        </>
      }
    >
      <form
        className="flex flex-col gap-3"
        onSubmit={(e) => {
          e.preventDefault()
          save()
        }}
      >
        <Field
          label="Newest backups to keep"
          type="number"
          inputMode="numeric"
          min={1}
          max={100}
          value={keepLast}
          onChange={(e) => setKeepLast(e.target.value)}
          error={lastErr}
        />
        <Field
          label="Days to keep one backup from"
          hint="The newest backup of each day is kept for this many days. 0 turns this off."
          type="number"
          inputMode="numeric"
          min={0}
          max={365}
          value={keepDaily}
          onChange={(e) => setKeepDaily(e.target.value)}
          error={dailyErr}
        />
        <p className="text-sm text-muted">
          Backups the new rule doesn’t keep are deleted when you save. Pinned backups are always kept.
        </p>
        {ops.retention.error && <Alert tone="critical">{ops.retention.error.message}</Alert>}
      </form>
    </Dialog>
  )
}

function RestoreDialog({
  id,
  inst,
  backup,
  onClose,
}: {
  id: string
  inst: Instance
  backup: Backup
  onClose: () => void
}) {
  const ops = useBackupOps(id)
  const [safety, setSafety] = useState(true)
  const stopped = inst.state === 'stopped' || inst.state === 'crashed'
  return (
    <ConfirmDialog
      open
      onClose={onClose}
      onConfirm={() => ops.restore.mutate({ backupId: backup.id, safetyBackup: safety }, { onSuccess: onClose })}
      title="Restore this backup?"
      confirmLabel="Restore"
      danger
      pending={ops.restore.isPending}
      error={ops.restore.error?.message}
    >
      <p>
        The server’s files will be replaced with the backup from <strong>{formatWhen(backup.createdAt)}</strong>.
        Anything changed since then is lost.
      </p>
      {!stopped && <Alert tone="warning">Stop the server first. A running server can’t be restored.</Alert>}
      <Toggle
        label="Back up the current files first"
        hint="Lets you undo the restore. Recommended."
        checked={safety}
        onChange={setSafety}
      />
    </ConfirmDialog>
  )
}
