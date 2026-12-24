// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { useParams, useRouteContext } from '@tanstack/react-router'
import clsx from 'clsx'
import { ArchiveRestore, Download, HardDrive, Pin, PinOff, Plus, Settings2, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { backupDownloadUrl, backupsQuery, useBackupOps, type Backup, type Retention } from '../../api/backups'
import { instanceQuery, type Instance } from '../../api/instances'
import { ConfirmDialog, Dialog } from '../../components/Dialog'
import { Toggle } from '../../components/forms'
import { Alert, Button, Card, CardTitle, Field, Spinner } from '../../components/ui'
import { formatBytes } from '../../lib/format'
import { Trans } from '../../components/Trans'
import { t } from '../../lib/i18n'

const kindLabel: Record<Backup['kind'], string> = {
  manual: t('backups:manual'),
  scheduled: t('backups:scheduled'),
  'pre-update': t('backups:beforeAnUpdate'),
  'pre-restore': t('backups:beforeARestore'),
}

function formatWhen(iso: string): string {
  return new Date(iso).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' })
}

/** A backup, on this machine or only on the backup disk. */
type Picked = { b: Backup; onDisk: boolean }

/** Copies of the server's files: make, keep, restore and download them. */
export function BackupsTab() {
  const { id } = useParams({ from: '/app/instances/$id' })
  const { data: inst } = useQuery(instanceQuery(id))
  const backups = useQuery(backupsQuery(id))
  const ops = useBackupOps(id)
  const [creating, setCreating] = useState(false)
  const [editingPolicy, setEditingPolicy] = useState(false)
  const [restoring, setRestoring] = useState<Picked | null>(null)
  const [deleting, setDeleting] = useState<Picked | null>(null)
  const { session } = useRouteContext({ from: '/app' })
  if (!inst) return null

  const installed = inst.state !== 'new' && inst.state !== 'installing' && inst.state !== 'install_failed'
  const busy = Boolean(inst.busy)
  const row = (b: Backup, onDisk: boolean) => (
    <BackupRow
      key={b.id}
      b={b}
      id={id}
      inst={inst}
      onDisk={onDisk}
      onRestore={() => {
        ops.restore.reset()
        setRestoring({ b, onDisk })
      }}
      onDelete={
        onDisk && !session.user.isAdmin
          ? undefined
          : () => {
              ops.remove.reset()
              setDeleting({ b, onDisk })
            }
      }
      onPin={onDisk ? undefined : () => ops.pin.mutate({ backupId: b.id, pinned: !b.pinned })}
    />
  )
  return (
    <div className="flex flex-col gap-4">
      <Card>
        <CardTitle
          action={
            <Button
              icon={<Plus className="size-4" />}
              onClick={() => setCreating(true)}
              disabled={!installed || busy}
              title={
                !installed
                  ? t('backups:installTheServerFirst')
                  : busy
                    ? t('backups:theServerIs', { busy: inst.busy })
                    : undefined
              }
            >
              {t('backups:backUpNow')}
            </Button>
          }
        >
          {t('backups:backups')}
        </CardTitle>
        {backups.data && (
          <div className="flex flex-wrap items-center justify-between gap-2 text-sm text-muted">
            <p>{t('backups:pinnedBackupsAreNeverRemoved', { retention: policyText(backups.data.retention) })}</p>
            <Button variant="ghost" icon={<Settings2 className="size-4" />} onClick={() => setEditingPolicy(true)}>
              {t('backups:change')}
            </Button>
          </div>
        )}
        {inst.state === 'running' && (
          <p className="mt-2 text-sm text-muted">{t('backups:theServerKeepsRunningDuring')}</p>
        )}
      </Card>

      {backups.isPending ? (
        <Spinner label={t('backups:loadingBackups')} />
      ) : backups.error ? (
        <Alert tone="critical">{backups.error.message}</Alert>
      ) : backups.data.backups.length === 0 ? (
        <Card>
          <p className="text-sm text-muted">{t('backups:noBackupsYetABackup')}</p>
        </Card>
      ) : (
        <ul className="flex flex-col gap-2" aria-label={t('backups:backups')}>
          {backups.data.backups.map((b) => row(b, false))}
        </ul>
      )}
      {backups.data && backups.data.onlyOnDisk.length > 0 && (
        <section className="flex flex-col gap-2">
          <h2 className="font-semibold">{t('backups:onlyOnTheDisk')}</h2>
          <p className="text-sm text-muted">{t('backups:onlyOnTheDiskHint')}</p>
          <ul className="flex flex-col gap-2" aria-label={t('backups:onlyOnTheDisk')}>
            {backups.data.onlyOnDisk.map((b) => row(b, true))}
          </ul>
        </section>
      )}
      {ops.pin.error && <Alert tone="critical">{ops.pin.error.message}</Alert>}

      <CreateDialog id={id} open={creating} onClose={() => setCreating(false)} />
      {backups.data && editingPolicy && (
        <PolicyDialog id={id} current={backups.data.retention} onClose={() => setEditingPolicy(false)} />
      )}
      {restoring && <RestoreDialog id={id} inst={inst} picked={restoring} onClose={() => setRestoring(null)} />}
      <ConfirmDialog
        open={deleting !== null}
        onClose={() => setDeleting(null)}
        onConfirm={() =>
          deleting &&
          ops.remove.mutate(
            { backupId: deleting.b.id, onDisk: deleting.onDisk },
            { onSuccess: () => setDeleting(null) },
          )
        }
        title={deleting?.onDisk ? t('backups:deleteCopy') : t('backups:deleteBackup')}
        confirmLabel={t('backups:delete')}
        danger
        pending={ops.remove.isPending}
        error={ops.remove.error?.message}
      >
        <p>
          {deleting?.onDisk
            ? t('backups:theCopyFromWillBe', { when: formatWhen(deleting.b.createdAt) })
            : t('backups:theBackupFromWillBe', { deleting: deleting && formatWhen(deleting.b.createdAt) })}
        </p>
      </ConfirmDialog>
    </div>
  )
}

function policyText(r: Retention): string {
  const last = t('backups:keepsTheNewestBackups', { keepLast: r.keepLast, count: r.keepLast })
  if (r.keepDaily === 0) return `${last}.`
  return t('backups:plusOneFromEachOf', { last, keepDaily: r.keepDaily, count: r.keepDaily })
}

function BackupRow({
  b,
  id,
  inst,
  onDisk,
  onRestore,
  onDelete,
  onPin,
}: {
  b: Backup
  id: string
  inst: Instance
  onDisk: boolean
  onRestore: () => void
  onDelete?: () => void
  onPin?: () => void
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
                <Pin className="size-3" aria-hidden /> {t('backups:pinned')}
              </span>
            )}
            {b.copied && !onDisk && (
              <span className="inline-flex items-center gap-1 text-xs font-normal text-muted">
                <HardDrive className="size-3" aria-hidden /> {t('backups:alsoOnTheDisk')}
              </span>
            )}
          </p>
          {b.note && <p className="text-sm">{b.note}</p>}
          <p className={clsx('text-sm', b.status === 'failed' ? 'text-danger' : 'text-muted')}>
            {b.status === 'running'
              ? t('backups:backingUp')
              : b.status === 'failed'
                ? t('backups:failed', { error: b.error || t('backups:unknownError') })
                : t('backups:files', {
                    size: formatBytes(b.size),
                    files: b.files,
                    value: b.createdBy ? ' ' + t('backups:by', { createdBy: b.createdBy }) : '',
                  })}
          </p>
        </div>
        {b.status === 'running' && <Spinner label={t('backups:backingUp2')} />}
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
              {t('backups:restore')}
            </Button>
          )}
          {ok && (
            <a
              href={backupDownloadUrl(id, b.id, onDisk)}
              download
              className="inline-flex min-h-11 items-center gap-2 rounded-lg border border-border bg-surface-2 px-4 text-sm font-medium hover:bg-border/60"
            >
              <Download className="size-4" aria-hidden /> {t('backups:download')}
            </a>
          )}
          {ok && onPin && (
            <Button
              variant="ghost"
              icon={b.pinned ? <PinOff className="size-4" /> : <Pin className="size-4" />}
              onClick={onPin}
            >
              {b.pinned ? t('backups:unpin') : t('backups:pin')}
            </Button>
          )}
          {onDelete && (
            <Button
              variant="ghost"
              icon={<Trash2 className="size-4" />}
              onClick={onDelete}
              aria-label={t('backups:deleteTheBackupFrom', { createdAt: formatWhen(b.createdAt) })}
            >
              {t('backups:delete')}
            </Button>
          )}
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
      title={t('backups:backUpNow')}
      footer={
        <>
          <Button variant="secondary" onClick={close}>
            {t('backups:cancel')}
          </Button>
          <Button loading={ops.create.isPending} onClick={() => ops.create.mutate(note.trim(), { onSuccess: close })}>
            {t('backups:startBackup')}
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
          label={t('backups:noteOptional')}
          hint={t('backups:somethingToRecogniseThisBackup')}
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
  const lastErr = Number.isInteger(last) && last >= 1 && last <= 100 ? undefined : t('backups:between1And100')
  const dailyErr = Number.isInteger(daily) && daily >= 0 && daily <= 365 ? undefined : t('backups:between0And365')
  const save = () => {
    if (lastErr || dailyErr) return
    ops.retention.mutate({ keepLast: last, keepDaily: daily }, { onSuccess: onClose })
  }
  return (
    <Dialog
      open
      onClose={onClose}
      title={t('backups:howManyBackupsToKeep')}
      footer={
        <>
          <Button variant="secondary" onClick={onClose}>
            {t('backups:cancel')}
          </Button>
          <Button loading={ops.retention.isPending} onClick={save} disabled={Boolean(lastErr || dailyErr)}>
            {t('backups:save')}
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
          label={t('backups:newestBackupsToKeep')}
          type="number"
          inputMode="numeric"
          min={1}
          max={100}
          value={keepLast}
          onChange={(e) => setKeepLast(e.target.value)}
          error={lastErr}
        />
        <Field
          label={t('backups:daysToKeepOneBackup')}
          hint={t('backups:theNewestBackupOfEach')}
          type="number"
          inputMode="numeric"
          min={0}
          max={365}
          value={keepDaily}
          onChange={(e) => setKeepDaily(e.target.value)}
          error={dailyErr}
        />
        <p className="text-sm text-muted">{t('backups:backupsTheNewRuleDoesnt')}</p>
        {ops.retention.error && <Alert tone="critical">{ops.retention.error.message}</Alert>}
      </form>
    </Dialog>
  )
}

function RestoreDialog({
  id,
  inst,
  picked: { b: backup, onDisk },
  onClose,
}: {
  id: string
  inst: Instance
  picked: Picked
  onClose: () => void
}) {
  const ops = useBackupOps(id)
  const [safety, setSafety] = useState(true)
  const stopped = inst.state === 'stopped' || inst.state === 'crashed'
  return (
    <ConfirmDialog
      open
      onClose={onClose}
      onConfirm={() =>
        ops.restore.mutate({ backupId: backup.id, safetyBackup: safety, onDisk }, { onSuccess: onClose })
      }
      title={t('backups:restoreThisBackup')}
      confirmLabel={t('backups:restore')}
      danger
      pending={ops.restore.isPending}
      error={ops.restore.error?.message}
    >
      <p>
        <Trans
          i18nKey="backups:theServersFilesWillBe"
          values={{ createdAt: formatWhen(backup.createdAt) }}
          components={{ 1: <strong /> }}
        />
      </p>
      {!stopped && <Alert tone="warning">{t('backups:stopTheServerFirstA')}</Alert>}
      <Toggle
        label={t('backups:backUpTheCurrentFiles')}
        hint={t('backups:letsYouUndoTheRestore')}
        checked={safety}
        onChange={setSafety}
      />
    </ConfirmDialog>
  )
}
