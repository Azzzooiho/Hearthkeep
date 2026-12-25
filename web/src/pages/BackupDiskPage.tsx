// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import clsx from 'clsx'
import { ArchiveRestore, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { backupDiskQuery, useBackupDisk, type BackupDisk, type CopiedServer } from '../api/backupDisk'
import { statusQuery } from '../api/hooks'
import { BackupDiskProblem } from '../components/BackupDiskWarning'
import { CopyLine } from '../components/CopyLine'
import { ConfirmDialog } from '../components/Dialog'
import { Toggle } from '../components/forms'
import { Trans } from '../components/Trans'
import { Alert, Button, Card, CardTitle, Field, Meter, Spinner } from '../components/ui'
import { formatBytes, usedPercent } from '../lib/format'
import { t } from '../lib/i18n'

const guideURL = 'https://github.com/Azzzooiho/hearthkeep/blob/main/docs/backup-disk.md'
const dockerGuideURL = 'https://github.com/Azzzooiho/hearthkeep/blob/main/docs/docker.md#backup-disk'
const command = 'hearthkeep backup-disk'

const when = (iso: string) => new Date(iso).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' })

/** Admin page: the USB disk that gets a copy of every backup. */
export function BackupDiskPage() {
  const { data, error } = useQuery(backupDiskQuery)
  return (
    <div className="flex flex-col gap-5">
      <div>
        <h1 className="text-2xl font-semibold tracking-tight">{t('backupDisk:title')}</h1>
        <p className="mt-1 max-w-prose text-muted">{t('backupDisk:intro')}</p>
      </div>
      {data ? (
        <>
          <BackupDiskProblem disk={data} />
          {data.state === 'ready' || data.enabled ? <DiskCard disk={data} /> : <SetUpCard />}
          {data.state === 'ready' && <ServersCard disk={data} />}
          {data.state === 'ready' && (
            <KeepCard key={`${data.retention.keepLast}/${data.retention.keepDaily}`} disk={data} />
          )}
        </>
      ) : error ? (
        <Alert tone="critical">{error.message}</Alert>
      ) : (
        <Spinner />
      )}
    </div>
  )
}

function LookAgain() {
  const { check } = useBackupDisk()
  return (
    <>
      <div>
        <Button variant="secondary" loading={check.isPending} onClick={() => check.mutate()}>
          {t('backupDisk:lookAgain')}
        </Button>
      </div>
      {check.error && <Alert tone="critical">{check.error.message}</Alert>}
    </>
  )
}

function SetUpCard() {
  const b = { 1: <strong /> }
  const container = useQuery(statusQuery).data?.container
  if (container)
    return (
      <Card>
        <CardTitle>{t('backupDisk:setUp')}</CardTitle>
        <div className="flex flex-col gap-4">
          <p>{t('backupDisk:docker')}</p>
          <a href={dockerGuideURL} target="_blank" rel="noreferrer" className="text-sm font-medium text-accent">
            {t('backupDisk:dockerGuide')}
          </a>
          <LookAgain />
        </div>
      </Card>
    )
  return (
    <Card>
      <CardTitle>{t('backupDisk:setUp')}</CardTitle>
      <div className="flex flex-col gap-4">
        <Alert tone="warning">{t('backupDisk:erases')}</Alert>
        <ol className="flex list-decimal flex-col gap-3 pl-5">
          <li>{t('backupDisk:step1')}</li>
          <li>
            <Trans i18nKey="backupDisk:step2" components={b} />
          </li>
          <li>
            <p className="mb-2">{t('backupDisk:step3')}</p>
            <CopyLine text={command} label={t('backupDisk:copyCommand')} />
            <p className="mt-2 text-sm text-muted">{t('backupDisk:notFound')}</p>
          </li>
          <li>{t('backupDisk:step4')}</li>
        </ol>
        <LookAgain />
        <a href={guideURL} target="_blank" rel="noreferrer" className="text-sm font-medium text-accent">
          {t('backupDisk:guide')}
        </a>
      </div>
    </Card>
  )
}

function DiskCard({ disk }: { disk: BackupDisk }) {
  const { save } = useBackupDisk()
  const ready = disk.state === 'ready'
  return (
    <Card>
      <div className="flex flex-col gap-4">
        <p role="status" className="flex items-center gap-2 font-medium">
          <span className={clsx('size-3 shrink-0 rounded-full', ready ? 'bg-ok' : 'bg-warn')} aria-hidden />
          {ready
            ? t('backupDisk:connected')
            : disk.state === 'failed'
              ? t('backupDisk:notWorking')
              : t('backupDisk:notConnected')}
        </p>
        {ready && (
          <>
            <Meter
              label={t('backupDisk:space')}
              value={usedPercent(disk.total, disk.free)}
              detail={t('backupDisk:spaceDetail', { free: formatBytes(disk.free), total: formatBytes(disk.total) })}
            />
            <p className="text-sm text-muted">
              {!disk.enabled
                ? t('backupDisk:off')
                : disk.copying
                  ? t('backupDisk:copying', { name: disk.copying })
                  : disk.waiting > 0
                    ? t('backupDisk:waiting', { count: disk.waiting })
                    : t('backupDisk:allCopied')}
            </p>
          </>
        )}
        <Toggle
          label={t('backupDisk:turnOn')}
          hint={t('backupDisk:turnOnHint')}
          checked={disk.enabled}
          disabled={save.isPending}
          onChange={(enabled) => save.mutate({ enabled, retention: disk.retention })}
        />
        {save.error && <Alert tone="critical">{save.error.message}</Alert>}
        {ready ? <p className="text-sm text-muted">{t('backupDisk:readable')}</p> : <LookAgain />}
      </div>
    </Card>
  )
}

function KeepCard({ disk }: { disk: BackupDisk }) {
  const { save } = useBackupDisk()
  const [last, setLast] = useState(String(disk.retention.keepLast))
  const [daily, setDaily] = useState(String(disk.retention.keepDaily))
  const keepLast = Number(last)
  const keepDaily = Number(daily)
  const lastOk = last !== '' && Number.isInteger(keepLast) && keepLast >= 1 && keepLast <= 100
  const dailyOk = daily !== '' && Number.isInteger(keepDaily) && keepDaily >= 0 && keepDaily <= 365
  const same = keepLast === disk.retention.keepLast && keepDaily === disk.retention.keepDaily
  return (
    <Card>
      <CardTitle>{t('backupDisk:keep')}</CardTitle>
      <form
        className="flex flex-col gap-3"
        onSubmit={(e) => {
          e.preventDefault()
          if (lastOk && dailyOk) save.mutate({ enabled: disk.enabled, retention: { keepLast, keepDaily } })
        }}
      >
        <p className="text-sm text-muted">{t('backupDisk:keepIntro')}</p>
        <div className="grid gap-3 sm:grid-cols-2">
          <Field
            label={t('backupDisk:newest')}
            type="number"
            inputMode="numeric"
            min={1}
            max={100}
            value={last}
            onChange={(e) => setLast(e.target.value)}
            error={lastOk ? undefined : t('backupDisk:between1And')}
          />
          <Field
            label={t('backupDisk:days')}
            hint={t('backupDisk:daysHint')}
            type="number"
            inputMode="numeric"
            min={0}
            max={365}
            value={daily}
            onChange={(e) => setDaily(e.target.value)}
            error={dailyOk ? undefined : t('backupDisk:between0And')}
          />
        </div>
        {!same && <p className="text-sm text-muted">{t('backupDisk:fewer')}</p>}
        {save.error && <Alert tone="critical">{save.error.message}</Alert>}
        <div>
          <Button type="submit" loading={save.isPending} disabled={same || !lastOk || !dailyOk}>
            {t('backupDisk:save')}
          </Button>
        </div>
      </form>
    </Card>
  )
}

function ServersCard({ disk }: { disk: BackupDisk }) {
  const { remove } = useBackupDisk()
  const [bringing, setBringing] = useState<CopiedServer | null>(null)
  const [deleting, setDeleting] = useState<CopiedServer | null>(null)
  return (
    <Card>
      <CardTitle>{t('backupDisk:servers')}</CardTitle>
      {disk.servers.length === 0 ? (
        <p className="text-sm text-muted">{t('backupDisk:noServers')}</p>
      ) : (
        <ul className="flex flex-col divide-y divide-border" aria-label={t('backupDisk:servers')}>
          {disk.servers.map((s) => (
            <li key={s.id} className="flex flex-wrap items-center justify-between gap-3 py-3 first:pt-0 last:pb-0">
              <div className="min-w-0">
                <p className="font-medium break-words">{s.name}</p>
                <p className="text-sm text-muted">{s.game}</p>
                <p className="text-sm text-muted">
                  {t('backupDisk:copies', { count: s.copies, size: formatBytes(s.size) })}
                  {' · '}
                  {t('backupDisk:newestCopy', { when: when(s.newest) })}
                </p>
                {!s.known && !s.canAdd && <p className="text-sm">{t('backupDisk:unknownGame')}</p>}
              </div>
              {s.known ? (
                <span className="text-sm text-muted">{t('backupDisk:here')}</span>
              ) : (
                <div className="flex flex-wrap items-center gap-2">
                  <span className="text-sm text-muted">{t('backupDisk:notHere')}</span>
                  <Button
                    icon={<ArchiveRestore className="size-4" />}
                    disabled={!s.canAdd}
                    onClick={() => setBringing(s)}
                  >
                    {t('backupDisk:bringBack')}
                  </Button>
                  <Button
                    variant="ghost"
                    icon={<Trash2 className="size-4" />}
                    onClick={() => {
                      remove.reset()
                      setDeleting(s)
                    }}
                  >
                    {t('backupDisk:delete')}
                  </Button>
                </div>
              )}
            </li>
          ))}
        </ul>
      )}
      {bringing && <BringBackDialog server={bringing} onClose={() => setBringing(null)} />}
      <ConfirmDialog
        open={deleting !== null}
        onClose={() => setDeleting(null)}
        onConfirm={() => deleting && remove.mutate(deleting.id, { onSuccess: () => setDeleting(null) })}
        title={t('backupDisk:deleteTitle', { name: deleting?.name })}
        confirmLabel={t('backupDisk:delete')}
        danger
        pending={remove.isPending}
        error={remove.error?.message}
      >
        <p>{t('backupDisk:deleteText', { count: deleting?.copies ?? 0 })}</p>
      </ConfirmDialog>
    </Card>
  )
}

function BringBackDialog({ server: s, onClose }: { server: CopiedServer; onClose: () => void }) {
  const { bringBack } = useBackupDisk()
  const navigate = useNavigate()
  const [accepted, setAccepted] = useState(false)
  return (
    <ConfirmDialog
      open
      onClose={onClose}
      onConfirm={() =>
        bringBack.mutate(
          { id: s.id, acceptEula: accepted },
          { onSuccess: (inst) => void navigate({ to: '/instances/$id', params: { id: inst.id } }) },
        )
      }
      title={t('backupDisk:bringBackTitle', { name: s.name })}
      confirmLabel={t('backupDisk:bringBack')}
      pending={bringBack.isPending}
      error={bringBack.error?.message}
    >
      <p>{t('backupDisk:bringBackText', { when: when(s.newest) })}</p>
      <p>{t('backupDisk:peopleNote')}</p>
      {s.eula && (
        <label className="flex min-h-11 items-center gap-3">
          <input
            type="checkbox"
            className="size-5 accent-accent"
            checked={accepted}
            onChange={(e) => setAccepted(e.target.checked)}
          />
          <span>
            <Trans
              i18nKey="backupDisk:accept"
              components={{ 1: <a href={s.eula} target="_blank" rel="noreferrer" className="text-accent underline" /> }}
            />
          </span>
        </label>
      )}
    </ConfirmDialog>
  )
}
