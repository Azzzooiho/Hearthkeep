// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { RefreshCw } from 'lucide-react'
import type { ReactNode } from 'react'
import { hostQuery } from '../api/hooks'
import { HostWarnings } from '../components/HostWarnings'
import { PanelMaintenanceCard } from '../components/Maintenance'
import { Alert, Button, Card, CardTitle, Spinner } from '../components/ui'
import { formatBytes } from '../lib/format'
import { t } from '../lib/i18n'

function Rows({ rows }: { rows: [string, ReactNode][] }) {
  return (
    <dl className="divide-y divide-border text-sm">
      {rows.map(([k, v]) => (
        <div key={k} className="flex flex-col gap-0.5 py-2.5 sm:flex-row sm:gap-4">
          <dt className="text-muted sm:w-48 sm:shrink-0">{k}</dt>
          <dd className="min-w-0 break-words">{v === '' || v == null ? '–' : v}</dd>
        </div>
      ))}
    </dl>
  )
}

export function HostPage() {
  const { data, isPending, error, refetch, isFetching } = useQuery(hostQuery)
  return (
    <div className="flex flex-col gap-5">
      <header className="flex items-center justify-between gap-3">
        <h1 className="text-2xl font-semibold tracking-tight">{t('host:host')}</h1>
        <Button
          variant="secondary"
          onClick={() => void refetch()}
          loading={isFetching}
          icon={<RefreshCw className="size-4" />}
        >
          {t('host:refresh')}
        </Button>
      </header>
      <PanelMaintenanceCard />
      {isPending && <Spinner />}
      {error && (
        <Alert tone="critical" title={t('host:couldNotReadHostInformation')}>
          {error.message}
        </Alert>
      )}
      {data && (
        <>
          <HostWarnings warnings={data.warnings} />
          <Card>
            <CardTitle>{t('host:machine')}</CardTitle>
            <Rows
              rows={[
                [t('host:hostname'), data.host.hostname],
                [t('host:operatingSystem'), data.host.osName],
                [t('host:kernel'), data.host.kernel],
                [t('host:architecture'), data.host.arch],
                [t('host:cpuCores'), data.host.cpuCount],
                [
                  t('host:memory'),
                  t('host:availableOf', {
                    memoryAvailableBytes: formatBytes(data.host.memoryAvailableBytes),
                    memoryTotalBytes: formatBytes(data.host.memoryTotalBytes),
                  }),
                ],
                [
                  t('host:dataDisk'),
                  t('host:freeOf', {
                    dataDiskFreeBytes: formatBytes(data.host.dataDiskFreeBytes),
                    dataDiskTotalBytes: formatBytes(data.host.dataDiskTotalBytes),
                  }),
                ],
                [t('host:virtualisation'), `${data.host.virtualization}${data.host.isContainer ? ' (container)' : ''}`],
                ['cgroup', data.host.cgroupVersion],
              ]}
            />
          </Card>
          <Card>
            <CardTitle>{t('host:docker')}</CardTitle>
            {data.docker.reachable ? (
              <Rows
                rows={[
                  [t('host:engineVersion'), data.docker.serverVersion],
                  [t('host:apiVersion'), data.docker.apiVersion],
                  [t('host:storageDriver'), data.docker.storageDriver],
                  [t('host:cgroupDriver'), `${data.docker.cgroupDriver} (v${data.docker.cgroupVersion})`],
                  [t('host:rootless'), data.docker.rootless ? t('host:yes') : t('host:no')],
                  [t('host:runningContainers'), data.docker.containersRunning],
                ]}
              />
            ) : (
              <Alert tone="critical">{data.docker.error || t('host:dockerIsNotReachable')}</Alert>
            )}
          </Card>
        </>
      )}
    </div>
  )
}
