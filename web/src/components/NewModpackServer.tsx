// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { ArrowLeft, ExternalLink, Search } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { type Template, useCreateInstance } from '../api/instances'
import {
  type ModpackChoice,
  type ModpackHit,
  modpackPreviewQuery,
  modpackSearchQuery,
  modpackVersionsQuery,
  type PackSite,
} from '../api/modpacks'
import { sourceNames } from '../api/mods'
import { formatBytes, formatMiB } from '../lib/format'
import { t } from '../lib/i18n'
import { modIcon } from '../lib/mods'
import { SelectField } from './forms'
import { LeftOut, PackUpload } from './ModpackParts'
import { Trans } from './Trans'
import { Alert, Button, Card, CardTitle, Field, Spinner } from './ui'

/** Makes a server from a modpack: find one, see what it needs, create it. */
export function NewModpackServer({ template }: { template: Template }) {
  const [hit, setHit] = useState<ModpackHit>()
  const [file, setFile] = useState<ModpackChoice>()
  // Kept here, so going back shows the same list again.
  const [search, setSearch] = useState<{ source: PackSite; query: string; offset: number }>({
    source: 'modrinth',
    query: '',
    offset: 0,
  })
  if (hit || file)
    return (
      <PackForm
        template={template}
        hit={hit}
        file={file}
        onBack={() => {
          setHit(undefined)
          setFile(undefined)
        }}
      />
    )
  return (
    <>
      <PackSearch search={search} onSearch={setSearch} onPick={setHit} />
      <Card>
        <CardTitle>{t('modpacks:uploadAPack')}</CardTitle>
        <PackUpload help={t('modpacks:uploadHelp')} onPack={setFile} />
      </Card>
    </>
  )
}

type SearchState = { source: PackSite; query: string; offset: number }

function PackSearch({
  search,
  onSearch,
  onPick,
}: {
  search: SearchState
  onSearch: (s: SearchState) => void
  onPick: (p: ModpackHit) => void
}) {
  const [typed, setTyped] = useState(search.query)
  const results = useQuery(modpackSearchQuery(search.source, search.query, search.offset))
  const submit = (e: FormEvent) => {
    e.preventDefault()
    onSearch({ ...search, query: typed.trim(), offset: 0 })
  }
  const total = results.data?.total ?? 0
  return (
    <Card>
      <CardTitle>{t('modpacks:findAPack')}</CardTitle>
      <p className="mb-3 text-sm text-muted">{t('modpacks:onlyServer')}</p>
      <form onSubmit={submit} className="mb-3 flex flex-col gap-3 sm:flex-row sm:items-end">
        <div className="sm:w-44">
          <SelectField
            label={t('modpacks:site')}
            value={search.source}
            onChange={(e) => onSearch({ ...search, source: e.target.value as PackSite, offset: 0 })}
            options={['modrinth', 'curseforge'].map((s) => ({ value: s, label: sourceNames[s] ?? s }))}
          />
        </div>
        <div className="flex-1">
          <Field
            label={t('modpacks:search')}
            type="search"
            placeholder={t('modpacks:placeholder')}
            value={typed}
            onChange={(e) => setTyped(e.target.value)}
          />
        </div>
        <Button type="submit" icon={<Search className="size-4" />}>
          {t('modpacks:search')}
        </Button>
      </form>
      {results.isPending ? (
        <Spinner label={t('modpacks:searching')} />
      ) : results.error ? (
        <Alert tone="critical">
          {results.error.message}
          {search.source === 'curseforge' && <span className="mt-1 block">{t('modpacks:curseforgeNeedsAKey')}</span>}
        </Alert>
      ) : results.data.packs.length === 0 ? (
        <p className="text-sm text-muted">{t('modpacks:nothingFound')}</p>
      ) : (
        <>
          <p className="mb-2 text-sm text-muted" role="status">
            {t('modpacks:listed', {
              value: search.query ? t('modpacks:resultsFor', { query: search.query }) : t('modpacks:mostDownloaded'),
              total: total.toLocaleString(),
            })}
          </p>
          <ul className="divide-y divide-border rounded-lg border border-border">
            {results.data.packs.map((p) => (
              <PackRow key={p.id} pack={p} onPick={() => onPick(p)} />
            ))}
          </ul>
          <div className="mt-3 flex justify-between gap-2">
            <Button
              variant="secondary"
              disabled={search.offset === 0}
              onClick={() => onSearch({ ...search, offset: Math.max(0, search.offset - 20) })}
            >
              {t('modpacks:earlier')}
            </Button>
            <Button
              variant="secondary"
              disabled={search.offset + 20 >= total}
              onClick={() => onSearch({ ...search, offset: search.offset + 20 })}
            >
              {t('modpacks:more')}
            </Button>
          </div>
        </>
      )}
    </Card>
  )
}

const loaderNames: Record<string, string> = { fabric: 'Fabric', forge: 'Forge', neoforge: 'NeoForge' }

function PackRow({ pack: p, onPick }: { pack: ModpackHit; onPick: () => void }) {
  const newest = p.gameVersions.at(-1)
  const facts = [
    newest && t('modpacks:minecraft', { version: newest }),
    p.loaders
      .map((l) => loaderNames[l])
      .filter(Boolean)
      .join(', '),
    p.memoryMib && t('modpacks:about', { amount: formatMiB(p.memoryMib) }),
  ].filter(Boolean)
  return (
    <li className="flex flex-wrap items-center gap-3 px-3 py-3">
      <PackIcon url={p.iconUrl} />
      <div className="min-w-0 flex-1 basis-48">
        <p className="font-medium">
          {p.name}
          {p.pageUrl && (
            <a
              href={p.pageUrl}
              target="_blank"
              rel="noreferrer noopener"
              className="ml-1 inline-flex align-middle text-muted hover:text-fg"
              aria-label={t('modpacks:pageOf', { name: p.name })}
            >
              <ExternalLink className="size-4" />
            </a>
          )}
        </p>
        <p className="line-clamp-2 text-sm text-muted">{p.summary}</p>
        <p className="mt-0.5 text-sm" title={p.memoryMib ? t('modpacks:aboutMemoryWhy') : undefined}>
          {facts.join(' · ')}
        </p>
      </div>
      <Button variant="secondary" aria-label={t('modpacks:chooseName', { name: p.name })} onClick={onPick}>
        {t('modpacks:choose')}
      </Button>
    </li>
  )
}

function PackIcon({ url }: { url?: string }) {
  const src = modIcon(url)
  return src ? (
    <img src={src} alt="" className="size-12 shrink-0 rounded-lg" loading="lazy" referrerPolicy="no-referrer" />
  ) : (
    <div className="size-12 shrink-0 rounded-lg bg-surface-2" />
  )
}

function PackForm({
  template,
  hit,
  file,
  onBack,
}: {
  template: Template
  hit?: ModpackHit
  file?: ModpackChoice
  onBack: () => void
}) {
  const navigate = useNavigate()
  const create = useCreateInstance()
  const versions = useQuery(modpackVersionsQuery((hit?.source ?? 'modrinth') as PackSite, hit?.id ?? ''))
  const list = versions.data ?? []
  const [picked, setPicked] = useState('')
  const first = list.find((v) => v.channel === 'release' && !v.unavailable) ?? list.find((v) => !v.unavailable)
  const version = list.find((v) => v.id === picked) ?? first
  const pack: ModpackChoice | undefined =
    file ?? (hit && version && { source: hit.source as PackSite, projectId: hit.id, versionId: version.id })
  const preview = useQuery(modpackPreviewQuery(pack))
  const [name, setName] = useState('')
  const [eula, setEula] = useState(false)
  const [lowMemory, setLowMemory] = useState(false)
  const [touched, setTouched] = useState(false)
  const p = preview.data
  const short = p?.memory.reason === 'less' || p?.memory.reason === 'tight'
  const licence = !!template.eula

  const submit = (e: FormEvent) => {
    e.preventDefault()
    setTouched(true)
    if (!pack || !p || !name.trim() || (licence && !eula)) return
    create.mutate(
      {
        name: name.trim(),
        templateId: template.id,
        settings: {},
        acceptEula: eula,
        modpack: pack,
        acceptLowMemory: short && lowMemory,
      },
      { onSuccess: (inst) => void navigate({ to: '/instances/$id', params: { id: inst.id } }) },
    )
  }

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-5">
      <Card>
        <Button
          type="button"
          variant="ghost"
          className="-ml-3"
          icon={<ArrowLeft className="size-4" />}
          onClick={onBack}
        >
          {t('modpacks:back')}
        </Button>
        <div className="mt-2 mb-4 flex items-center gap-3">
          <PackIcon url={hit?.iconUrl} />
          <h2 className="text-lg font-semibold">{hit?.name ?? p?.name ?? t('modpacks:card')}</h2>
        </div>
        <div className="flex flex-col gap-4">
          {hit && versions.isPending && <Spinner label={t('modpacks:loadingVersions')} />}
          {versions.error && <Alert tone="critical">{versions.error.message}</Alert>}
          {hit && versions.data && !version && <Alert tone="warning">{t('modpacks:noVersions')}</Alert>}
          {version && (
            <SelectField
              label={t('modpacks:version')}
              value={version.id}
              onChange={(e) => {
                setPicked(e.target.value)
                setLowMemory(false)
              }}
              options={list
                .filter((v) => !v.unavailable)
                .map((v) => ({
                  value: v.id,
                  label: v.channel === 'release' ? v.name : t('modpacks:testVersion', { name: v.name }),
                }))}
            />
          )}
          {pack && preview.isPending && <Spinner label={t('modpacks:reading')} />}
          {preview.error && <Alert tone="critical">{preview.error.message}</Alert>}
          {p && (
            <>
              <p className="rounded-lg bg-surface-2 px-3 py-2.5">
                <span className="block text-sm text-muted">{t('modpacks:youGet')}</span>
                <span className="font-medium">
                  {[
                    t('modpacks:minecraft', { version: p.minecraft }),
                    p.flavorName,
                    t('modpacks:mods', { count: p.mods }),
                    t('modpacks:memory', { amount: formatMiB(p.memory.mib) }),
                    t('modpacks:download', { size: formatBytes(p.sizeBytes) }),
                  ].join(', ')}
                </span>
              </p>
              {p.diskShort && (
                <Alert tone="critical" title={t('modpacks:diskShort')}>
                  {t('modpacks:diskShortText', { need: formatBytes(p.sizeBytes), free: formatBytes(p.diskFree ?? 0) })}
                </Alert>
              )}
              {short && (
                <Alert tone="warning" title={t('modpacks:lowMemory')}>
                  <p>
                    {t('modpacks:lowMemoryText', {
                      want: formatMiB(p.memory.recommendedMib),
                      free: formatMiB(p.memory.freeMib),
                      gets: formatMiB(p.memory.mib),
                    })}
                  </p>
                  <label className="mt-2 flex min-h-11 items-center gap-3 font-medium">
                    <input
                      type="checkbox"
                      checked={lowMemory}
                      onChange={(e) => setLowMemory(e.target.checked)}
                      className="size-5 accent-[var(--hk-accent)]"
                    />
                    {t('modpacks:lowMemoryAccept')}
                  </label>
                </Alert>
              )}
              <LeftOut left={p.left} />
              <p className="text-sm text-muted">{t('modpacks:everyoneNeeds')}</p>
            </>
          )}
          <Field
            label={t('modpacks:serverName')}
            value={name}
            onChange={(e) => setName(e.target.value)}
            maxLength={64}
            placeholder={t('modpacks:namePlaceholder')}
            error={touched && !name.trim() ? t('modpacks:nameNeeded') : undefined}
          />
          {template.eula && (
            <div className="flex flex-col gap-1.5">
              <label className="flex min-h-11 items-start gap-3 text-sm">
                <input
                  type="checkbox"
                  checked={eula}
                  onChange={(e) => setEula(e.target.checked)}
                  className="mt-1 size-5 accent-[var(--hk-accent)]"
                  aria-invalid={touched && !eula ? true : undefined}
                />
                <span>
                  <Trans
                    i18nKey="modpacks:iAccept"
                    components={{
                      1: (
                        <a
                          href={template.eula.url}
                          target="_blank"
                          rel="noreferrer noopener"
                          className="font-medium text-accent underline"
                        >
                          {template.eula.title}
                        </a>
                      ),
                    }}
                  />
                </span>
              </label>
              {touched && !eula && <p className="text-sm text-danger">{t('modpacks:eulaNeeded')}</p>}
            </div>
          )}
        </div>
      </Card>
      {create.error && (
        <Alert tone="critical" title={t('modpacks:notCreated')}>
          {create.error.message}
        </Alert>
      )}
      <div className="flex justify-end gap-2 pb-4">
        <Button type="button" variant="ghost" onClick={onBack}>
          {t('modpacks:cancel')}
        </Button>
        <Button type="submit" loading={create.isPending} disabled={!p || p.diskShort || (short && !lowMemory)}>
          {t('modpacks:create')}
        </Button>
      </div>
    </form>
  )
}
