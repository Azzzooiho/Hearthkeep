// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Link, Outlet, useParams, useRouteContext } from '@tanstack/react-router'
import { ArrowLeft, Wrench } from 'lucide-react'
import { useInstanceTemplate } from '../../api/games'
import { instanceQuery } from '../../api/instances'
import { modUpdatesQuery, readyUpdates } from '../../api/mods'
import { ApiError } from '../../api/client'
import { CrashAlert, PowerControls, StateBadge } from '../../components/InstanceBits'
import { Notices, ProblemText, StartProgress, WaitingNote } from '../../components/Running'
import { SteamGuardPrompt } from '../../components/SteamGuardPrompt'
import { Alert, Spinner } from '../../components/ui'
import { serverTabs } from '../../lib/nav'
import { can } from '../../lib/permissions'

export function InstanceLayout() {
  const { id } = useParams({ from: '/app/instances/$id' })
  const { session } = useRouteContext({ from: '/app' })
  const { data: inst, isPending, error } = useQuery(instanceQuery(id))
  const template = useInstanceTemplate(inst)
  const updates = useQuery({
    ...modUpdatesQuery(id),
    enabled: !!template?.features.mods && !!inst?.installedAt && can(inst, 'files.read'),
  })
  const waiting = readyUpdates(updates.data?.updates).length
  if (isPending) return <Spinner label="Loading the server" />
  if (error) {
    return (
      <div className="flex flex-col gap-3">
        <BackLink />
        <Alert
          tone="critical"
          title={error instanceof ApiError && error.status === 404 ? 'Server not found' : 'Could not load the server'}
        >
          {error.message}
        </Alert>
      </div>
    )
  }
  return (
    <div className="flex flex-col gap-4">
      <header className="flex flex-col gap-3">
        <BackLink />
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-2">
              <h1 className="truncate text-2xl font-semibold tracking-tight">{inst.name}</h1>
              <StateBadge inst={inst} />
              {inst.maintenance && (
                <span className="inline-flex items-center gap-1.5 rounded-full bg-warn/15 px-2.5 py-0.5 text-xs font-medium whitespace-nowrap text-warn">
                  <Wrench className="size-3" aria-hidden /> Maintenance
                </span>
              )}
            </div>
            <p className="text-sm text-muted">
              {inst.templateName}
              {inst.installed?.flavor && ` · ${inst.installed.flavor}`}
              {inst.installed?.version && ` ${inst.installed.version}`}
            </p>
          </div>
          <PowerControls inst={inst} />
        </div>
        {inst.state === 'installing' && (
          <Alert
            tone="info"
            title={inst.installedAt ? 'Updating the server software' : 'Installing the server software'}
          >
            This takes from a minute to an hour or more for big games.{' '}
            <Link to="/instances/$id/console" params={{ id }} className="font-medium text-accent underline">
              Follow the progress in the console
            </Link>
            .
          </Alert>
        )}
        <SteamGuardPrompt inst={inst} />
        <StartProgress inst={inst} />
        <WaitingNote inst={inst} />
        {inst.maintenance && !session.user.isAdmin && (
          <Alert title="Maintenance mode is on">
            An administrator is working on this server, so you can't start it right now.
          </Alert>
        )}
        <Notices inst={inst} />
        {inst.state === 'crashed' && <CrashAlert inst={inst} />}
        {inst.state === 'stopped' && (inst.problem || inst.message) && (
          <Alert tone="critical" title="The server did not start">
            {inst.problem ? <ProblemText problem={inst.problem} /> : inst.message}
          </Alert>
        )}
        {inst.message && (inst.state === 'install_failed' || inst.state === 'new') && (
          <Alert tone={inst.state === 'new' ? 'info' : 'critical'}>{inst.message}</Alert>
        )}
      </header>
      <nav aria-label="Server sections" className="-mx-3 overflow-x-auto border-b border-border px-3 sm:mx-0 sm:px-0">
        <ul className="flex min-w-max gap-1">
          {serverTabs(inst, template, session.user.isAdmin).map((t) => (
            <li key={t.to}>
              <Link
                to={t.to}
                params={{ id }}
                activeOptions={{ exact: !!t.exact }}
                className="inline-flex min-h-11 items-center border-b-2 border-transparent px-3 text-sm font-medium text-muted hover:text-fg"
                activeProps={{ className: '!border-accent !text-fg' }}
              >
                {t.label}
                {t.feature === 'mods' && waiting > 0 && (
                  <span className="relative ml-1.5 rounded-full bg-accent/15 px-1.5 text-xs text-accent">
                    {waiting}
                    <span className="sr-only">{waiting === 1 ? ' update' : ' updates'}</span>
                  </span>
                )}
              </Link>
            </li>
          ))}
        </ul>
      </nav>
      <Outlet />
    </div>
  )
}

function BackLink() {
  return (
    <Link to="/instances" className="inline-flex min-h-11 w-fit items-center gap-1 text-sm text-muted hover:text-fg">
      <ArrowLeft className="size-4" aria-hidden /> Game servers
    </Link>
  )
}
