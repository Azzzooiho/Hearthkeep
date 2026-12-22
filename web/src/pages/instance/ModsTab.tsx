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
import { ConfirmDialog, Dialog } from '../../components/Dialog'
import { SelectField, Toggle } from '../../components/forms'
import { Alert, Button, Card, CardTitle, Field, Spinner } from '../../components/ui'
import { formatBytes } from '../../lib/format'
import { modIcon } from '../../lib/mods'
import { can } from '../../lib/permissions'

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

  if (list.isPending) return <Spinner label="Loading mods" />
  if (list.error) return <Alert tone="critical">{list.error.message}</Alert>
  const info = list.data
  if (!info.available) {
    return (
      <Alert tone="info" title="This server takes no mods">
        {info.message}
      </Alert>
    )
  }
  const label = info.label || 'Mods'
  const one = label.toLowerCase().replace(/s$/, '')
  const updateFor = new Map((updates.data?.updates ?? []).map((u) => [u.file, u]))
  const ready = readyUpdates(updates.data?.updates)
  const failed = Object.entries(ops.updateAll.data?.failed ?? {})
  const opError = ops.check.error ?? ops.updateAll.error ?? ops.setEnabled.error ?? ops.remove.error ?? ops.update.error
  const changedNote = running ? ` Restart the server to use new or changed ${label.toLowerCase()}.` : ''

  return (
    <div className="flex flex-col gap-4">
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
                  Check for updates
                </Button>
                {editable && ready.length > 1 && (
                  <Button
                    icon={<Download className="size-4" />}
                    loading={ops.updateAll.isPending}
                    onClick={() => ops.updateAll.mutate()}
                  >
                    Update all ({ready.length})
                  </Button>
                )}
              </div>
            )
          }
        >
          Installed {label.toLowerCase()}
        </CardTitle>
        <p className="mb-3 text-sm text-muted">
          {label} live in the <code>{info.dir}</code> folder
          {info.gameVersion && ` and are matched to Minecraft ${info.gameVersion}`}. {label} run code on your server:
          only add ones you trust.{changedNote}
        </p>
        {ops.updateAll.data && (
          <div className="mb-3">
            <Alert
              tone={failed.length ? 'warning' : 'info'}
              title={failed.length ? 'Some were not updated' : 'Updated'}
            >
              {failed.length
                ? failed.map(([f, why]) => (
                    <span key={f} className="block">
                      {f}: {why}
                    </span>
                  ))
                : running
                  ? 'Restart the server to use them.'
                  : 'They are used from the next start.'}
            </Alert>
          </div>
        )}
        {updates.data && info.mods.some((m) => m.source) && (
          <div className="mb-3">
            <Alert tone="info">
              {ready.length === 0
                ? 'No updates to install.'
                : `${ready.length === 1 ? '1 update' : `${ready.length} updates`} available that fit this server.`}
              {Object.keys(updates.data.errors).length > 0 &&
                ` Could not check: ${Object.keys(updates.data.errors).join(', ')}.`}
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
          <p className="text-sm text-muted">No {label.toLowerCase()} yet. Search for some below.</p>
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
                      {m.source ? sourceNames[m.source] : 'Added by hand'}
                      {m.dependency && ' · needed by another ' + one}
                      {m.missing && ' · file missing'}
                      {u?.incompatible && ' · not made for this game version'}
                    </p>
                    {u?.latest && (
                      <p className="text-sm text-accent">
                        Update: {u.latest.name}
                        {u.latest.unavailable && ` (${u.latest.unavailable})`}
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
                      Update
                    </Button>
                  )}
                  <Toggle
                    label="On"
                    checked={m.enabled}
                    disabled={!editable || ops.setEnabled.isPending || m.missing}
                    onChange={(enabled) => ops.setEnabled.mutate({ file: m.file, enabled })}
                  />
                  {editable && (
                    <Button
                      variant="ghost"
                      aria-label={`Remove ${m.name}`}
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
      {editable && <AddMods id={id} sources={info.sources} hasKey={info.curseforgeKey} label={label} />}
      <ConfirmDialog
        open={!!removing}
        title={`Remove ${removing?.name ?? one}?`}
        confirmLabel="Remove"
        danger
        onClose={() => setRemoving(null)}
        onConfirm={() => {
          if (removing) ops.remove.mutate(removing.file)
          setRemoving(null)
        }}
      >
        The file is deleted from the server. {label} that needed it may stop working. Take a backup first if you are
        unsure.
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
      <CardTitle>Add {label.toLowerCase()}</CardTitle>
      {sources.includes('curseforge') && !hasKey && (
        <p className="mb-3 text-sm text-muted">
          CurseForge needs an API key. An administrator can add one on the Mod sites page.
        </p>
      )}
      <form onSubmit={submit} className="mb-3 flex flex-col gap-3 sm:flex-row sm:items-end">
        {usable.length > 1 && (
          <div className="sm:w-44">
            <SelectField
              label="Site"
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
            label="Search"
            type="search"
            placeholder="Name, e.g. Lithium"
            value={typed}
            onChange={(e) => setTyped(e.target.value)}
          />
        </div>
        <Button type="submit" icon={<Search className="size-4" />}>
          Search
        </Button>
      </form>
      {done && (
        <div className="mb-3">
          <Alert tone="info" title="Installed">
            {done}.
          </Alert>
        </div>
      )}
      {ops.install.error && !picking && (
        <div className="mb-3">
          <Alert tone="critical" title="Not installed">
            {ops.install.error.message}
          </Alert>
        </div>
      )}
      {results.isPending ? (
        <Spinner label="Searching" />
      ) : results.error ? (
        <Alert tone="critical">{results.error.message}</Alert>
      ) : results.data.projects.length === 0 ? (
        <p className="text-sm text-muted">Nothing found for this server's version.</p>
      ) : (
        <>
          <p className="mb-2 text-sm text-muted" role="status">
            {query ? `Results for "${query}"` : 'Most downloaded'} that fit this server ({total.toLocaleString()} in
            all)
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
                        aria-label={`Open ${p.name}'s page`}
                      >
                        <ExternalLink className="size-3.5" />
                      </a>
                    )}
                  </p>
                  <p className="line-clamp-2 text-sm text-muted">{p.summary}</p>
                  <p className="text-xs text-muted">
                    {p.author && `by ${p.author} · `}
                    {p.downloads.toLocaleString()} downloads
                  </p>
                </div>
                <div className="flex gap-2">
                  <Button variant="ghost" onClick={() => setPicking(p)}>
                    Versions
                  </Button>
                  <Button
                    loading={ops.install.isPending && ops.install.variables?.projectId === p.id}
                    disabled={ops.install.isPending}
                    onClick={() => install(p)}
                  >
                    Install
                  </Button>
                </div>
              </li>
            ))}
          </ul>
          {total > 20 && (
            <div className="mt-3 flex items-center justify-between">
              <Button variant="secondary" disabled={offset === 0} onClick={() => setOffset(Math.max(0, offset - 20))}>
                Previous
              </Button>
              <span className="text-sm text-muted">
                {offset + 1}–{Math.min(offset + 20, total)}
              </span>
              <Button variant="secondary" disabled={offset + 20 >= total} onClick={() => setOffset(offset + 20)}>
                Next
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
    <Dialog open={!!project} onClose={onClose} title={`${project?.name ?? ''}: versions`}>
      {error && (
        <div className="mb-3">
          <Alert tone="critical">{error}</Alert>
        </div>
      )}
      {versions.isPending ? (
        <Spinner label="Loading versions" />
      ) : versions.error ? (
        <Alert tone="critical">{versions.error.message}</Alert>
      ) : versions.data.length === 0 ? (
        <p className="text-sm text-muted">No version fits this server.</p>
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
                Install
              </Button>
            </li>
          ))}
        </ul>
      )}
    </Dialog>
  )
}
