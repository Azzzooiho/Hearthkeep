// SPDX-License-Identifier: AGPL-3.0-or-later
import type { Instance, InstanceState, Setting } from '../api/instances'
import { t } from './i18n'

export type StateTone = 'ok' | 'busy' | 'idle' | 'bad'

export const stateInfo: Record<InstanceState, { label: string; tone: StateTone }> = {
  new: { label: t('instances:notInstalled'), tone: 'idle' },
  installing: { label: t('instances:installing'), tone: 'busy' },
  install_failed: { label: t('instances:installFailed'), tone: 'bad' },
  stopped: { label: t('instances:stopped'), tone: 'idle' },
  sleeping: { label: t('instances:asleep'), tone: 'idle' },
  starting: { label: t('instances:starting'), tone: 'busy' },
  running: { label: t('instances:running'), tone: 'ok' },
  stopping: { label: t('instances:stopping'), tone: 'busy' },
  crashed: { label: t('instances:crashed'), tone: 'bad' },
}

/** Which power actions make sense in a state. The server has the final say. */
export function availableActions(inst: Pick<Instance, 'state' | 'busy'>) {
  const s = inst.state
  const busy = !!inst.busy
  const live = s === 'running' || s === 'starting' || s === 'stopping'
  return {
    start: !busy && (s === 'stopped' || s === 'crashed' || s === 'sleeping'),
    stop: s === 'running' || s === 'starting' || s === 'sleeping',
    restart: s === 'running',
    kill: live,
    install: !busy && !live && s !== 'installing',
  }
}

/** Whether a setting is shown, given its `when` conditions and current values. */
export function settingVisible(s: Pick<Setting, 'when'>, values: Record<string, unknown>): boolean {
  if (!s.when) return true
  return Object.entries(s.when).every(([key, allowed]) => (allowed ?? []).includes(String(values[key] ?? '')))
}

/** Validate one setting value; returns an error message or ''. */
export function validateSetting(s: Setting, v: unknown): string {
  if (s.type === 'int') {
    if (v === '' || v === undefined || v === null) return t('instances:enterANumber')
    const n = Number(v)
    if (!Number.isInteger(n)) return t('instances:enterAWholeNumber')
    if (s.min != null && n < s.min) return t('instances:atLeast', { min: s.min })
    if (s.max != null && n > s.max) return t('instances:atMost', { max: s.max })
  }
  if ((s.type === 'string' || s.type === 'text') && s.pattern && typeof v === 'string' && v !== '') {
    try {
      if (!new RegExp(`^(?:${s.pattern})$`).test(v)) return t('instances:thisValueIsNotIn')
    } catch {
      // A pattern JavaScript can't parse is checked by the server instead.
    }
  }
  if (s.type === 'enum' && s.options && !s.options.some((o) => o.value === v)) return t('instances:pickOneOfTheOptions')
  return ''
}

/** Group settings by their `group`, keeping template order. */
export function groupSettings<T extends Pick<Setting, 'group'>>(settings: T[]): [string, T[]][] {
  const out = new Map<string, T[]>()
  for (const s of settings) {
    const g = s.group || t('instances:general')
    out.set(g, [...(out.get(g) ?? []), s])
  }
  return [...out]
}

/** Values the template starts with. */
export function defaultValues(settings: Setting[]): Record<string, unknown> {
  return Object.fromEntries(settings.map((s) => [s.key, s.default ?? (s.type === 'bool' ? false : '')]))
}

/** Convert form strings to the types the API expects. */
export function coerceValue(s: Setting, v: unknown): unknown {
  if (s.type === 'int') return typeof v === 'number' ? v : Number(v)
  if (s.type === 'bool') return v === true || v === 'true'
  return v ?? ''
}

/** "3 h 12 min" since a time, for uptime. */
export function formatDuration(ms: number): string {
  if (!Number.isFinite(ms) || ms < 0) return '–'
  const min = Math.floor(ms / 60_000)
  if (min < 1) return t('instances:underAMinute')
  const d = Math.floor(min / 1440)
  const h = Math.floor((min % 1440) / 60)
  const m = min % 60
  if (d > 0) return `${d} d ${h} h`
  if (h > 0) return t('instances:hMin', { h, m })
  return t('instances:min', { m })
}

/** Join a directory and a name with '/', as the files API expects. */
export function joinPath(dir: string, name: string): string {
  return dir ? `${dir}/${name}` : name
}

/** The parent of a relative path; '' is the data directory. */
export function parentPath(p: string): string {
  const i = p.lastIndexOf('/')
  return i < 0 ? '' : p.slice(0, i)
}

const textExtensions = new Set([
  'txt',
  'log',
  'properties',
  'json',
  'json5',
  'yml',
  'yaml',
  'toml',
  'ini',
  'cfg',
  'conf',
  'config',
  'md',
  'sh',
  'bat',
  'xml',
  'csv',
  'mcmeta',
  'lang',
  'secret',
  'snbt',
  'js',
  'ts',
  'html',
  'css',
  'env',
])

/** Whether the editor should try to open a file (the server checks it is text). */
export function looksLikeText(name: string): boolean {
  if (!name.includes('.')) return true
  return textExtensions.has(name.split('.').pop()!.toLowerCase())
}

export function isArchive(name: string): boolean {
  return /\.(zip|jar|mrpack|mcpack|mcaddon|mcworld|tar|tar\.gz|tgz)$/i.test(name)
}

/** "about 40 seconds": what is left of a start that usually takes this long. */
export function timeLeft(seconds: number): string {
  if (seconds <= 0) return t('running:aLittleLonger')
  if (seconds < 55) return t('running:aboutSeconds', { count: seconds <= 5 ? 5 : Math.round(seconds / 5) * 5 })
  return t('running:aboutMinutes', { count: Math.max(1, Math.round(seconds / 60)) })
}
