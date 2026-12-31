// SPDX-License-Identifier: AGPL-3.0-or-later
import type { Activity } from '../api/activity'
import { formatMiB } from './format'
import { t } from './i18n'

const text = (v: unknown) => (typeof v === 'string' || typeof v === 'number' ? String(v) : '')

type Say = (d: Record<string, unknown>, server: string) => string

/** What someone did, to follow their name. */
const did: Record<string, Say> = {
  'instance.create': (_, s) => t('activity:created', { s }),
  'instance.clone': (_, s) => t('activity:createdAsACopy', { s }),
  'instance.delete': (_, s) => t('activity:deleted', { s }),
  'instance.start': (_, s) => t('activity:started', { s }),
  'instance.stop': (_, s) => t('activity:stopped', { s }),
  'instance.restart': (_, s) => t('activity:restarted', { s }),
  'instance.kill': (_, s) => t('activity:forceStopped', { s }),
  'instance.install': (_, s) => t('activity:installedOrUpdated', { s }),
  'instance.version': (d, s) => t('activity:changedFromTo', { s, from: text(d.from), to: text(d.to) }),
  'instance.countdown': (d, s) => t('activity:startedAMinuteRestartCountdown', { minutes: text(d.minutes), s }),
  'instance.countdown_cancel': (_, s) => t('activity:cancelledTheRestartOf', { s }),
  'instance.maintenance': (d, s) =>
    t('activity:turnedMaintenanceModeFor', { value: d.on ? t('activity:on') : t('activity:off'), s }),
  'instance.bridge': (d, s) =>
    t('activity:bedrockPlayersJoin', { value: d.enabled ? t('activity:let') : t('activity:stoppedLetting'), s }),
  'instance.settings': (_, s) => t('activity:changedSettingsOf', { s }),
  'instance.memory': (d, s) =>
    t(d.undo ? 'activity:putMemoryBack' : 'activity:changedMemory', {
      s,
      from: formatMiB(Number(d.from)),
      to: formatMiB(Number(d.to)),
    }),
  'instance.memory_kept': (_, s) => t('activity:keptMemory', { s }),
  'gamerules.change': (_, s) => t('activity:changedTheGameRulesOf', { s }),
  'crops.change': (d, s) => t('activity:cropCatchUp', { value: d.enabled ? t('activity:on') : t('activity:off'), s }),
  'performance.tool': (d, s) => t('activity:addedToolTo', { name: text(d.name), s }),
  'performance.check': (_, s) => t('activity:checkedWhyLags', { s }),
  'pregen.start': (_, s) => t('activity:startedPregen', { s }),
  'pregen.pause': (_, s) => t('activity:pausedPregen', { s }),
  'pregen.cancel': (_, s) => t('activity:cancelledPregen', { s }),
  'map.settings': (d, s) => (d.on ? t('activity:mapOn', { s }) : t('activity:mapOff', { s })),
  'map.delete': (_, s) => t('activity:deletedMap', { s }),
  'instance.ports': (_, s) => t('activity:changedThePortsOf', { s }),
  'player.kick': (d, s) => t('activity:kickedFrom', { player: text(d.player), s }),
  'player.ban': (d, s) => t('activity:bannedFrom', { player: text(d.player), s }),
  'player.unban': (d, s) => t('activity:liftedTheBanOnOn', { player: text(d.player), s }),
  'player.op': (d, s) => t('activity:madeAnOperatorOn', { player: text(d.player), s }),
  'player.deop': (d, s) => t('activity:removedAsOperatorOn', { player: text(d.player), s }),
  'player.allow': (d, s) => t('activity:addedToTheWhitelistOf', { player: text(d.player), s }),
  'player.disallow': (d, s) => t('activity:removedFromTheWhitelistOf', { player: text(d.player), s }),
  'player.approve': (d, s) => t('activity:letInOn', { player: text(d.player), s }),
  'player.decline': (d, s) => t('activity:declinedOn', { player: text(d.player), s }),
  'player.hide': (d, s) =>
    d.hidden
      ? t('activity:hidPlayerOn', { player: text(d.player), s })
      : t('activity:showedPlayerOn', { player: text(d.player), s }),
  'race.weekend': (d, s) =>
    d.track ? t('activity:setRaceWeekendAt', { track: text(d.track), s }) : t('activity:setRaceWeekend', { s }),
  'race.upload': (_, s) => t('activity:addedAResult', { s }),
  'race.correct': (d, s) =>
    d.kind === 'time'
      ? t('activity:gaveTimeOn', { driver: text(d.driver), seconds: text(d.seconds), s })
      : t('activity:disqualifiedOn', { driver: text(d.driver), s }),
  'race.correction_undo': (d, s) => t('activity:undidCorrection', { driver: text(d.driver), s }),
  'race.delete': (_, s) => t('activity:deletedAResult', { s }),
  'race.link': (d, s) => t('activity:matchedDriver', { driver: text(d.driver), s }),
  'season.start': (d, s) => t('activity:startedSeason', { name: text(d.name), s }),
  'season.rename': (d, s) => t('activity:renamedSeason', { name: text(d.name), s }),
  'season.archive_delete': (d, s) => t('activity:deletedSeasonWorld', { name: text(d.name), s }),
  'memory.create': (d, s) => t('activity:addedMemory', { title: text(d.title), s }),
  'championship.create': (d, s) => t('activity:startedChampionship', { name: text(d.name), s }),
  'championship.change': (d, s) => t('activity:changedChampionship', { name: text(d.name), s }),
  'championship.delete': (d, s) => t('activity:deletedChampionship', { name: text(d.name), s }),
  'backup.create': (_, s) => t('activity:backedUp', { s }),
  'backup.restore': (_, s) => t('activity:putBackABackupOf', { s }),
  'backup.bring_back': (_, s) => t('activity:broughtBack', { s }),
  'backup.delete': (_, s) => t('activity:deletedABackupOf', { s }),
  'file.write': (d, s) => t('activity:editedOn', { path: text(d.path), s }),
  'file.upload': (d, s) => t('activity:uploadedTo', { path: text(d.path), s }),
  'file.restore': (d, s) => t('activity:wentBackToAnEarlier', { path: text(d.path), s }),
  'file.delete': (_, s) => t('activity:deletedFilesOn', { s }),
  'mod.install': (d, s) =>
    t('activity:installedOn', { value: [d.name, d.version].map(text).filter(Boolean).join(' '), s }),
  'instance.look': (_, s) => t('activity:changedTheLookOf', { s }),
  'bundle.install': (_, s) => t('activity:installedAPluginBundleOn', { s }),
  'bundle.remove': (_, s) => t('activity:removedAPluginBundleFrom', { s }),
  'mod.remove': (d, s) => t('activity:removedFrom', { file: text(d.file), s }),
  'mod.enable': (d, s) =>
    t('activity:turnedOn', { file: text(d.file), value: d.enabled ? t('activity:on') : t('activity:off'), s }),
  'world.import': (d, s) => t('activity:importedTheWorldOn', { world: text(d.world), s }),
}

const tasks: Record<string, string> = {
  start: 'start',
  stop: 'stop',
  restart: 'restart',
  backup: 'backup',
  command: 'command',
  update: 'update',
  'update-check': t('activity:updateCheck'),
}
const results: Record<string, string> = { ok: 'done', failed: 'failed', skipped: 'skipped' }

/** What happened without anyone doing it: whole sentences. */
const happened: Record<string, Say> = {
  'instance.crashed': (d, s) => (d.oom_killed ? t('activity:ranOutOfMemoryAnd', { s }) : t('activity:crashed', { s })),
  'instance.crash_loop': (_, s) => t('activity:keptCrashingAndIsNo', { s }),
  'instance.auto_restart': (_, s) => t('activity:restartedAfterTheCrash', { s }),
  'instance.empty_stop': (d, s) =>
    t('activity:becauseNobodyWasPlaying', { s, value: d.sleep ? t('activity:wentToSleep') : t('activity:stopped2') }),
  'instance.wake': (d, s) => t('activity:wokeUp', { player: text(d.player), s }),
  'instance.countdown_restart': (d, s) =>
    t('activity:theRestartCountdownOnEnded', {
      value: d.run_by ? ' ' + t('activity:thatStarted', { run_by: text(d.run_by) }) : '',
      s,
    }),
  'pregen.done': (_, s) => t('activity:pregenDone', { s }),
  'backup.failed': (_, s) => t('activity:aBackupOfFailed', { s }),
  'schedule.run': (d, s) =>
    t('activity:scheduledOn', {
      value: tasks[text(d.task)] ?? 'task',
      name: text(d.name),
      s,
      value2: results[text(d.result)] ?? text(d.result),
    }),
}

/** "Tom restarted ARK", in parts so the name can stand out. */
export function describeActivity(a: Activity): { who: string; text: string } {
  const details = a.details as Record<string, unknown>
  const event = happened[a.action]
  if (event) return { who: '', text: event(details, a.instance) }
  return {
    who: a.username || t('activity:thePanel'),
    text: did[a.action]?.(details, a.instance) ?? t('activity:didSomethingOn', { instance: a.instance }),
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
