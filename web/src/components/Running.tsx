// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import {
  type Instance,
  type MemoryShortage,
  resourcesQuery,
  useCancelCountdown,
  useCountdown,
  useInstanceAction,
  usePatchInstance,
} from '../api/instances'
import { useInstanceTemplate } from '../api/games'
import { formatBytes } from '../lib/format'
import { formatDuration } from '../lib/instances'
import { can } from '../lib/permissions'
import { useNow } from '../lib/useNow'
import { useState } from 'react'
import { Dialog } from './Dialog'
import { SelectField, Toggle } from './forms'
import { Alert, Button, Meter } from './ui'

/** How far a start or download is. */
export function StartProgress({ inst }: { inst: Pick<Instance, 'progress' | 'state'> }) {
  const p = inst.progress
  if (!p || (inst.state !== 'starting' && inst.state !== 'installing')) return null
  const detail = p.total ? `${p.done ?? 0} of ${p.total}` : p.percent != null ? `${p.percent}%` : ''
  const part = p.total ? (p.done ?? 0) / p.total : (p.percent ?? 0) / 100
  // Without steps, as in a download, the bar is the percentage alone.
  const value = p.steps && p.step ? ((p.step - 1 + Math.min(1, part)) / p.steps) * 100 : part * 100
  return (
    <div className="rounded-lg border border-border bg-surface p-3 text-sm" role="status">
      <div className="mb-2 flex flex-wrap justify-between gap-x-3">
        <span className="font-medium">{p.label}…</span>
        <span className="text-muted tabular-nums">
          {detail}
          {detail && p.steps ? ' · ' : ''}
          {p.steps ? `Step ${p.step} of ${p.steps}` : ''}
        </span>
      </div>
      <div className="h-2 overflow-hidden rounded-full bg-surface-2" aria-hidden>
        <div className="h-full rounded-full bg-accent transition-all" style={{ width: `${Math.max(3, value)}%` }} />
      </div>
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

/** Problems of a running server that did not stop it. */
export function Notices({ inst }: { inst: Pick<Instance, 'notices' | 'state'> }) {
  if (!inst.notices?.length || inst.state === 'crashed') return null
  return (
    <Alert tone="warning" title="Something needs your attention">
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
        title={`Restarting in ${left < 60 ? `${left} s` : `${Math.floor(left / 60)} min ${left % 60} s`}`}
      >
        Players see messages in the game.
        {can(inst, 'power') && (
          <div className="mt-2">
            <Button variant="secondary" loading={cancel.isPending} onClick={() => cancel.mutate()}>
              Cancel the restart
            </Button>
          </div>
        )}
        {cancel.error && <p className="mt-2 text-danger">{cancel.error.message}</p>}
      </Alert>
    )
  }
  if (inst.state === 'sleeping') {
    return (
      <Alert tone={inst.message ? 'warning' : 'info'} title="The server is asleep">
        {inst.message ||
          'It uses no memory now. It starts when a player it knows joins, or when you press Start. The first player has to join again about a minute later.'}
      </Alert>
    )
  }
  if (inst.emptyStopAt) {
    const left = Date.parse(inst.emptyStopAt) - now
    return (
      <p className="text-sm text-muted">
        Nobody is playing. The server {inst.wakeOnJoin ? 'goes to sleep' : 'stops'}{' '}
        {left > 60_000 ? `in ${formatDuration(left)}` : 'in about a minute'}.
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
      title="Not enough memory"
      footer={
        <>
          <Button variant="secondary" onClick={onClose}>
            Close
          </Button>
          {isAdmin && (
            <Button variant="danger" loading={pending} onClick={onAnyway}>
              {restart ? 'Restart anyway' : 'Start anyway'}
            </Button>
          )}
        </>
      }
    >
      <div className="flex flex-col gap-3 text-sm">
        <p>
          This server needs about <strong>{formatBytes(shortage.need)}</strong>, but only{' '}
          <strong>{formatBytes(shortage.free)}</strong> is free.
          {tooBig && ` The whole machine has ${formatBytes(shortage.total)}, so it needs more memory for this game.`}
        </p>
        {!tooBig && shortage.stoppable.length > 0 && (
          <>
            <p>Stop one of these first, then try again:</p>
            <ul className="flex flex-col gap-2">
              {shortage.stoppable.slice(0, 3).map((s) => (
                <StoppableRow key={s.id} server={s} />
              ))}
            </ul>
          </>
        )}
        {isAdmin && (
          <p className="text-muted">
            Starting anyway can slow everything down, and the system may stop a server to free memory.
          </p>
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
          frees about {formatBytes(s.frees)}
          {!s.enough && ', not enough alone'}
          {s.players != null &&
            ` · ${s.players === 1 ? '1 player' : s.players === 0 ? 'nobody playing' : `${s.players} players`}`}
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
          {stop.isSuccess ? 'Stopping…' : `Stop ${s.name}`}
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
      title="Restart the server?"
      footer={
        <>
          <Button variant="secondary" loading={pending} onClick={onNow}>
            Restart now
          </Button>
          <Button
            loading={countdown.isPending}
            onClick={() => countdown.mutate(Number(minutes), { onSuccess: onClose })}
          >
            Warn players first
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-3 text-sm">
        <p>
          {n ? `${n === 1 ? '1 player is' : `${n} players are`} online. ` : ''}A warning gives players time to get to
          safety. They see messages in the game until the restart.
        </p>
        <SelectField
          label="Restart after"
          value={minutes}
          onChange={(e) => setMinutes(e.target.value)}
          options={[1, 2, 5, 10, 15, 30].map((m) => ({
            value: String(m),
            label: m === 1 ? '1 minute' : `${m} minutes`,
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
        label="Stop when nobody plays"
        hint="Saves the world and stops, so other servers can use the memory. It never stops while the panel can't tell who is online."
        value={String(minutes)}
        disabled={patch.isPending}
        onChange={(e) => {
          const m = Number(e.target.value)
          patch.mutate(m === 0 ? { stopWhenEmpty: 0, wakeOnJoin: false } : { stopWhenEmpty: m })
        }}
        options={[
          { value: '0', label: 'Never' },
          ...options.map((m) => ({
            value: String(m),
            label:
              m < 60
                ? `After ${m} minutes`
                : m % 60
                  ? `After ${m} minutes`
                  : `After ${m / 60} ${m === 60 ? 'hour' : 'hours'}`,
          })),
        ]}
      />
      {features.wakeOnJoin && minutes > 0 && (
        <Toggle
          label="Start again when a friend joins"
          hint="Works for players who joined before, are on the whitelist or are operators. They see “Starting up, join again in a moment”. Friends on Bedrock (phone, console) can't wake the server."
          checked={inst.wakeOnJoin}
          onChange={(v) => patch.mutate({ wakeOnJoin: v })}
          disabled={patch.isPending}
        />
      )}
      {patch.error && <Alert tone="critical">{patch.error.message}</Alert>}
    </div>
  )
}

/** Memory, last run and disk use. */
export function ResourcesBody({ inst }: { inst: Instance }) {
  const { data } = useQuery(resourcesQuery(inst.id))
  const running = inst.state === 'running'
  const limit = inst.usage?.memoryLimitBytes || data?.memoryLimitBytes || 0
  const run = data?.run
  return (
    <div className="flex flex-col gap-4">
      {running && inst.usage && (
        <>
          <Meter
            label="Memory"
            value={limit ? (inst.usage.memoryBytes / limit) * 100 : 0}
            detail={`${formatBytes(inst.usage.memoryBytes)}${limit ? ` / ${formatBytes(limit)}` : ''}`}
          />
          <Meter
            label="CPU"
            value={Math.min(100, inst.usage.cpuPercent)}
            detail={`${inst.usage.cpuPercent.toFixed(0)}% of one core`}
          />
        </>
      )}
      <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 text-sm">
        {!running && (
          <>
            <dt className="text-muted">Memory it may use</dt>
            <dd>{data ? (limit ? formatBytes(limit) : 'No limit') : '–'}</dd>
          </>
        )}
        <dt className="text-muted">{running ? 'Most memory this run' : 'Most memory last run'}</dt>
        <dd>{run?.peakMemoryBytes ? formatBytes(run.peakMemoryBytes) : 'Not known yet'}</dd>
        <dt className="text-muted">{running ? 'Most CPU this run' : 'Most CPU last run'}</dt>
        <dd>{run?.peakMemoryBytes ? `${run.peakCpuPercent.toFixed(0)}% of one core` : 'Not known yet'}</dd>
        <dt className="text-muted">Files on disk</dt>
        <dd>{data?.diskBytes != null ? formatBytes(data.diskBytes) : '–'}</dd>
      </dl>
    </div>
  )
}
