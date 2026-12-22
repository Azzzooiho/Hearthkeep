// SPDX-License-Identifier: AGPL-3.0-or-later
import type { Activity } from '../api/activity'

const text = (v: unknown) => (typeof v === 'string' || typeof v === 'number' ? String(v) : '')

type Say = (d: Record<string, unknown>, server: string) => string

/** What someone did, to follow their name. */
const did: Record<string, Say> = {
  'instance.create': (_, s) => `created ${s}`,
  'instance.clone': (_, s) => `created ${s} as a copy`,
  'instance.delete': (_, s) => `deleted ${s}`,
  'instance.start': (_, s) => `started ${s}`,
  'instance.stop': (_, s) => `stopped ${s}`,
  'instance.restart': (_, s) => `restarted ${s}`,
  'instance.kill': (_, s) => `force-stopped ${s}`,
  'instance.install': (_, s) => `installed or updated ${s}`,
  'instance.version': (d, s) => `changed ${s} from ${text(d.from)} to ${text(d.to)}`,
  'instance.countdown': (d, s) => `started a ${text(d.minutes)}-minute restart countdown on ${s}`,
  'instance.countdown_cancel': (_, s) => `cancelled the restart of ${s}`,
  'instance.maintenance': (d, s) => `turned maintenance mode ${d.on ? 'on' : 'off'} for ${s}`,
  'instance.bridge': (d, s) => `${d.enabled ? 'let' : 'stopped letting'} Bedrock players join ${s}`,
  'instance.settings': (_, s) => `changed settings of ${s}`,
  'instance.ports': (_, s) => `changed the ports of ${s}`,
  'player.kick': (d, s) => `kicked ${text(d.player)} from ${s}`,
  'player.ban': (d, s) => `banned ${text(d.player)} from ${s}`,
  'player.unban': (d, s) => `lifted the ban on ${text(d.player)} on ${s}`,
  'player.op': (d, s) => `made ${text(d.player)} an operator on ${s}`,
  'player.deop': (d, s) => `removed ${text(d.player)} as operator on ${s}`,
  'player.allow': (d, s) => `added ${text(d.player)} to the whitelist of ${s}`,
  'player.disallow': (d, s) => `removed ${text(d.player)} from the whitelist of ${s}`,
  'backup.create': (_, s) => `backed up ${s}`,
  'backup.restore': (_, s) => `put back a backup of ${s}`,
  'backup.delete': (_, s) => `deleted a backup of ${s}`,
  'file.write': (d, s) => `edited ${text(d.path)} on ${s}`,
  'file.upload': (d, s) => `uploaded ${text(d.path)} to ${s}`,
  'file.restore': (d, s) => `went back to an earlier ${text(d.path)} on ${s}`,
  'file.delete': (_, s) => `deleted files on ${s}`,
  'mod.install': (d, s) => `installed ${[d.name, d.version].map(text).filter(Boolean).join(' ')} on ${s}`,
  'mod.remove': (d, s) => `removed ${text(d.file)} from ${s}`,
  'mod.enable': (d, s) => `turned ${text(d.file)} ${d.enabled ? 'on' : 'off'} on ${s}`,
  'world.import': (d, s) => `imported the world ${text(d.world)} on ${s}`,
}

const tasks: Record<string, string> = {
  start: 'start',
  stop: 'stop',
  restart: 'restart',
  backup: 'backup',
  command: 'command',
  update: 'update',
  'update-check': 'update check',
}
const results: Record<string, string> = { ok: 'done', failed: 'failed', skipped: 'skipped' }

/** What happened without anyone doing it: whole sentences. */
const happened: Record<string, Say> = {
  'instance.crashed': (d, s) => (d.oom_killed ? `${s} ran out of memory and stopped` : `${s} crashed`),
  'instance.crash_loop': (_, s) => `${s} kept crashing and is no longer restarted`,
  'instance.auto_restart': (_, s) => `${s} restarted after the crash`,
  'instance.empty_stop': (d, s) => `${s} ${d.sleep ? 'went to sleep' : 'stopped'} because nobody was playing`,
  'instance.wake': (d, s) => `${text(d.player)} woke up ${s}`,
  'instance.countdown_restart': (d, s) =>
    `The restart countdown${d.run_by ? ` that ${text(d.run_by)} started` : ''} on ${s} ended`,
  'backup.failed': (_, s) => `A backup of ${s} failed`,
  'schedule.run': (d, s) =>
    `Scheduled ${tasks[text(d.task)] ?? 'task'} "${text(d.name)}" on ${s}: ${results[text(d.result)] ?? text(d.result)}`,
}

/** "Tom restarted ARK", in parts so the name can stand out. */
export function describeActivity(a: Activity): { who: string; text: string } {
  const details = a.details as Record<string, unknown>
  const event = happened[a.action]
  if (event) return { who: '', text: event(details, a.instance) }
  return {
    who: a.username || 'The panel',
    text: did[a.action]?.(details, a.instance) ?? `did something on ${a.instance}`,
  }
}

/** Bad news, to stand out in the feed. */
export const isTrouble = (a: Activity) =>
  /crash|failed/.test(a.action) ||
  (a.action === 'schedule.run' && (a.details as { result?: string }).result === 'failed')

/** Joins repeated lines (saving a file ten times) into one with a count. */
export function groupActivity(list: Activity[]): { entry: Activity; count: number }[] {
  const out: { entry: Activity; count: number }[] = []
  for (const entry of list) {
    const last = out.at(-1)
    const same = (x: Activity) => JSON.stringify([x.username, describeActivity(x)])
    if (last && same(last.entry) === same(entry)) last.count++
    else out.push({ entry, count: 1 })
  }
  return out
}
