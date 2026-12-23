// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { useParams } from '@tanstack/react-router'
import { Download, ExternalLink, RefreshCw, Search, Trash2 } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { instanceQuery } from '../../api/instances'
import {
  modSearchQuery,
  modsQuery,
  modUpdatesQuery,
  modVersionsQuery,
  readyUpdates,
  sourceNames,
  useModOps,
  type Mod,
  type ModProject,
  type ModSource,
} from '../../api/mods'
import { BundlesCard } from '../../components/BundlesCard'
import { ModpackCard } from '../../components/ModpackCard'
import { ConfirmDialog, Dialog } from '../../components/Dialog'
import { SelectField, Toggle } from '../../components/forms'
import { Alert, Button, Card, CardTitle, Field, Spinner } from '../../components/ui'
import { formatBytes } from '../../lib/format'
import { modIcon } from '../../lib/mods'
import { can } from '../../lib/permissions'
import { Trans } from '../../components/Trans'
import { t } from '../../lib/i18n'

/** Mods and plugins from Modrinth, Hangar and CurseForge. */
export function ModsTab() {
  const { id } = useParams({ from: '/app/instances/$id' })
  const { data: inst } = useQuery(instanceQuery(id))
  const list = useQuery(modsQuery(id))
  const updates = useQuery(modUpdatesQuery(id))
  const ops = useModOps(id)
  const [removing, setRemoving] = useState<Mod | null>(null)
  const editable = can(inst, 'files.write')
  const running = inst?.state === 'running' || inst?.state === 'starting'

  if (list.isPending) return <Spinner label={t('mods:loadingMods')} />
  if (list.error) return <Alert tone="critical">{list.error.message}</Alert>
  const info = list.data
  if (!info.available) {
    return (
      <Alert tone="info" title={t('mods:thisServerTakesNoMods')}>
        {info.message}
      </Alert>
    )
  }
  const label = info.label || t('mods:mods')
  const one = label.toLowerCase().replace(/s$/, '')
  const updateFor = new Map((updates.data?.updates ?? []).map((u) => [u.file, u]))
  const ready = readyUpdates(updates.data?.updates)
  const failed = Object.entries(ops.updateAll.data?.failed ?? {})
  const opError = ops.check.error ?? ops.updateAll.error ?? ops.setEnabled.error ?? ops.remove.error ?? ops.update.error
  const changedNote = running ? ' ' + t('mods:restartTheServerToUse', { value: label.toLowerCase() }) : ''

  return (
    <div className="flex flex-col gap-4">
      {inst?.installed.modpack && <ModpackCard inst={inst} />}
      <Card>
        <CardTitle
          action={
            info.mods.some((m) => m.source) && (
              <div className="flex flex-wrap justify-end gap-2">
                <Button
                  variant="secondary"
                  icon={<RefreshCw className="size-4" />}
                  loading={updates.isFetching || ops.check.isPending}
                  onClick={() => ops.check.mutate()}
                >
                  {t('mods:checkForUpdates')}
                </Button>
                {editable && ready.length > 1 && (
                  <Button
                    icon={<Download className="size-4" />}
                    loading={ops.updateAll.isPending}
                    onClick={() => ops.updateAll.mutate()}
                  >
                    {t('mods:updateAll', { number: ready.length })}
                  </Button>
                )}
              </div>
            )
          }
        >
          {t('mods:installed', { value: label.toLowerCase() })}
        </CardTitle>
        <p className="mb-3 text-sm text-muted">
          <Trans
            i18nKey="mods:liveInTheFolderRun"
            values={{
              label,
              dir: info.dir,
              gameVersion:
                info.gameVersion && ' ' + t('mods:andAreMatchedToMinecraft', { gameVersion: info.gameVersion }),
              changedNote,
            }}
            components={{ 1: <code /> }}
          />
        </p>
        {ops.updateAll.data && (
          <div className="mb-3">
            <Alert
              tone={failed.length ? 'warning' : 'info'}
              title={failed.length ? t('mods:someWereNotUpdated') : t('mods:updated')}
            >
              {failed.length
                ? failed.map(([f, why]) => (
                    <span key={f} className="block">
                      {f}: {why}
                    </span>
                  ))
                : running
                  ? t('mods:restartTheServerToUse2')
                  : t('mods:theyAreUsedFromThe')}
            </Alert>
          </div>
        )}
        {updates.data && info.mods.some((m) => m.source) && (
          <div className="mb-3">
            <Alert tone="info">
              {ready.length === 0
                ? t('mods:noUpdatesToInstall')
                : t('mods:updatesAvailableThatFitThis', { count: ready.length })}
              {Object.keys(updates.data.errors).length > 0 &&
                ' ' + t('mods:couldNotCheck', { value: Object.keys(updates.data.errors).join(', ') })}
            </Alert>
          </div>
        )}
        {updates.error && (
          <div className="mb-3">
            <Alert tone="critical">{updates.error.message}</Alert>
          </div>
        )}
        {opError && (
          <div className="mb-3">
            <Alert tone="critical">{opError.message}</Alert>
          </div>
        )}
        {info.mods.length === 0 ? (
          <p className="text-sm text-muted">{t('mods:noYetSearchForSome', { value: label.toLowerCase() })}</p>
        ) : (
          <ul className="divide-y divide-border rounded-lg border border-border">
            {info.mods.map((m) => {
              const u = updateFor.get(m.file)
              return (
                <li key={m.file} className="flex flex-wrap items-center gap-3 px-3 py-3">
                  <div className="min-w-0 flex-1 basis-48">
                    <p className="font-medium">
                      {m.name} {m.version && <span className="text-sm font-normal text-muted">{m.version}</span>}
                    </p>
                    <p className="text-sm text-muted">
                      {m.pack
                        ? t('mods:fromTheModpack')
                        : m.source
                          ? sourceNames[m.source]
                          : m.file === 'hearthkeep-crops.jar'
                            ? t('mods:partOfHearthkeep')
                            : t('mods:addedByHand')}
                      {m.dependency && ' ' + t('mods:neededByAnother') + ' ' + one}
                      {m.missing && ' ' + t('mods:fileMissing')}
                      {u?.incompatible && ' ' + t('mods:notMadeForThisGame')}
                    </p>
                    {u?.latest && (
                      <p className="text-sm text-accent">
                        {t('mods:update', {
                          name: u.latest.name,
                          unavailable: u.latest.unavailable && ` (${u.latest.unavailable})`,
                        })}
                      </p>
                    )}
                  </div>
                  {editable && u?.latest && !u.latest.unavailable && (
                    <Button
                      variant="secondary"
                      icon={<Download className="size-4" />}
                      loading={ops.update.isPending && ops.update.variables === m.file}
                      onClick={() => ops.update.mutate(m.file)}
                    >
                      {t('mods:update2')}
                    </Button>
                  )}
                  <Toggle
                    label={t('mods:on')}
                    checked={m.enabled}
                    disabled={!editable || ops.setEnabled.isPending || m.missing}
                    onChange={(enabled) => ops.setEnabled.mutate({ file: m.file, enabled })}
                  />
                  {editable && (
                    <Button
                      variant="ghost"
                      aria-label={t('mods:remove', { name: m.name })}
                      icon={<Trash2 className="size-4" />}
                      onClick={() => setRemoving(m)}
                    />
                  )}
                </li>
              )
            })}
          </ul>
        )}
      </Card>
      <BundlesCard id={id} editable={editable} running={running} />
      {editable && <AddMods id={id} sources={info.sources} hasKey={info.curseforgeKey} label={label} />}
      <ConfirmDialog
        open={!!removing}
        title={t('mods:remove2', { name: removing?.name ?? one })}
        confirmLabel={t('mods:remove3')}
        danger
        onClose={() => setRemoving(null)}
        onConfirm={() => {
          if (removing) ops.remove.mutate(removing.file)
          setRemoving(null)
        }}
      >
        {t('mods:theFileIsDeletedFrom', { label })}
      </ConfirmDialog>
    </div>
  )
}

function AddMods({ id, sources, hasKey, label }: { id: string; sources: string[]; hasKey: boolean; label: string }) {
  const usable = sources.filter((s) => s !== 'curseforge' || hasKey)
  const [source, setSource] = useState(usable[0] ?? '')
  const [typed, setTyped] = useState('')
  const [query, setQuery] = useState('')
  const [offset, setOffset] = useState(0)
  const [picking, setPicking] = useState<ModProject | null>(null)
  const [done, setDone] = useState<string>('')
  const ops = useModOps(id)
  const results = useQuery(modSearchQuery(id, source, query, offset))
  const submit = (e: FormEvent) => {
    e.preventDefault()
    setQuery(typed.trim())
    setOffset(0)
  }
  const install = (p: ModProject, versionId?: string) => {
    setDone('')
    ops.install.mutate(
      { source: source as ModSource, projectId: p.id, versionId },
      {
        onSuccess: (installed) => {
          setPicking(null)
          setDone(installed.map((m) => m.name).join(', '))
        },
      },
    )
  }
  const total = results.data?.total ?? 0

  return (
    <Card>
      <CardTitle>{t('mods:add', { value: label.toLowerCase() })}</CardTitle>
      {sources.includes('curseforge') && !hasKey && (
        <p className="mb-3 text-sm text-muted">{t('mods:curseforgeNeedsAnApiKey')}</p>
      )}
      <form onSubmit={submit} className="mb-3 flex flex-col gap-3 sm:flex-row sm:items-end">
        {usable.length > 1 && (
          <div className="sm:w-44">
            <SelectField
              label={t('mods:site')}
              value={source}
              onChange={(e) => {
                setSource(e.target.value)
                setOffset(0)
              }}
              options={usable.map((s) => ({ value: s, label: sourceNames[s] ?? s }))}
            />
          </div>
        )}
        <div className="flex-1">
          <Field
            label={t('mods:search')}
            type="search"
            placeholder={t('mods:nameEGLithium')}
            value={typed}
            onChange={(e) => setTyped(e.target.value)}
          />
        </div>
        <Button type="submit" icon={<Search className="size-4" />}>
          {t('mods:search')}
        </Button>
      </form>
      {done && (
        <div className="mb-3">
          <Alert tone="info" title={t('mods:installed2')}>
            {done}.
          </Alert>
        </div>
      )}
      {ops.install.error && !picking && (
        <div className="mb-3">
          <Alert tone="critical" title={t('mods:notInstalled')}>
            {ops.install.error.message}
          </Alert>
        </div>
      )}
      {results.isPending ? (
        <Spinner label={t('mods:searching')} />
      ) : results.error ? (
        <Alert tone="critical">{results.error.message}</Alert>
      ) : results.data.projects.length === 0 ? (
        <p className="text-sm text-muted">{t('mods:nothingFoundForThisServers')}</p>
      ) : (
        <>
          <p className="mb-2 text-sm text-muted" role="status">
            {t('mods:thatFitThisServerIn', {
              value: query ? t('mods:resultsFor', { query }) : t('mods:mostDownloaded'),
              value2: total.toLocaleString(),
            })}
          </p>
          <ul className="divide-y divide-border rounded-lg border border-border">
            {results.data.projects.map((p) => (
              <li key={p.id} className="flex flex-wrap items-center gap-3 px-3 py-3">
                {modIcon(p.iconUrl) ? (
                  <img
                    src={modIcon(p.iconUrl)}
                    alt=""
                    className="size-10 shrink-0 rounded"
                    loading="lazy"
                    referrerPolicy="no-referrer"
                  />
                ) : (
                  <div className="size-10 shrink-0 rounded bg-surface-2" />
                )}
                <div className="min-w-0 flex-1 basis-48">
                  <p className="font-medium">
                    {p.name}
                    {p.pageUrl && (
                      <a
                        href={p.pageUrl}
                        target="_blank"
                        rel="noreferrer noopener"
                        className="ml-1 inline-flex align-middle text-muted hover:text-fg"
                        aria-label={t('mods:openSPage', { name: p.name })}
                      >
                        <ExternalLink className="size-3.5" />
                      </a>
                    )}
                  </p>
                  <p className="line-clamp-2 text-sm text-muted">{p.summary}</p>
                  <p className="text-xs text-muted">
                    {t('mods:downloads', {
                      author: p.author && t('mods:by', { author: p.author }) + ' ',
                      value: p.downloads.toLocaleString(),
                    })}
                  </p>
                </div>
                <div className="flex gap-2">
                  <Button variant="ghost" onClick={() => setPicking(p)}>
                    {t('mods:versions')}
                  </Button>
                  <Button
                    loading={ops.install.isPending && ops.install.variables?.projectId === p.id}
                    disabled={ops.install.isPending}
                    onClick={() => install(p)}
                  >
                    {t('mods:install')}
                  </Button>
                </div>
              </li>
            ))}
          </ul>
          {total > 20 && (
            <div className="mt-3 flex items-center justify-between">
              <Button variant="secondary" disabled={offset === 0} onClick={() => setOffset(Math.max(0, offset - 20))}>
                {t('mods:previous')}
              </Button>
              <span className="text-sm text-muted">
                {offset + 1}–{Math.min(offset + 20, total)}
              </span>
              <Button variant="secondary" disabled={offset + 20 >= total} onClick={() => setOffset(offset + 20)}>
                {t('mods:next')}
              </Button>
            </div>
          )}
        </>
      )}
      <VersionsDialog
        id={id}
        source={source}
        project={picking}
        installing={ops.install.isPending}
        error={picking ? ops.install.error?.message : undefined}
        onClose={() => setPicking(null)}
        onInstall={(v) => picking && install(picking, v)}
      />
    </Card>
  )
}

function VersionsDialog({
  id,
  source,
  project,
  installing,
  error,
  onClose,
  onInstall,
}: {
  id: string
  source: string
  project: ModProject | null
  installing: boolean
  error?: string
  onClose: () => void
  onInstall: (versionId: string) => void
}) {
  const versions = useQuery(modVersionsQuery(id, source, project?.id ?? ''))
  return (
    <Dialog open={!!project} onClose={onClose} title={t('mods:versions2', { name: project?.name ?? '' })}>
      {error && (
        <div className="mb-3">
          <Alert tone="critical">{error}</Alert>
        </div>
      )}
      {versions.isPending ? (
        <Spinner label={t('mods:loadingVersions')} />
      ) : versions.error ? (
        <Alert tone="critical">{versions.error.message}</Alert>
      ) : versions.data.length === 0 ? (
        <p className="text-sm text-muted">{t('mods:noVersionFitsThisServer')}</p>
      ) : (
        <ul className="divide-y divide-border">
          {versions.data.map((v) => (
            <li key={v.id} className="flex items-center gap-3 py-2">
              <div className="min-w-0 flex-1">
                <p className="truncate font-medium">{v.name}</p>
                <p className="text-sm text-muted">
                  {v.channel !== 'release' && `${v.channel} · `}
                  {new Date(v.published).toLocaleDateString()}
                  {v.file.size > 0 && ` · ${formatBytes(v.file.size)}`}
                  {v.unavailable && ` · ${v.unavailable}`}
                </p>
              </div>
              <Button variant="secondary" disabled={installing || !!v.unavailable} onClick={() => onInstall(v.id)}>
                {t('mods:install')}
              </Button>
            </li>
          ))}
        </ul>
      )}
    </Dialog>
  )
}
