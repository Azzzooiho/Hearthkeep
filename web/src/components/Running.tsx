// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Link, useRouteContext } from '@tanstack/react-router'
import clsx from 'clsx'
import {
  type Instance,
  type MemoryShortage,
  resourcesQuery,
  useCancelCountdown,
  useCountdown,
  useInstanceAction,
  useLiveUsage,
  usePatchInstance,
} from '../api/instances'
import { useInstanceTemplate } from '../api/games'
import { formatBytes, formatLiveBytes } from '../lib/format'
import { formatDuration, timeLeft } from '../lib/instances'
import { can } from '../lib/permissions'
import { useNow } from '../lib/useNow'
import { useState } from 'react'
import type { Schemas } from '../api/client'
import { machineMemoryQuery, useSetMachineMemory } from '../api/machineMemory'
import { Dialog } from './Dialog'
import { SelectField, Toggle } from './forms'
import { Alert, Button, Meter } from './ui'
import { Trans } from './Trans'
import { t } from '../lib/i18n'

/** How far a start or download is. The time comes only from this server's earlier starts. */
export function StartProgress({
  inst,
}: {
  inst: Pick<Instance, 'progress' | 'state' | 'name' | 'startedAt' | 'typicalStart'>
}) {
  const starting = inst.state === 'starting'
  const usual = starting && inst.startedAt ? inst.typicalStart : undefined
  const now = useNow(usual ? 1000 : 30_000)
  const p = inst.progress
  if (!starting && !(p && inst.state === 'installing')) return null
  const detail = p?.total
    ? t('running:of', { done: p.done ?? 0, total: p.total })
    : p?.percent != null
      ? `${p.percent}%`
      : ''
  const part = p?.total ? (p.done ?? 0) / p.total : (p?.percent ?? 0) / 100
  // Without steps, as in a download, the bar is the percentage alone.
  let value = p?.steps && p.step ? ((p.step - 1 + Math.min(1, part)) / p.steps) * 100 : part * 100
  let left = ''
  if (usual && inst.startedAt) {
    const gone = Math.max(0, (now - new Date(inst.startedAt).getTime()) / 1000)
    left = timeLeft(usual - gone)
    value = Math.max(value, Math.min(95, (gone / usual) * 100))
  }
  return (
    <div className="rounded-lg border border-border bg-surface p-3 text-sm" role="status">
      {starting && (
        <p className="mb-1 text-base font-medium" title={left && t('running:basedOnEarlierStarts')}>
          {t('running:wakingUp', { name: inst.name })}
          {left && <span className="font-normal text-muted">, {left}</span>}
        </p>
      )}
      {p && (
        <div className="mb-2 flex flex-wrap justify-between gap-x-3">
          <span className={starting ? 'text-muted' : 'font-medium'}>{p.label}…</span>
          <span className="text-muted tabular-nums">
            {detail}
            {detail && p.steps ? ' · ' : ''}
            {p.steps ? t('running:stepOf', { step: p.step, steps: p.steps }) : ''}
          </span>
        </div>
      )}
      {(p || left) && (
        <div className="h-2 overflow-hidden rounded-full bg-surface-2" aria-hidden>
          <div className="h-full rounded-full bg-accent transition-all" style={{ width: `${Math.max(3, value)}%` }} />
        </div>
      )}
    </div>
  )
}

/** A known problem in plain words, with what to do about it. */
export function ProblemText({ problem }: { problem: { title: string; fix: string } }) {
  return (
    <>
      <span className="block font-medium">{problem.title}</span>
      <span className="block">{problem.fix}</span>
    </>
  )
}

/** A failure: the first line for people, the rest behind a click. */
export function FailureText({ text }: { text: string }) {
  const [first, ...rest] = text.split('\n')
  if (!rest.length) return <>{first}</>
  return (
    <>
      <span className="block">{first}</span>
      <details>
        <summary className="flex min-h-11 w-fit cursor-pointer items-center font-medium">
          {t('running:technicalDetails')}
        </summary>
        <code className="block font-mono text-xs break-words whitespace-pre-wrap">{rest.join('\n')}</code>
      </details>
    </>
  )
}

/** Problems of a running server that did not stop it. */
export function Notices({ inst }: { inst: Pick<Instance, 'notices' | 'state'> }) {
  if (!inst.notices?.length || inst.state === 'crashed') return null
  return (
    <Alert tone="warning" title={t('running:somethingNeedsYourAttention')}>
      <ul className="mt-1 flex flex-col gap-2">
        {inst.notices.map((n) => (
          <li key={n.title}>
            <ProblemText problem={n} />
          </li>
        ))}
      </ul>
    </Alert>
  )
}

/** What the server is waiting for: a restart, an empty server's stop, or a player. */
export function WaitingNote({ inst }: { inst: Instance }) {
  const now = useNow(1000)
  const cancel = useCancelCountdown(inst.id)
  if (inst.countdownAt) {
    const left = Math.max(0, Math.ceil((Date.parse(inst.countdownAt) - now) / 1000))
    return (
      <Alert
        tone="info"
        title={t('running:restartingIn', {
          value: left < 60 ? `${left} s` : t('running:minS', { left: Math.floor(left / 60), left2: left % 60 }),
        })}
      >
        {t('running:playersSeeMessagesInThe')}
        {can(inst, 'power') && (
          <div className="mt-2">
            <Button variant="secondary" loading={cancel.isPending} onClick={() => cancel.mutate()}>
              {t('running:cancelTheRestart')}
            </Button>
          </div>
        )}
        {cancel.error && <p className="mt-2 text-danger">{cancel.error.message}</p>}
      </Alert>
    )
  }
  if (inst.state === 'sleeping') {
    return (
      <Alert tone={inst.message ? 'warning' : 'info'} title={t('running:theServerIsAsleep')}>
        {inst.message || t('running:itUsesNoMemoryNow')}
      </Alert>
    )
  }
  if (inst.emptyStopAt) {
    const left = Date.parse(inst.emptyStopAt) - now
    return (
      <p className="text-sm text-muted">
        {t('running:nobodyIsPlayingTheServer', {
          value: inst.wakeOnJoin ? t('running:goesToSleep') : t('running:stops'),
          value2: left > 60_000 ? t('running:in', { left: formatDuration(left) }) : t('running:inAboutAMinute'),
        })}
      </p>
    )
  }
  return null
}

/** Shown when a start would overload the machine's memory. */
export function MemoryDialog({
  shortage,
  isAdmin,
  restart,
  pending,
  error,
  onAnyway,
  onClose,
}: {
  shortage: MemoryShortage
  isAdmin: boolean
  restart: boolean
  pending: boolean
  error?: string
  onAnyway: () => void
  onClose: () => void
}) {
  const tooBig = shortage.need > shortage.total
  return (
    <Dialog
      open
      onClose={onClose}
      title={t('running:notEnoughMemory')}
      footer={
        <>
          <Button variant="secondary" onClick={onClose}>
            {t('running:close')}
          </Button>
          {isAdmin && (
            <Button variant="danger" loading={pending} onClick={onAnyway}>
              {restart ? t('running:restartAnyway') : t('running:startAnyway')}
            </Button>
          )}
        </>
      }
    >
      <div className="flex flex-col gap-3 text-sm">
        <p>
          <Trans
            i18nKey="running:thisServerNeedsAboutBut"
            values={{
              need: formatBytes(shortage.need),
              free: formatBytes(shortage.free),
              tooBig: tooBig && ' ' + t('running:theWholeMachineHasSo', { total: formatBytes(shortage.total) }),
            }}
            components={{ 1: <strong />, 2: <strong /> }}
          />
        </p>
        {!tooBig && shortage.stoppable.length > 0 && (
          <>
            <p>{t('running:stopOneOfTheseFirst')}</p>
            <ul className="flex flex-col gap-2">
              {shortage.stoppable.slice(0, 3).map((s) => (
                <StoppableRow key={s.id} server={s} />
              ))}
            </ul>
          </>
        )}
        {isAdmin && (
          <>
            <Link to="/shelf" onClick={onClose} className="inline-flex min-h-11 items-center font-medium text-accent">
              {t('running:seeWhatFits')}
            </Link>
            <p className="text-muted">{t('running:startingAnywayCanSlowEverything')}</p>
          </>
        )}
        {error && <Alert tone="critical">{error}</Alert>}
      </div>
    </Dialog>
  )
}

function StoppableRow({ server: s }: { server: MemoryShortage['stoppable'][number] }) {
  const stop = useInstanceAction(s.id)
  return (
    <li className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-border p-2">
      <span>
        <span className="font-medium">{s.name}</span>
        <span className="block text-muted">
          {t('running:freesAbout', {
            frees: formatBytes(s.frees),
            value: !s.enough && t('running:notEnoughAlone'),
            value2:
              s.players != null &&
              ` · ${s.players === 1 ? '1 player' : s.players === 0 ? t('running:nobodyPlaying') : t('running:players', { players: s.players })}`,
          })}
        </span>
        {stop.error && <span className="block text-danger">{stop.error.message}</span>}
      </span>
      {s.canStop && (
        <Button
          variant="secondary"
          loading={stop.isPending}
          disabled={stop.isSuccess}
          onClick={() => stop.mutate({ action: 'stop' })}
        >
          {stop.isSuccess ? t('running:stopping') : t('running:stop', { name: s.name })}
        </Button>
      )}
    </li>
  )
}

/** Asks whether to warn players before a restart. */
export function RestartDialog({
  inst,
  pending,
  error,
  onNow,
  onClose,
}: {
  inst: Instance
  pending: boolean
  error?: string
  onNow: () => void
  onClose: () => void
}) {
  const countdown = useCountdown(inst.id)
  const [minutes, setMinutes] = useState('5')
  const n = inst.players?.online
  return (
    <Dialog
      open
      onClose={onClose}
      title={t('running:restartTheServer')}
      footer={
        <>
          <Button variant="secondary" loading={pending} onClick={onNow}>
            {t('running:restartNow')}
          </Button>
          <Button
            loading={countdown.isPending}
            onClick={() => countdown.mutate(Number(minutes), { onSuccess: onClose })}
          >
            {t('running:warnPlayersFirst')}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-3 text-sm">
        <p>
          {t('running:aWarningGivesPlayersTime', { value: n ? t('running:playersAreOnline', { count: n }) + ' ' : '' })}
        </p>
        <SelectField
          label={t('running:restartAfter')}
          value={minutes}
          onChange={(e) => setMinutes(e.target.value)}
          options={[1, 2, 5, 10, 15, 30].map((m) => ({
            value: String(m),
            label: m === 1 ? '1 minute' : t('running:minutes', { m }),
          }))}
        />
        {(error || countdown.error) && <Alert tone="critical">{error || countdown.error?.message}</Alert>}
      </div>
    </Dialog>
  )
}

const waits = [5, 10, 15, 30, 60, 120, 240]

/** Stop when nobody plays, and wake up for players. */
export function SleepSettings({ inst }: { inst: Instance }) {
  const patch = usePatchInstance(inst.id)
  const features = useInstanceTemplate(inst)?.features
  if (!features?.stopWhenEmpty) return null
  const minutes = inst.stopWhenEmpty ?? 0
  const options = [...new Set([...waits, ...(minutes ? [minutes] : [])])].sort((a, b) => a - b)
  return (
    <div className="flex flex-col gap-4">
      <SelectField
        label={t('running:stopWhenNobodyPlays')}
        hint={t('running:savesTheWorldAndStops')}
        value={String(minutes)}
        disabled={patch.isPending}
        onChange={(e) => {
          const m = Number(e.target.value)
          patch.mutate(m === 0 ? { stopWhenEmpty: 0, wakeOnJoin: false } : { stopWhenEmpty: m })
        }}
        options={[
          { value: '0', label: t('running:never') },
          ...options.map((m) => ({
            value: String(m),
            label:
              m < 60
                ? t('running:afterMinutes', { m })
                : m % 60
                  ? t('running:afterMinutes', { m })
                  : t('running:after', { m: m / 60, value: m === 60 ? t('running:hour') : t('running:hours') }),
          })),
        ]}
      />
      {features.wakeOnJoin && minutes > 0 && (
        <Toggle
          label={t('running:startAgainWhenAFriend')}
          hint={t('running:worksForPlayersWhoJoined')}
          checked={inst.wakeOnJoin}
          onChange={(v) => patch.mutate({ wakeOnJoin: v })}
          disabled={patch.isPending}
        />
      )}
      {patch.error && <Alert tone="critical">{patch.error.message}</Alert>}
    </div>
  )
}

const compressedGuide = 'https://github.com/Azzzooiho/hearthkeep/blob/main/docs/compressed-memory.md'

export function CompressedGuide() {
  return (
    <a href={compressedGuide} target="_blank" rel="noreferrer" className="text-sm font-medium text-accent">
      {t('running:compressedGuide')}
    </a>
  )
}

/** How much the machine has compressed right now. */
export function SqueezedNow({ memory }: { memory?: Schemas['CompressedView'] }) {
  if (!memory?.sizeBytes) return null
  return (
    <p className="text-sm text-muted">
      {memory.storedBytes > 100 * 1024 * 1024
        ? t('running:compressedNow', { stored: formatBytes(memory.storedBytes), used: formatBytes(memory.usedBytes) })
        : t('running:compressedIdle')}
    </p>
  )
}

/** Lets the system compress memory the game does not use. */
export function CompressedMemory({ inst }: { inst: Instance }) {
  const { session } = useRouteContext({ from: '/app' })
  const patch = usePatchInstance(inst.id)
  const offered = useInstanceTemplate(inst)?.features.compressedMemory ?? false
  const on = offered && inst.compressedMemory
  const memory = useQuery({ ...resourcesQuery(inst.id), enabled: on }).data?.compressed
  const missing = on && memory?.sizeBytes === 0
  const machine = useQuery({ ...machineMemoryQuery, enabled: missing && session.user.isAdmin }).data
  const setMachine = useSetMachineMemory()
  if (!offered) return null
  return (
    <div className="flex flex-col gap-3">
      <Toggle
        label={t('running:compressedMemory')}
        hint={t('running:compressedMemoryHint')}
        checked={inst.compressedMemory}
        onChange={(v) => patch.mutate({ compressedMemory: v })}
        disabled={patch.isPending}
      />
      {missing && (
        <Alert tone="warning" title={t('running:compressedNotReady')}>
          <div className="flex flex-col items-start gap-3">
            {!session.user.isAdmin ? (
              <p>{t('running:compressedAskAdmin')}</p>
            ) : machine && !machine.canChange ? (
              <>
                <p>{t('running:compressedCannot')}</p>
                <Link to="/memory" className="font-medium text-accent">
                  {t('running:compressedWhy')}
                </Link>
              </>
            ) : (
              <>
                <p>{t('running:compressedNotReadyText')}</p>
                <Button loading={setMachine.isPending} onClick={() => setMachine.mutate(true)}>
                  {t('running:compressedTurnOn')}
                </Button>
              </>
            )}
          </div>
        </Alert>
      )}
      {on && <SqueezedNow memory={memory} />}
      {setMachine.data?.on && inst.state === 'running' && <Alert>{t('running:compressedRestart')}</Alert>}
      {(patch.error ?? setMachine.error) && <Alert tone="critical">{(patch.error ?? setMachine.error)?.message}</Alert>}
    </div>
  )
}

/** Memory, last run and disk use. */
export function ResourcesBody({ inst }: { inst: Instance }) {
  const { data } = useQuery(resourcesQuery(inst.id))
  const running = inst.state === 'running'
  const { usage, live } = useLiveUsage(inst)
  const limit = usage?.memoryLimitBytes || data?.memoryLimitBytes || 0
  const run = data?.run
  return (
    <div className="flex flex-col gap-4">
      {usage && (
        <>
          <Meter
            label={t('running:memory')}
            value={limit ? (usage.memoryBytes / limit) * 100 : 0}
            detail={`${formatLiveBytes(usage.memoryBytes)}${limit ? ` / ${formatBytes(limit)}` : ''}`}
          />
          <Meter
            label={t('running:cpu')}
            value={Math.min(100, usage.cpuPercent)}
            detail={t('running:ofOneCore', { value: usage.cpuPercent.toFixed(0) })}
          />
          <p className="flex items-center gap-2 text-xs text-muted">
            <span className={clsx('size-2 shrink-0 rounded-full', live ? 'bg-ok' : 'bg-muted')} aria-hidden />
            {live ? t('running:live') : t('running:notLive')}
          </p>
          {inst.templateId === 'minecraft-java' && (
            <p className="text-xs text-muted">{t('running:minecraftKeepsMemory')}</p>
          )}
        </>
      )}
      <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 text-sm">
        {!running && (
          <>
            <dt className="text-muted">{t('running:memoryItMayUse')}</dt>
            <dd>{data ? (limit ? formatBytes(limit) : t('running:noLimit')) : '–'}</dd>
          </>
        )}
        <dt className="text-muted">{running ? t('running:mostMemoryThisRun') : t('running:mostMemoryLastRun')}</dt>
        <dd>{run?.peakMemoryBytes ? formatBytes(run.peakMemoryBytes) : t('running:notKnownYet')}</dd>
        <dt className="text-muted">{running ? t('running:mostCpuThisRun') : t('running:mostCpuLastRun')}</dt>
        <dd>
          {run?.peakMemoryBytes
            ? t('running:ofOneCore', { value: run.peakCpuPercent.toFixed(0) })
            : t('running:notKnownYet')}
        </dd>
        <dt className="text-muted">{t('running:filesOnDisk')}</dt>
        <dd>{data?.diskBytes != null ? formatBytes(data.diskBytes) : '–'}</dd>
      </dl>
    </div>
  )
}
