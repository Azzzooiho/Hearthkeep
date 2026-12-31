// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Link, useRouteContext } from '@tanstack/react-router'
import clsx from 'clsx'
import { Boxes, Cpu, MemoryStick, Plus, Users, Wrench } from 'lucide-react'
import { instancesQuery, useLiveUsage, type Instance } from '../api/instances'
import { memoryHintsQuery } from '../api/memory'
import { StateBadge } from '../components/InstanceBits'
import { Alert, Card, Spinner } from '../components/ui'
import { formatLiveBytes } from '../lib/format'
import { canPanel } from '../lib/permissions'
import { pictureBase, taglineOf, useAccent } from '../look/look'
import { Banner, ServerIcon } from '../look/Pictures'
import { warmthOf } from '../look/warmth'
import { t } from '../lib/i18n'

export function InstancesPage() {
  return (
    <div className="flex flex-col gap-5">
      <header className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h1 className="text-3xl leading-tight">{t('instances:gameServers')}</h1>
          <p className="text-sm text-muted">{t('instances:eachServerRunsInIts')}</p>
        </div>
        <NewServerLink />
      </header>
      <InstanceList />
    </div>
  )
}

export function NewServerLink() {
  const { session } = useRouteContext({ from: '/app' })
  if (!canPanel(session, 'instances.create')) return null
  return (
    <Link
      to="/instances/new"
      className="inline-flex min-h-11 items-center gap-2 rounded-lg bg-accent px-4 text-sm font-medium text-accent-fg hover:brightness-110"
    >
      <Plus className="size-4" aria-hidden /> {t('instances:newServer')}
    </Link>
  )
}

export function InstanceList() {
  const { session } = useRouteContext({ from: '/app' })
  const { data, isPending, error } = useQuery(instancesQuery)
  if (isPending) return <Spinner label={t('instances:loadingServers')} />
  if (error)
    return (
      <Alert tone="critical" title={t('instances:couldNotLoadServers')}>
        {error.message}
      </Alert>
    )
  if (data.length === 0) {
    return (
      <Card>
        <div className="flex flex-col items-center gap-3 px-4 py-10 text-center">
          <Boxes className="size-8 text-muted" aria-hidden />
          <p className="font-medium">{t('instances:noGameServersYet')}</p>
          <p className="max-w-sm text-sm text-muted">
            {canPanel(session, 'instances.create')
              ? t('instances:createOneFromATemplate')
              : t('instances:serversThatAnAdministratorShares')}
          </p>
          <NewServerLink />
        </div>
      </Card>
    )
  }
  return (
    <ul className="grid grid-cols-1 gap-4 lg:grid-cols-2">
      {data.map((inst) => (
        <li key={inst.id}>
          <InstanceCard inst={inst} />
        </li>
      ))}
    </ul>
  )
}

function InstanceCard({ inst }: { inst: Instance }) {
  const game = inst.ports.find((p) => p.public)
  const accent = useAccent(inst.look)
  const base = pictureBase(inst.id)
  return (
    <Link
      to="/instances/$id"
      params={{ id: inst.id }}
      style={accent}
      data-warmth={warmthOf(inst.state)}
      className="warmth flex h-full flex-col overflow-hidden rounded-2xl border border-border bg-surface hover:border-accent"
    >
      <div className="warmth-picture">
        <Banner look={inst.look} base={base} className="h-32" />
      </div>
      <div className="flex flex-1 flex-col px-4 pb-4">
        <div className="flex items-end justify-between gap-3">
          <ServerIcon look={inst.look} base={base} className="relative -mt-7 size-14 rounded-xl ring-4 ring-surface" />
          <span className="flex items-center gap-3 pt-2">
            {inst.maintenance && (
              <Wrench className="size-4 text-warn" role="img" aria-label={t('instances:maintenanceMode')} />
            )}
            <StateBadge inst={inst} />
          </span>
        </div>
        <p className="mt-3 truncate font-display text-xl leading-snug">{inst.name}</p>
        <p className="break-words text-muted">{taglineOf(inst.look)}</p>
        {!!inst.joinRequests && (
          <p className="mt-2 font-medium text-accent">{t('instances:wantToJoin', { count: inst.joinRequests })}</p>
        )}
        <MemoryHint id={inst.id} />
        <div className="mt-auto flex flex-wrap items-center justify-between gap-x-4 gap-y-1 pt-3 text-sm text-muted">
          <p className="break-words">
            {inst.templateName}
            {inst.installed?.flavor && `, ${inst.installed.flavor}`}
            {inst.installed?.version && ` ${inst.installed.version}`}
            {game && `, ${t('instances:port', { port: game.port })}`}
          </p>
          {(inst.state === 'running' || inst.state === 'starting') && (
            <div className="flex flex-wrap gap-x-4 gap-y-1 tabular-nums">
              {inst.players && (
                <span className="inline-flex items-center gap-1">
                  <Users className="size-3.5" aria-hidden /> {inst.players.online}/{inst.players.max}
                </span>
              )}
              <LiveUse inst={inst} />
            </div>
          )}
        </div>
      </div>
    </Link>
  )
}

/** What a server uses this second. A part of its own, so only these numbers are drawn again. */
function LiveUse({ inst }: { inst: Instance }) {
  const { usage } = useLiveUsage(inst)
  if (!usage) return null
  return (
    <>
      <span className="inline-flex items-center gap-1">
        <Cpu className="size-3.5" aria-hidden /> {usage.cpuPercent.toFixed(0)}%
      </span>
      <span className="inline-flex items-center gap-1">
        <MemoryStick className="size-3.5" aria-hidden /> {formatLiveBytes(usage.memoryBytes)}
      </span>
    </>
  )
}

/** Says that there is something to look at under Memory on the server's page. */
function MemoryHint({ id }: { id: string }) {
  const { data } = useQuery(memoryHintsQuery)
  const hint = data?.find((h) => h.instanceId === id)
  if (!hint) return null
  const less = hint.state === 'lower'
  return (
    <p
      className={clsx('mt-2 inline-flex items-center gap-1.5 text-sm font-medium', less ? 'text-accent' : 'text-warn')}
    >
      <MemoryStick className="size-4 shrink-0" aria-hidden />
      {less ? t('instances:needsLessMemory') : t('instances:needsMoreMemory')}
    </p>
  )
}
