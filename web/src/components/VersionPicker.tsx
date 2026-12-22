// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import clsx from 'clsx'
import { ChevronRight, Search } from 'lucide-react'
import { useId, useMemo, useState, type ReactNode } from 'react'
import { type GameVersion, type Template, versionDetailsQuery, versionsQuery } from '../api/instances'
import { addonWord, filterVersions, groupVersions } from '../lib/versions'
import { Toggle } from './forms'
import { Alert, Field, Spinner } from './ui'
import { t } from '../lib/i18n'

function Badge({ tone = 'accent', children }: { tone?: 'accent' | 'muted' | 'warn'; children: ReactNode }) {
  return (
    <span
      className={clsx(
        'rounded-full px-2 py-0.5 text-xs font-medium',
        tone === 'accent' && 'bg-accent/15 text-accent',
        tone === 'muted' && 'bg-surface-2 text-muted',
        tone === 'warn' && 'bg-warn/15 text-warn',
      )}
    >
      {children}
    </span>
  )
}

interface PickProps {
  template: Template
  flavor: string
  version: string
  onFlavor: (v: string) => void
  onVersion: (v: string) => void
  error?: string
}

/** Server type cards, then the version. The settings are `flavor` and `version`. */
export function VersionFields({ template: tpl, flavor, version, onFlavor, onVersion, error }: PickProps) {
  const type = tpl.settings.find((s) => s.key === 'flavor')
  return (
    <div className="flex flex-col gap-5">
      {type && (
        <div>
          <p className="mb-1.5 text-sm font-medium" id="flavor-label">
            {type.label}
          </p>
          <div role="radiogroup" aria-labelledby="flavor-label" className="grid grid-cols-1 gap-2 sm:grid-cols-2">
            {(type.options ?? []).map((o) => (
              <button
                key={o.value}
                type="button"
                role="radio"
                aria-checked={flavor === o.value}
                onClick={() => onFlavor(o.value)}
                className={clsx(
                  'min-h-11 rounded-lg border p-3 text-left transition',
                  flavor === o.value ? 'border-accent bg-accent/10' : 'border-border hover:border-accent/50',
                )}
              >
                <span className="flex flex-wrap items-center gap-2 font-medium">
                  {o.label || o.value}
                  {o.value === type.default && <Badge>{t('versionPicker:recommended')}</Badge>}
                </span>
                {o.description && <span className="block text-sm text-muted">{o.description}</span>}
              </button>
            ))}
          </div>
        </div>
      )}
      <VersionPicker key={flavor} template={tpl} flavor={flavor} value={version} onChange={onVersion} error={error} />
    </div>
  )
}

/** "Latest" first, then every version by major release, folded up. */
export function VersionPicker({
  template: tpl,
  flavor,
  value,
  onChange,
  error,
}: {
  template: Template
  flavor: string
  value: string
  onChange: (v: string) => void
  error?: string
}) {
  const labelId = useId()
  const list = useQuery(versionsQuery(tpl.id, flavor))
  const details = useQuery({ ...versionDetailsQuery(tpl.id, flavor, value), enabled: !!value && !list.error })
  const [search, setSearch] = useState('')
  const [opened, setOpened] = useState<Record<string, boolean>>({})
  const all = useMemo(() => list.data?.versions ?? [], [list.data])
  const selected = all.find((v) => v.id === value)
  // A chosen test version must not be hidden from its owner.
  const [experimental, setExperimental] = useState<boolean | null>(null)
  const showExperimental = experimental ?? !!selected?.experimental
  const [why, setWhy] = useState<GameVersion | null>(null)
  const shown = useMemo(() => filterVersions(all, search, showExperimental), [all, search, showExperimental])
  const groups = useMemo(() => groupVersions(shown), [shown])

  const label = tpl.settings.find((s) => s.key === 'version')?.label ?? t('versionPicker:version')
  if (list.isPending) return <Spinner label={t('versionPicker:loadingTheVersionList')} />
  if (list.error)
    return (
      <Field
        label={label}
        value={value}
        onChange={(e) => onChange(e.target.value.trim())}
        error={error}
        hint={t('versionPicker:theVersionListCouldNot')}
      />
    )

  const hidden = all.filter((v) => v.experimental).length
  const pick = (v: GameVersion) => {
    if (v.unsupported) return setWhy(v)
    setWhy(null)
    onChange(v.id)
  }
  const row = (v: GameVersion) => (
    <VersionRow
      key={v.id}
      v={v}
      checked={value === v.id}
      latest={v.id === list.data.latest}
      word={addonWord(flavor)}
      onPick={() => pick(v)}
      why={why?.id === v.id ? why.unsupported : undefined}
    />
  )
  return (
    <div role="radiogroup" aria-labelledby={labelId} className="flex flex-col gap-2">
      <p id={labelId} className="text-sm font-medium">
        {label}
      </p>
      <button
        type="button"
        role="radio"
        aria-checked={value === 'latest'}
        onClick={() => {
          setWhy(null)
          onChange('latest')
        }}
        className={clsx(
          'flex min-h-11 flex-wrap items-center gap-2 rounded-lg border p-3 text-left',
          value === 'latest' ? 'border-accent bg-accent/10' : 'border-border hover:border-accent/50',
        )}
      >
        <span className="font-medium">{t('versionPicker:latestRecommended')}</span>
        {list.data.latest && (
          <span className="text-sm text-muted">{t('versionPicker:now', { latest: list.data.latest })}</span>
        )}
      </button>

      {all.length > 8 && (
        <div className="relative">
          <Search className="pointer-events-none absolute top-3.5 left-3 size-4 text-muted" aria-hidden />
          <input
            type="search"
            aria-label={t('versionPicker:searchVersions')}
            placeholder={t('versionPicker:orSearchForAVersion')}
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            className="min-h-11 w-full rounded-lg border border-border bg-surface pr-3 pl-9 text-base focus:border-accent focus:outline-none"
          />
        </div>
      )}
      <div className="max-h-80 overflow-y-auto rounded-lg border border-border">
        {groups.map(({ group, versions }) => {
          if (!group) return <div key="_">{versions.map(row)}</div>
          const open = opened[group] ?? (search !== '' || versions.some((v) => v.id === value))
          const popular = versions.some((v) => v.popular)
          return (
            <div key={group} className="border-b border-border last:border-b-0">
              <button
                type="button"
                aria-expanded={open}
                onClick={() => setOpened((o) => ({ ...o, [group]: !open }))}
                className="flex min-h-11 w-full items-center gap-2 px-3 text-left text-sm font-medium hover:bg-surface-2"
              >
                <ChevronRight className={clsx('size-4 text-muted transition', open && 'rotate-90')} aria-hidden />
                {group}
                <span className="font-normal text-muted">
                  {versions.length === 1 ? '1 version' : t('versionPicker:versions', { number: versions.length })}
                </span>
                {popular && !open && (
                  <Badge tone="muted">{t('versionPicker:mostSupportThis', { flavor: addonWord(flavor) })}</Badge>
                )}
              </button>
              {open && <div className="pb-1 pl-4">{versions.map(row)}</div>}
            </div>
          )
        })}
        {shown.length === 0 && (
          <p className="p-3 text-sm text-muted">
            {t('versionPicker:nothingFound', {
              value: !showExperimental && hidden > 0 && ' (experimental versions are hidden)',
            })}
          </p>
        )}
      </div>
      {hidden > 0 && (
        <Toggle
          label={t('versionPicker:showExperimentalVersions')}
          hint={t('versionPicker:testVersionsTheyCanHave')}
          checked={showExperimental}
          onChange={setExperimental}
        />
      )}
      {error && <p className="text-sm text-danger">{error}</p>}
      {details.error ? (
        <Alert tone="warning">{details.error.message}</Alert>
      ) : (
        details.data && (
          <p className="text-sm text-muted" data-testid="version-details">
            {t('versionPicker:installs', {
              version: details.data.version,
              build: details.data.build && ' ' + t('versionPicker:build', { build: details.data.build }),
              java:
                details.data.java && ' ' + t('versionPicker:withJavaPickedAutomatically', { java: details.data.java }),
            })}
            {details.data.note && <span className="text-warn"> {details.data.note}</span>}
          </p>
        )
      )}
    </div>
  )
}

function VersionRow({
  v,
  checked,
  latest,
  word,
  onPick,
  why,
}: {
  v: GameVersion
  checked: boolean
  latest: boolean
  word: string
  onPick: () => void
  why?: string
}) {
  return (
    <button
      type="button"
      role="radio"
      aria-checked={checked}
      // Not `disabled`: a tap on a phone still has to say why.
      aria-disabled={v.unsupported ? true : undefined}
      title={v.unsupported}
      onClick={onPick}
      className={clsx(
        'flex min-h-11 w-full flex-wrap items-center gap-2 rounded-lg px-3 text-left text-sm',
        checked ? 'bg-accent/10 font-medium' : 'hover:bg-surface-2',
        v.unsupported && 'cursor-not-allowed',
      )}
    >
      <span
        aria-hidden
        className={clsx('size-4 shrink-0 rounded-full border', checked ? 'border-4 border-accent' : 'border-border')}
      />
      <span className={clsx(v.unsupported && 'text-muted line-through')}>{v.label || v.id}</span>
      {latest && <Badge>{t('versionPicker:latest')}</Badge>}
      {v.popular && <Badge tone="muted">{t('versionPicker:mostSupportThis2', { word })}</Badge>}
      {v.experimental && <Badge tone="warn">{t('versionPicker:experimental')}</Badge>}
      {v.unsupported && <span className={clsx('text-muted', !why && 'sr-only')}>{v.unsupported}</span>}
    </button>
  )
}
