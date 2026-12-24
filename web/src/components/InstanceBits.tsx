// SPDX-License-Identifier: AGPL-3.0-or-later
import clsx from 'clsx'
import { Download, Play, RotateCw, Square, Zap } from 'lucide-react'
import { useQuery } from '@tanstack/react-query'
import { useRouteContext } from '@tanstack/react-router'
import { useCallback, useState } from 'react'
import { type Action, type Instance, memoryShortage, templatesQuery, useInstanceAction } from '../api/instances'
import { maintenanceQuery } from '../api/maintenance'
import { availableActions, stateInfo, type StateTone } from '../lib/instances'
import { useNow } from '../lib/useNow'
import { can as allowed } from '../lib/permissions'
import { ChangeVersionDialog } from './ChangeVersion'
import { ConfirmDialog } from './Dialog'
import { MemoryDialog, ProblemText, RestartDialog } from './Running'
import { Alert, Button } from './ui'
import { t } from '../lib/i18n'

const toneClass: Record<StateTone, string> = {
  ok: 'bg-ok/15 text-ok',
  busy: 'bg-info/15 text-info',
  idle: 'bg-surface-2 text-muted',
  bad: 'bg-danger/15 text-danger',
}

const dotClass: Record<StateTone, string> = {
  ok: 'bg-ok',
  busy: 'bg-info animate-pulse',
  idle: 'bg-muted',
  bad: 'bg-danger',
}

export function StateBadge({ inst }: { inst: Pick<Instance, 'state' | 'busy'> }) {
  const info = stateInfo[inst.state] ?? { label: inst.state, tone: 'idle' as const }
  // "running" but not yet answering: the ready line has not appeared.
  return (
    <span
      className={clsx(
        'inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 text-xs font-medium whitespace-nowrap',
        toneClass[info.tone],
      )}
    >
      <span className={clsx('size-1.5 rounded-full', dotClass[info.tone])} aria-hidden />
      {info.label}
      {inst.busy && inst.busy !== inst.state && <span className="font-normal opacity-80">· {inst.busy}</span>}
    </span>
  )
}

/** Why a server is down, and when it comes back on its own. */
export function CrashAlert({ inst }: { inst: Pick<Instance, 'message' | 'crashLoop' | 'restartAt' | 'problem'> }) {
  const now = useNow(1000)
  const left = inst.restartAt ? Math.max(0, Math.ceil((Date.parse(inst.restartAt) - now) / 1000)) : null
  return (
    <Alert
      tone="critical"
      title={inst.crashLoop ? t('instanceBits:theServerKeepsCrashing') : t('instanceBits:theServerCrashed')}
    >
      {inst.problem ? <ProblemText problem={inst.problem} /> : inst.message}
      {left !== null && (
        <>
          {t('instanceBits:restarting', {
            value:
              left > 0
                ? t('instanceBits:in', {
                    value:
                      left < 60
                        ? `${left} s`
                        : t('instanceBits:minS', { left: Math.floor(left / 60), left2: left % 60 }),
                  })
                : t('instanceBits:now'),
          })}
        </>
      )}
    </Alert>
  )
}

/** Start/stop/restart/kill and install, with confirmation for the rough ones. */
export function PowerControls({
  inst,
  compact,
  forceStop = true,
}: {
  inst: Instance
  compact?: boolean
  forceStop?: boolean
}) {
  const act = useInstanceAction(inst.id)
  const { session } = useRouteContext({ from: '/app' })
  const { data: maintenance } = useQuery(maintenanceQuery)
  const [confirm, setConfirm] = useState<Action | null>(null)
  const close = useCallback(() => setConfirm(null), [])
  const avail = availableActions(inst)
  const power = allowed(inst, 'power')
  const manage = allowed(inst, 'instance.manage')
  // The panel refuses these too; this only says so beforehand.
  const held = !session.user.isAdmin && (inst.maintenance || !!maintenance?.on)
  const can = {
    start: power && avail.start && !held,
    stop: power && avail.stop,
    restart: power && avail.restart && !held,
    kill: power && avail.kill,
    install: manage && avail.install,
  }
  const run = (action: Action, force?: boolean) =>
    act.mutate(
      { action, force },
      {
        onSuccess: () => setConfirm(null),
        // The memory question replaces the restart question.
        onError: (e) => memoryShortage(e) && setConfirm(null),
      },
    )
  const pending = (a: Action) => act.isPending && act.variables.action === a
  const shortage = memoryShortage(act.error)
  const installed = !!inst.installedAt
  const { data: templates } = useQuery(templatesQuery)
  // Updating a game with versions checks plugins and worlds first.
  const template = templates?.find((item) => item.id === inst.templateId)
  const versioned = template?.hasVersions ? template : undefined
  const features = template?.features
  // Nobody to warn on a server that is known to be empty.
  const askRestart = !!features?.countdown && inst.players?.online !== 0 && !inst.countdownAt
  const live = inst.state === 'running' || inst.state === 'starting' || inst.state === 'stopping'
  const size = compact ? 'px-3' : ''
  if (!power && !manage) return null
  return (
    <div className="flex flex-col gap-2">
      <div className="flex flex-wrap gap-2">
        {inst.state === 'installing' && !installed ? (
          <Button loading disabled className={size}>
            {t('instanceBits:installing')}
          </Button>
        ) : inst.state === 'new' || inst.state === 'install_failed' ? (
          manage && (
            <Button
              icon={<Download className="size-4" />}
              onClick={() => run('install')}
              loading={pending('install')}
              disabled={!can.install}
              className={size}
            >
              {t('instanceBits:install')}
            </Button>
          )
        ) : (
          <>
            {!live && power && (
              <Button
                icon={<Play className="size-4" />}
                onClick={() => run('start')}
                loading={pending('start')}
                disabled={!can.start}
                className={size}
              >
                {t('instanceBits:start')}
              </Button>
            )}
            {inst.state === 'sleeping' && power && (
              <Button
                variant="secondary"
                icon={<Square className="size-4" />}
                onClick={() => run('stop')}
                loading={pending('stop')}
                className={size}
              >
                {t('instanceBits:stayStopped')}
              </Button>
            )}
            {live && power && (
              <>
                <Button
                  variant="secondary"
                  icon={<Square className="size-4" />}
                  onClick={() => run('stop')}
                  loading={pending('stop') || inst.state === 'stopping'}
                  disabled={!can.stop}
                  className={size}
                >
                  {t('instanceBits:stop')}
                </Button>
                <Button
                  variant="secondary"
                  icon={<RotateCw className="size-4" />}
                  onClick={() => (askRestart ? setConfirm('restart') : run('restart'))}
                  loading={pending('restart')}
                  disabled={!can.restart}
                  className={size}
                >
                  {t('instanceBits:restart')}
                </Button>
              </>
            )}
            {!compact && forceStop && live && power && (
              <Button
                variant="ghost"
                icon={<Zap className="size-4" />}
                onClick={() => setConfirm('kill')}
                disabled={!can.kill}
              >
                {t('instanceBits:kill')}
              </Button>
            )}
            {!compact && !live && installed && manage && (
              <Button
                variant="ghost"
                icon={<Download className="size-4" />}
                onClick={() => setConfirm('install')}
                disabled={!can.install}
              >
                {t('instanceBits:update')}
              </Button>
            )}
          </>
        )}
      </div>
      {act.error && !confirm && !shortage && <Alert tone="critical">{act.error.message}</Alert>}
      {shortage && act.variables && (
        <MemoryDialog
          shortage={shortage}
          isAdmin={session.user.isAdmin}
          restart={act.variables.action === 'restart'}
          pending={act.isPending}
          onAnyway={() => run(act.variables.action, true)}
          onClose={() => act.reset()}
        />
      )}
      {confirm === 'restart' && (
        <RestartDialog
          inst={inst}
          pending={pending('restart')}
          error={act.error?.message}
          onNow={() => run('restart')}
          onClose={close}
        />
      )}
      <ConfirmDialog
        open={confirm === 'kill'}
        onClose={() => setConfirm(null)}
        onConfirm={() => run('kill')}
        title={t('instanceBits:killTheServer')}
        confirmLabel={t('instanceBits:kill')}
        danger
        pending={pending('kill')}
        error={confirm ? act.error?.message : undefined}
      >
        <p>{t('instanceBits:theServerProcessIsStopped')}</p>
        <p className="text-muted">{t('instanceBits:useStopForAClean')}</p>
      </ConfirmDialog>
      {confirm === 'install' && versioned && <ChangeVersionDialog inst={inst} template={versioned} onClose={close} />}
      <ConfirmDialog
        open={confirm === 'install' && !versioned}
        onClose={() => setConfirm(null)}
        onConfirm={() => run('install')}
        title={t('instanceBits:updateTheServer')}
        confirmLabel={t('instanceBits:update')}
        pending={pending('install')}
        error={confirm ? act.error?.message : undefined}
      >
        <p>{t('instanceBits:theServerSoftwareIsDownloaded')}</p>
      </ConfirmDialog>
    </div>
  )
}
