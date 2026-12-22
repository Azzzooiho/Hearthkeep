// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { RefreshCw } from 'lucide-react'
import type { ReactNode } from 'react'
import { hostQuery } from '../api/hooks'
import { HostWarnings } from '../components/HostWarnings'
import { PanelMaintenanceCard } from '../components/Maintenance'
import { Alert, Button, Card, CardTitle, Spinner } from '../components/ui'
import { formatBytes } from '../lib/format'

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
        <h1 className="text-2xl font-semibold tracking-tight">Host</h1>
        <Button
          variant="secondary"
          onClick={() => void refetch()}
          loading={isFetching}
          icon={<RefreshCw className="size-4" />}
        >
          Refresh
        </Button>
      </header>
      <PanelMaintenanceCard />
      {isPending && <Spinner />}
      {error && (
        <Alert tone="critical" title="Could not read host information">
          {error.message}
        </Alert>
      )}
      {data && (
        <>
          <HostWarnings warnings={data.warnings} />
          <Card>
            <CardTitle>Machine</CardTitle>
            <Rows
              rows={[
                ['Hostname', data.host.hostname],
                ['Operating system', data.host.osName],
                ['Kernel', data.host.kernel],
                ['Architecture', data.host.arch],
                ['CPU cores', data.host.cpuCount],
                [
                  'Memory',
                  `${formatBytes(data.host.memoryAvailableBytes)} available of ${formatBytes(data.host.memoryTotalBytes)}`,
                ],
                [
                  'Data disk',
                  `${formatBytes(data.host.dataDiskFreeBytes)} free of ${formatBytes(data.host.dataDiskTotalBytes)}`,
                ],
                ['Virtualisation', `${data.host.virtualization}${data.host.isContainer ? ' (container)' : ''}`],
                ['cgroup', data.host.cgroupVersion],
              ]}
            />
          </Card>
          <Card>
            <CardTitle>Docker</CardTitle>
            {data.docker.reachable ? (
              <Rows
                rows={[
                  ['Engine version', data.docker.serverVersion],
                  ['API version', data.docker.apiVersion],
                  ['Storage driver', data.docker.storageDriver],
                  ['cgroup driver', `${data.docker.cgroupDriver} (v${data.docker.cgroupVersion})`],
                  ['Rootless', data.docker.rootless ? 'Yes' : 'No'],
                  ['Running containers', data.docker.containersRunning],
                ]}
              />
            ) : (
              <Alert tone="critical">{data.docker.error || 'Docker is not reachable.'}</Alert>
            )}
          </Card>
        </>
      )}
    </div>
  )
}
