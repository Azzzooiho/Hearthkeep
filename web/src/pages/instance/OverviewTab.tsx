// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate, useParams, useRouteContext } from '@tanstack/react-router'
import { ArrowRight, Copy, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { instanceQuery, useCloneInstance, useDeleteInstance, usePatchInstance } from '../../api/instances'
import { useInstanceTemplate } from '../../api/games'
import { ActivityFeed } from '../../components/ActivityFeed'
import { ConfirmDialog, Dialog } from '../../components/Dialog'
import { Toggle } from '../../components/forms'
import { MaintenanceToggle } from '../../components/Maintenance'
import { MemoryAdviceCard } from '../../components/MemoryAdviceCard'
import { CompressedMemory, ResourcesBody, SleepSettings } from '../../components/Running'
import { Alert, Button, Card, CardTitle, Field } from '../../components/ui'
import { LookCard } from '../../look/LookCard'
import { can, canPanel } from '../../lib/permissions'
import { formatDuration } from '../../lib/instances'
import { useNow } from '../../lib/useNow'
import { Trans } from '../../components/Trans'
import { t } from '../../lib/i18n'

export function OverviewTab() {
  const { id } = useParams({ from: '/app/instances/$id' })
  const { data: inst } = useQuery(instanceQuery(id))
  const now = useNow()
  if (!inst) return null
  const running = inst.state === 'running'
  return (
    <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
      <Card>
        <CardTitle>{t('overview:status')}</CardTitle>
        <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 text-sm">
          <dt className="text-muted">{t('overview:players')}</dt>
          <dd className="tabular-nums">
            {running && inst.players ? t('overview:of', { online: inst.players.online, max: inst.players.max }) : '–'}
            {running && inst.players && inst.players.names.length > 0 && (
              <span className="block text-muted">{inst.players.names.join(', ')}</span>
            )}
          </dd>
          <dt className="text-muted">{t('overview:uptime')}</dt>
          <dd>{running && inst.startedAt ? formatDuration(now - Date.parse(inst.startedAt)) : '–'}</dd>
          {inst.state !== 'running' && inst.exitCode != null && (
            <>
              <dt className="text-muted">{t('overview:lastExit')}</dt>
              <dd>
                {t('overview:code', { exitCode: inst.exitCode })}
                {inst.oomKilled && <span className="text-danger">{t('overview:outOfMemory')}</span>}
              </dd>
            </>
          )}
          <dt className="text-muted">{t('overview:installed')}</dt>
          <dd>
            {inst.installedAt
              ? t('overview:on', {
                  value: Object.entries(inst.installed ?? {})
                    .filter(([k]) => ['flavor', 'version', 'loader', 'java'].includes(k))
                    .map(([k, v]) => (k === 'java' ? t('overview:java', { v }) : v))
                    .join(' '),
                  value2: new Date(inst.installedAt).toLocaleDateString(),
                })
              : t('overview:notYet')}
          </dd>
        </dl>
        {inst.oomKilled && !inst.problem && inst.state !== 'running' && (
          <div className="mt-3">
            <Alert tone="warning">{t('overview:theServerRanOutOf')}</Alert>
          </div>
        )}
      </Card>

      <Card>
        <CardTitle>{t('overview:howToJoin')}</CardTitle>
        <p className="text-sm text-muted">{t('overview:theAddressAndTheSteps')}</p>
        <Link
          to="/instances/$id/join"
          params={{ id }}
          className="mt-3 inline-flex min-h-11 items-center gap-2 rounded-lg border border-border bg-surface-2 px-4 text-sm font-medium"
        >
          {t('overview:showHowToJoin')} <ArrowRight className="size-4" aria-hidden />
        </Link>
      </Card>

      <Card>
        <CardTitle>{t('overview:resources')}</CardTitle>
        <ResourcesBody inst={inst} />
      </Card>
      <MemoryAdviceCard inst={inst} />

      <UploadCard />
      <LookCard inst={inst} />
      <ManageCard />
      <ActivityFeed instance={id} className="lg:col-span-2" />
    </div>
  )
}

// UploadCard explains which program files the user must upload themselves,
// for templates the panel cannot download (for example the official
// Assetto Corsa server).
function UploadCard() {
  const { id } = useParams({ from: '/app/instances/$id' })
  const { data: inst } = useQuery(instanceQuery(id))
  const tpl = useInstanceTemplate(inst)
  const upload = tpl?.upload
  if (!inst || !upload) return null
  return (
    <Card>
      <CardTitle>{t('overview:serverFilesToUpload')}</CardTitle>
      <p className="text-sm whitespace-pre-line">{upload.instructions}</p>
      {upload.requires && upload.requires.length > 0 && (
        <p className="mt-3 text-sm">
          <Trans
            i18nKey="overview:theServerCantStartUntil"
            values={{ value: upload.requires.join(', ') }}
            components={{ 1: <span className="font-mono" /> }}
          />
        </p>
      )}
      {can(inst, 'files.write') && (
        <Link to="/instances/$id/files" params={{ id }} className="mt-3 inline-block text-sm text-accent underline">
          {t('overview:openTheFileManager')}
        </Link>
      )}
    </Card>
  )
}

function ManageCard() {
  const { id } = useParams({ from: '/app/instances/$id' })
  const { data: inst } = useQuery(instanceQuery(id))
  const navigate = useNavigate()
  const patch = usePatchInstance(id)
  const del = useDeleteInstance(id)
  const clone = useCloneInstance(id)
  const [renaming, setRenaming] = useState(false)
  const [name, setName] = useState('')
  const [cloning, setCloning] = useState(false)
  const [cloneName, setCloneName] = useState('')
  const [deleting, setDeleting] = useState(false)
  const [confirmText, setConfirmText] = useState('')
  const { session } = useRouteContext({ from: '/app' })
  if (!inst || !can(inst, 'instance.manage')) return null
  const live = inst.state === 'running' || inst.state === 'starting' || inst.state === 'stopping' || !!inst.busy
  const mayClone = canPanel(session, 'instances.create')
  return (
    <Card className="lg:col-span-2">
      <CardTitle>{t('overview:manage')}</CardTitle>
      <div className="rows flex flex-col gap-5">
        <Toggle
          label={t('overview:startWithThePanel')}
          hint={t('overview:startThisServerWhenThe')}
          checked={inst.autostart}
          onChange={(v) => patch.mutate({ autostart: v })}
          disabled={patch.isPending}
        />
        <Toggle
          label={t('overview:restartAfterACrash')}
          hint={t('overview:waits10SecondsThenLonger')}
          checked={inst.restartOnCrash}
          onChange={(v) => patch.mutate({ restartOnCrash: v })}
          disabled={patch.isPending}
        />
        <SleepSettings inst={inst} />
        <CompressedMemory inst={inst} />
        {session.user.isAdmin && <MaintenanceToggle inst={inst} />}
        {patch.error && !renaming && <Alert tone="critical">{patch.error.message}</Alert>}
        <div className="flex flex-wrap gap-2">
          <Button
            variant="secondary"
            onClick={() => {
              setName(inst.name)
              patch.reset()
              setRenaming(true)
            }}
          >
            {t('overview:rename')}
          </Button>
          {mayClone && (
            <Button
              variant="secondary"
              icon={<Copy className="size-4" />}
              disabled={live}
              onClick={() => {
                setCloneName(t('overview:copy', { name: inst.name }).slice(0, 64))
                clone.reset()
                setCloning(true)
              }}
            >
              {t('overview:clone')}
            </Button>
          )}
          <Button
            variant="danger"
            icon={<Trash2 className="size-4" />}
            disabled={live}
            onClick={() => {
              setConfirmText('')
              del.reset()
              setDeleting(true)
            }}
          >
            {t('overview:delete')}
          </Button>
        </div>
        {live && <p className="text-sm text-muted">{t('overview:stopTheServerToClone')}</p>}
      </div>

      <Dialog
        open={renaming}
        onClose={() => setRenaming(false)}
        title={t('overview:renameServer')}
        footer={
          <>
            <Button variant="secondary" onClick={() => setRenaming(false)}>
              {t('overview:cancel')}
            </Button>
            <Button
              loading={patch.isPending}
              disabled={!name.trim()}
              onClick={() => patch.mutate({ name: name.trim() }, { onSuccess: () => setRenaming(false) })}
            >
              {t('overview:save')}
            </Button>
          </>
        }
      >
        <div className="flex flex-col gap-3">
          <Field label={t('overview:name')} value={name} maxLength={64} onChange={(e) => setName(e.target.value)} />
          {patch.error && <Alert tone="critical">{patch.error.message}</Alert>}
        </div>
      </Dialog>

      <Dialog
        open={cloning}
        onClose={() => setCloning(false)}
        title={t('overview:cloneServer')}
        footer={
          <>
            <Button variant="secondary" onClick={() => setCloning(false)}>
              {t('overview:cancel')}
            </Button>
            <Button
              loading={clone.isPending}
              disabled={!cloneName.trim()}
              onClick={() =>
                clone.mutate(cloneName.trim(), {
                  onSuccess: (c) => {
                    setCloning(false)
                    void navigate({ to: '/instances/$id', params: { id: c.id } })
                  },
                })
              }
            >
              {t('overview:clone')}
            </Button>
          </>
        }
      >
        <div className="flex flex-col gap-3 text-sm">
          <p>{t('overview:theCopyGetsAllFiles')}</p>
          <Field
            label={t('overview:nameOfTheCopy')}
            value={cloneName}
            maxLength={64}
            onChange={(e) => setCloneName(e.target.value)}
          />
          {clone.error && <Alert tone="critical">{clone.error.message}</Alert>}
        </div>
      </Dialog>

      <ConfirmDialog
        open={deleting}
        onClose={() => setDeleting(false)}
        onConfirm={() => {
          if (confirmText !== inst.name) return
          del.mutate(undefined, { onSuccess: () => void navigate({ to: '/instances' }) })
        }}
        title={t('overview:deleteServer')}
        confirmLabel={t('overview:deleteForever')}
        danger
        pending={del.isPending}
        error={del.error?.message}
      >
        <p>
          <Trans i18nKey="overview:thisDeletesWithAllIts" values={{ name: inst.name }} components={{ 1: <strong /> }} />
        </p>
        <Field
          label={t('overview:typeTheServersNameTo')}
          value={confirmText}
          onChange={(e) => setConfirmText(e.target.value)}
          placeholder={inst.name}
          autoComplete="off"
        />
      </ConfirmDialog>
    </Card>
  )
}
