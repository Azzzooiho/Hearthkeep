// SPDX-License-Identifier: AGPL-3.0-or-later
import type { Schemas } from '../api/client'
import { Alert } from './ui'

const titles: Record<string, string> = {
  proxmox_lxc: 'Running in a Proxmox LXC container',
  in_container: 'Running inside a container',
  docker_unreachable: 'Docker is not reachable',
  docker_old: 'Docker is out of date',
  docker_rootless: 'Rootless Docker',
  cgroup_v1: 'cgroup v1 host',
  arch_unsupported: 'Unsupported CPU architecture',
  os_untested: 'Untested operating system',
  low_memory: 'Low memory',
  low_disk: 'Low disk space',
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
