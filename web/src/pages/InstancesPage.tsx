// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Link, useRouteContext } from '@tanstack/react-router'
import { Boxes, ChevronRight, Cpu, MemoryStick, Plus, Users, Wrench } from 'lucide-react'
import { instancesQuery, type Instance } from '../api/instances'
import { StateBadge } from '../components/InstanceBits'
import { Alert, Card, Spinner } from '../components/ui'
import { formatBytes } from '../lib/format'
import { canPanel } from '../lib/permissions'

export function InstancesPage() {
  return (
    <div className="flex flex-col gap-5">
      <header className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight">Game servers</h1>
          <p className="text-sm text-muted">Each server runs in its own container.</p>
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
      <Plus className="size-4" aria-hidden /> New server
    </Link>
  )
}

export function InstanceList() {
  const { session } = useRouteContext({ from: '/app' })
  const { data, isPending, error } = useQuery(instancesQuery)
  if (isPending) return <Spinner label="Loading servers" />
  if (error)
    return (
      <Alert tone="critical" title="Could not load servers">
        {error.message}
      </Alert>
    )
  if (data.length === 0) {
    return (
      <Card>
        <div className="flex flex-col items-center gap-3 px-4 py-10 text-center">
          <Boxes className="size-8 text-muted" aria-hidden />
          <p className="font-medium">No game servers yet</p>
          <p className="max-w-sm text-sm text-muted">
            {canPanel(session, 'instances.create')
              ? 'Create one from a template. It is downloaded and set up for you; you then start it here.'
              : 'Servers that an administrator shares with you show up here.'}
          </p>
          <NewServerLink />
        </div>
      </Card>
    )
  }
  return (
    <ul className="grid grid-cols-1 gap-3 lg:grid-cols-2">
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
  return (
    <Link
      to="/instances/$id"
      params={{ id: inst.id }}
      className="flex items-center gap-3 rounded-xl border border-border bg-surface p-4 transition hover:border-accent/60"
    >
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-2">
          <span className="truncate font-medium">{inst.name}</span>
          <StateBadge inst={inst} />
          {inst.maintenance && <Wrench className="size-4 text-warn" role="img" aria-label="Maintenance mode" />}
        </div>
        <p className="mt-0.5 text-sm break-words text-muted">
          {inst.templateName}
          {inst.installed?.flavor && ` · ${inst.installed.flavor}`}
          {inst.installed?.version && ` ${inst.installed.version}`}
          {game && ` · port ${game.port}`}
        </p>
        {inst.state === 'running' && (
          <div className="mt-2 flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted tabular-nums">
            {inst.players && (
              <span className="inline-flex items-center gap-1">
                <Users className="size-3.5" aria-hidden /> {inst.players.online}/{inst.players.max}
              </span>
            )}
            {inst.usage && (
              <>
                <span className="inline-flex items-center gap-1">
                  <Cpu className="size-3.5" aria-hidden /> {inst.usage.cpuPercent.toFixed(0)}%
                </span>
                <span className="inline-flex items-center gap-1">
                  <MemoryStick className="size-3.5" aria-hidden /> {formatBytes(inst.usage.memoryBytes)}
                </span>
              </>
            )}
          </div>
        )}
      </div>
      <ChevronRight className="size-5 shrink-0 text-muted" aria-hidden />
    </Link>
  )
}
