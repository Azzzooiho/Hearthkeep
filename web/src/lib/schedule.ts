// SPDX-License-Identifier: AGPL-3.0-or-later

/** A schedule as the form edits it; turned into a cron expression to save. */
export type When =
  | { kind: 'daily'; time: string }
  | { kind: 'weekly'; day: number; time: string }
  | { kind: 'hours'; every: number }
  | { kind: 'custom'; cron: string }

export const weekdays = ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday']
export const hourSteps = [1, 2, 3, 4, 6, 8, 12]

function hm(time: string): [number, number] | null {
  const m = /^(\d{1,2}):(\d{2})$/.exec(time)
  if (!m) return null
  const h = Number(m[1])
  const min = Number(m[2])
  return h < 24 && min < 60 ? [h, min] : null
}

const pad = (n: number) => String(n).padStart(2, '0')

/** The cron expression for a form value, or '' when it is incomplete. */
export function toCron(w: When): string {
  switch (w.kind) {
    case 'daily': {
      const t = hm(w.time)
      return t ? `${t[1]} ${t[0]} * * *` : ''
    }
    case 'weekly': {
      const t = hm(w.time)
      return t ? `${t[1]} ${t[0]} * * ${w.day}` : ''
    }
    case 'hours':
      return w.every === 1 ? '0 * * * *' : `0 */${w.every} * * *`
    case 'custom':
      return w.cron.trim().split(/\s+/).join(' ')
  }
}

/** Reads a cron expression back into the simple form when it fits one. */
export function fromCron(cron: string): When {
  const f = cron.trim().split(/\s+/)
  if (f.length === 5 && f[2] === '*' && f[3] === '*') {
    const [min, hour, , , dow] = f as [string, string, string, string, string]
    if (/^\d+$/.test(min) && /^\d+$/.test(hour) && Number(min) < 60 && Number(hour) < 24) {
      const time = `${pad(Number(hour))}:${pad(Number(min))}`
      if (dow === '*') return { kind: 'daily', time }
      if (/^[0-6]$/.test(dow)) return { kind: 'weekly', day: Number(dow), time }
    }
    if (min === '0' && dow === '*') {
      if (hour === '*') return { kind: 'hours', every: 1 }
      const m = /^\*\/(\d+)$/.exec(hour)
      if (m && hourSteps.includes(Number(m[1]))) return { kind: 'hours', every: Number(m[1]) }
    }
  }
  return { kind: 'custom', cron }
}

/** A sentence for a cron expression, e.g. "Every day at 04:00". */
export function describeCron(cron: string): string {
  const w = fromCron(cron)
  switch (w.kind) {
    case 'daily':
      return `Every day at ${w.time}`
    case 'weekly':
      return `Every ${weekdays[w.day]} at ${w.time}`
    case 'hours':
      return w.every === 1 ? 'Every hour' : `Every ${w.every} hours`
    case 'custom': {
      const named: Record<string, string> = {
        '@hourly': 'Every hour',
        '@daily': 'Every day at midnight',
        '@midnight': 'Every day at midnight',
        '@weekly': 'Every Sunday at midnight',
        '@monthly': 'On the 1st of every month at midnight',
        '@yearly': 'Every 1 January at midnight',
        '@annually': 'Every 1 January at midnight',
      }
      return named[w.cron.trim()] ?? `Custom: ${w.cron}`
    }
  }
}

export type TaskAction = 'restart' | 'stop' | 'start' | 'backup' | 'command' | 'update' | 'update-check'

export const actionLabels: Record<TaskAction, string> = {
  restart: 'Restart the server',
  stop: 'Stop the server',
  start: 'Start the server',
  backup: 'Back up the server',
  command: 'Send a console command',
  'update-check': 'Check for a newer version',
  update: 'Update to the newest version',
}

/** Which permission a task needs besides "schedule"; the API checks the same. */
export const actionPerm: Record<TaskAction, string> = {
  restart: 'power',
  stop: 'power',
  start: 'power',
  backup: 'backups',
  command: 'console.write',
  'update-check': 'instance.view',
  update: 'instance.manage',
}

export function canWarn(a: TaskAction): boolean {
  return a === 'restart' || a === 'stop' || a === 'update'
}
