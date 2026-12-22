// SPDX-License-Identifier: AGPL-3.0-or-later
import type { Schemas } from '../api/client'
import { Alert } from './ui'
import { t } from '../lib/i18n'

const titles: Record<string, string> = {
  proxmox_lxc: t('hostWarnings:runningInAProxmoxLxc'),
  in_container: t('hostWarnings:runningInsideAContainer'),
  docker_unreachable: t('hostWarnings:dockerIsNotReachable'),
  docker_old: t('hostWarnings:dockerIsOutOfDate'),
  docker_rootless: t('hostWarnings:rootlessDocker'),
  cgroup_v1: t('hostWarnings:cgroupV1Host'),
  arch_unsupported: t('hostWarnings:unsupportedCpuArchitecture'),
  os_untested: t('hostWarnings:untestedOperatingSystem'),
  low_memory: t('hostWarnings:lowMemory'),
  low_disk: t('hostWarnings:lowDiskSpace'),
}

const order = { critical: 0, warning: 1, info: 2 } as const

export function HostWarnings({ warnings }: { warnings: Schemas['WarningView'][] }) {
  if (warnings.length === 0) return null
  const sorted = [...warnings].sort((a, b) => order[a.severity] - order[b.severity])
  return (
    <div className="flex flex-col gap-2">
      {sorted.map((w) => (
        <Alert key={w.code} tone={w.severity} title={titles[w.code] ?? w.code}>
          {w.message}
        </Alert>
      ))}
    </div>
  )
}
