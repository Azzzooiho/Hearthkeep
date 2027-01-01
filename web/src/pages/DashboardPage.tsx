// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Link, useRouteContext } from '@tanstack/react-router'
import { ArrowRight, CheckCircle2, XCircle } from 'lucide-react'
import { hostQuery } from '../api/hooks'
import { instancesQuery } from '../api/instances'
import { safetyQuery } from '../api/safety'
import { ActivityFeed } from '../components/ActivityFeed'
import { BackupDiskWarning } from '../components/BackupDiskWarning'
import { HostWarnings } from '../components/HostWarnings'
import { TourCard } from '../components/TourCard'
import { Alert, Card, CardTitle, Meter, Spinner } from '../components/ui'
import { Hearth } from '../hearth/Hearth'
import { formatBytes, usedPercent } from '../lib/format'
import { InstanceList, NewServerLink } from './InstancesPage'
import { t } from '../lib/i18n'

export function DashboardPage() {
  const { session } = useRouteContext({ from: '/app' })
  const servers = useQuery(instancesQuery)
  return (
    <div className="flex flex-col gap-8">
      <h1 className="sr-only">{t('dashboard:dashboard')}</h1>
      {/* A waiting or failed list is explained below, by the list itself. */}
      <Hearth servers={servers.data ?? []} username={session.user.username} />
      <TourCard />

      <section className="flex flex-col gap-3">
        <div className="flex items-center justify-between gap-3">
          <h2 className="text-2xl">{t('dashboard:gameServers')}</h2>
          <NewServerLink />
        </div>
        <InstanceList />
      </section>

      <div className={session.user.isAdmin ? 'grid items-start gap-4 lg:grid-cols-[3fr_2fr]' : undefined}>
        <ActivityFeed />
        {session.user.isAdmin && (
          <div className="flex min-w-0 flex-col gap-4">
            <HostSummary />
          </div>
        )}
      </div>
    </div>
  )
}

/** Only when something is really wrong: the rest waits on its own page. */
function SafetyNote() {
  const { data } = useQuery(safetyQuery)
  const bad = data?.checks.filter((c) => c.status === 'bad').length ?? 0
  if (!bad) return null
  return (
    <Alert tone="critical">
      <p>{t('safety:homeNote', { count: bad })}</p>
      <Link to="/safety" className="inline-flex min-h-11 items-center font-medium text-accent">
        {t('safety:homeOpen')}
      </Link>
    </Alert>
  )
}

function HostSummary() {
  const { data, isPending, error } = useQuery(hostQuery)
  if (isPending)
    return (
      <Card>
        <Spinner label={t('dashboard:checkingTheHost')} />
      </Card>
    )
  if (error)
    return (
      <Alert tone="critical" title={t('dashboard:couldNotReadHostInformation')}>
        {error.message}
      </Alert>
    )
  const { host, docker, warnings } = data
  const memUsed = host.memoryTotalBytes - host.memoryAvailableBytes
  return (
    <>
      <HostWarnings warnings={warnings} />
      <SafetyNote />
      <BackupDiskWarning />
      <Card>
        <CardTitle
          action={
            <Link to="/host" className="inline-flex min-h-11 items-center gap-1 text-sm font-medium text-accent">
              {t('dashboard:details')} <ArrowRight className="size-4" aria-hidden />
            </Link>
          }
        >
          {t('dashboard:host', { hostname: host.hostname })}
        </CardTitle>
        <div className="flex flex-col gap-5">
          <div className="flex flex-col gap-4">
            <Meter
              label={t('dashboard:memory')}
              value={usedPercent(host.memoryTotalBytes, host.memoryAvailableBytes)}
              detail={`${formatBytes(memUsed)} / ${formatBytes(host.memoryTotalBytes)}`}
            />
            <Link to="/shelf" className="-mt-3 inline-flex min-h-11 w-fit items-center text-sm font-medium text-accent">
              {t('dashboard:whatFits')}
            </Link>
            <Meter
              label={t('dashboard:dataDisk')}
              value={usedPercent(host.dataDiskTotalBytes, host.dataDiskFreeBytes)}
              detail={t('dashboard:freeOf', {
                dataDiskFreeBytes: formatBytes(host.dataDiskFreeBytes),
                dataDiskTotalBytes: formatBytes(host.dataDiskTotalBytes),
              })}
            />
          </div>
          <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 text-sm">
            <dt className="text-muted">{t('dashboard:system')}</dt>
            <dd className="truncate">{host.osName || t('dashboard:unknown')}</dd>
            <dt className="text-muted">{t('dashboard:cpu')}</dt>
            <dd>{t('dashboard:cores', { cpuCount: host.cpuCount, arch: host.arch })}</dd>
            <dt className="text-muted">{t('dashboard:docker')}</dt>
            <dd className="flex items-center gap-1.5">
              {docker.reachable ? (
                <>
                  <CheckCircle2 className="size-4 text-ok" aria-hidden /> {docker.serverVersion}
                </>
              ) : (
                <>
                  <XCircle className="size-4 text-danger" aria-hidden /> {t('dashboard:notReachable')}
                </>
              )}
            </dd>
          </dl>
        </div>
      </Card>
    </>
  )
}
