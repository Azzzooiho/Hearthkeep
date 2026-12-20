// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Link, useRouteContext } from '@tanstack/react-router'
import { ArrowRight, Boxes, CheckCircle2, XCircle } from 'lucide-react'
import { hostQuery } from '../api/hooks'
import { HostWarnings } from '../components/HostWarnings'
import { Alert, Card, CardTitle, Meter, Spinner } from '../components/ui'
import { formatBytes, usedPercent } from '../lib/format'

export function DashboardPage() {
  const { session } = useRouteContext({ from: '/app' })
  return (
    <div className="flex flex-col gap-5">
      <header>
        <h1 className="text-2xl font-semibold tracking-tight">Dashboard</h1>
        <p className="text-sm text-muted">Welcome back, {session.user.username}.</p>
      </header>

      <Card>
        <CardTitle>Game servers</CardTitle>
        <div className="flex flex-col items-center gap-3 rounded-lg border border-dashed border-border px-4 py-10 text-center">
          <Boxes className="size-8 text-muted" aria-hidden />
          <p className="font-medium">No game servers yet</p>
          <p className="max-w-sm text-sm text-muted">
            Creating game servers from templates (starting with Minecraft: Java Edition) arrives in the next release.
          </p>
        </div>
      </Card>

      {session.user.isAdmin && <HostSummary />}
    </div>
  )
}

function HostSummary() {
  const { data, isPending, error } = useQuery(hostQuery)
  if (isPending) return <Card><Spinner label="Checking the host" /></Card>
  if (error) return <Alert tone="critical" title="Could not read host information">{error.message}</Alert>
  const { host, docker, warnings } = data
  const memUsed = host.memoryTotalBytes - host.memoryAvailableBytes
  return (
    <>
      <HostWarnings warnings={warnings} />
      <Card>
        <CardTitle
          action={
            <Link to="/host" className="inline-flex min-h-11 items-center gap-1 text-sm font-medium text-accent">
              Details <ArrowRight className="size-4" aria-hidden />
            </Link>
          }
        >
          Host · {host.hostname}
        </CardTitle>
        <div className="grid gap-5 sm:grid-cols-2">
          <div className="flex flex-col gap-4">
            <Meter
              label="Memory"
              value={usedPercent(host.memoryTotalBytes, host.memoryAvailableBytes)}
              detail={`${formatBytes(memUsed)} / ${formatBytes(host.memoryTotalBytes)}`}
            />
            <Meter
              label="Data disk"
              value={usedPercent(host.dataDiskTotalBytes, host.dataDiskFreeBytes)}
              detail={`${formatBytes(host.dataDiskFreeBytes)} free of ${formatBytes(host.dataDiskTotalBytes)}`}
            />
          </div>
          <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 text-sm">
            <dt className="text-muted">System</dt>
            <dd className="truncate">{host.osName || 'Unknown'}</dd>
            <dt className="text-muted">CPU</dt>
            <dd>{host.cpuCount} cores · {host.arch}</dd>
            <dt className="text-muted">Docker</dt>
            <dd className="flex items-center gap-1.5">
              {docker.reachable ? (
                <>
                  <CheckCircle2 className="size-4 text-ok" aria-hidden /> {docker.serverVersion}
                </>
              ) : (
                <>
                  <XCircle className="size-4 text-danger" aria-hidden /> Not reachable
                </>
              )}
            </dd>
          </dl>
        </div>
      </Card>
    </>
  )
}
