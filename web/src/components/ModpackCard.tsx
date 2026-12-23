// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { ExternalLink } from 'lucide-react'
import { useState } from 'react'
import type { Instance } from '../api/instances'
import {
  instanceModpackQuery,
  type ModpackChange,
  type ModpackChoice,
  modpackCheckQuery,
  modpackVersionsQuery,
  type PackSite,
  useUpdateModpack,
} from '../api/modpacks'
import { formatMiB } from '../lib/format'
import { t } from '../lib/i18n'
import { can } from '../lib/permissions'
import { Dialog } from './Dialog'
import { SelectField } from './forms'
import { Fold, LeftOut, PackUpload } from './ModpackParts'
import { Trans } from './Trans'
import { Alert, Button, Card, CardTitle, Spinner } from './ui'

/** The modpack a server runs, and moving it to another version. */
export function ModpackCard({ inst }: { inst: Instance }) {
  const pack = useQuery(instanceModpackQuery(inst.id))
  const [update, setUpdate] = useState<ModpackChoice>()
  const [choosing, setChoosing] = useState(false)
  const manage = can(inst, 'instance.manage')
  const p = pack.data
  const site = p && p.source !== 'upload' ? (p.source as PackSite) : undefined
  const versions = useQuery({
    ...modpackVersionsQuery(site ?? 'modrinth', p?.projectId ?? ''),
    enabled: !!site && choosing,
  })
  if (pack.isPending) return <Spinner label={t('modpacks:card')} />
  if (!p) return <Alert tone="critical">{pack.error?.message}</Alert>
  const other = (versionId: string): ModpackChoice => ({ source: p.source, projectId: p.projectId, versionId })
  return (
    <Card>
      <CardTitle>{t('modpacks:card')}</CardTitle>
      <div className="flex flex-col gap-3 text-sm">
        <div>
          <p className="text-base font-medium">
            {t('modpacks:installedOn', { name: p.name, version: p.version })}
            {p.pageUrl && (
              <a
                href={p.pageUrl}
                target="_blank"
                rel="noreferrer noopener"
                className="ml-1 inline-flex align-middle text-muted hover:text-fg"
                aria-label={t('modpacks:pageLink')}
              >
                <ExternalLink className="size-4" />
              </a>
            )}
          </p>
          <p className="text-muted">{t('modpacks:fits', { minecraft: p.minecraft, loader: p.flavorName })}</p>
        </div>
        {p.pending ? (
          <Alert tone="warning">{t('modpacks:pending')}</Alert>
        ) : (
          <>
            {p.updateError ? (
              <p className="text-muted">{t('modpacks:couldNotCheck', { error: p.updateError })}</p>
            ) : (
              site && <p>{p.update ? t('modpacks:newer', { version: p.update.version }) : t('modpacks:upToDate')}</p>
            )}
            {manage && (
              <div className="flex flex-wrap items-end gap-2">
                {p.update && (
                  <Button onClick={() => p.update && setUpdate(other(p.update.versionId))}>
                    {t('modpacks:seeUpdate')}
                  </Button>
                )}
                {site && !choosing && (
                  <Button variant="secondary" onClick={() => setChoosing(true)}>
                    {t('modpacks:otherVersion')}
                  </Button>
                )}
              </div>
            )}
            {choosing && versions.isPending && <Spinner label={t('modpacks:loadingVersions')} />}
            {choosing && versions.error && <Alert tone="critical">{versions.error.message}</Alert>}
            {choosing && versions.data && (
              <SelectField
                label={t('modpacks:version')}
                value={p.versionId}
                onChange={(e) => setUpdate(other(e.target.value))}
                options={versions.data
                  .filter((v) => !v.unavailable || v.id === p.versionId)
                  .map((v) => ({
                    value: v.id,
                    label: v.channel === 'release' ? v.name : t('modpacks:testVersion', { name: v.name }),
                  }))}
              />
            )}
            {manage && !site && (
              <div className="flex flex-col gap-2">
                <p className="font-medium">{t('modpacks:updateFromFile')}</p>
                <PackUpload help={t('modpacks:uploadedHint')} onPack={setUpdate} />
              </div>
            )}
          </>
        )}
        <LeftOut left={p.left} />
      </div>
      {update && <UpdateDialog inst={inst} name={p.name} pack={update} onClose={() => setUpdate(undefined)} />}
    </Card>
  )
}

function UpdateDialog({
  inst,
  name,
  pack,
  onClose,
}: {
  inst: Instance
  name: string
  pack: ModpackChoice
  onClose: () => void
}) {
  const check = useQuery(modpackCheckQuery(inst.id, pack))
  const update = useUpdateModpack(inst.id)
  const [take, setTake] = useState<string[]>([])
  const c = check.data
  const live = inst.state === 'running' || inst.state === 'starting' || inst.state === 'stopping'
  const nothing = c && c.added.length + c.updated.length + c.removed.length + c.files + c.conflicts.length === 0
  const go = () =>
    c &&
    update.mutate(
      { pack, confirm: c.confirm, take },
      {
        onSuccess: onClose,
        // Most refusals mean the summary is out of date.
        onError: () => {
          setTake([])
          void check.refetch()
        },
      },
    )
  return (
    <Dialog
      open
      onClose={onClose}
      title={t('modpacks:updateTitle', { name })}
      footer={
        <>
          <Button variant="secondary" onClick={onClose}>
            {t('modpacks:cancel')}
          </Button>
          <Button onClick={go} loading={update.isPending} disabled={!c || check.isFetching || live}>
            {t('modpacks:updateTo', { version: c?.to ?? '' })}
          </Button>
        </>
      }
    >
      {check.isPending && <Spinner label={t('modpacks:checking')} />}
      {check.error && <Alert tone="critical">{check.error.message}</Alert>}
      {c && (
        <div className="flex flex-col gap-3 text-sm">
          <p className="text-base">
            <Trans i18nKey="modpacks:fromTo" values={{ from: c.from, to: c.to }} components={{ 1: <b />, 2: <b /> }} />
          </p>
          {c.fromMinecraft !== c.toMinecraft && (
            <Alert tone="warning">{t('modpacks:newMinecraft', { from: c.fromMinecraft, to: c.toMinecraft })}</Alert>
          )}
          {nothing && <p>{t('modpacks:nothingChanges')}</p>}
          <Changes title={t('modpacks:added', { count: c.added.length })} list={c.added} />
          <Changes title={t('modpacks:updated', { count: c.updated.length })} list={c.updated} />
          <Changes title={t('modpacks:removed', { count: c.removed.length })} list={c.removed} />
          {c.files > 0 && <p>{t('modpacks:files', { count: c.files })}</p>}
          {c.conflicts.length > 0 && (
            <Fold title={t('modpacks:conflicts', { count: c.conflicts.length })} open>
              <p className="text-muted">{t('modpacks:conflictsHelp')}</p>
              {c.conflicts.map((f) => (
                <div key={f} className="flex flex-wrap items-center justify-between gap-2">
                  <code className="min-w-0 break-all">{f}</code>
                  <div role="radiogroup" aria-label={t('modpacks:choiceFor', { file: f })} className="flex gap-3">
                    {[false, true].map((theirs) => (
                      <label key={String(theirs)} className="flex min-h-11 items-center gap-2">
                        <input
                          type="radio"
                          name={`conflict-${f}`}
                          checked={take.includes(f) === theirs}
                          onChange={() => setTake((l) => (theirs ? [...l, f] : l.filter((x) => x !== f)))}
                          className="size-5 accent-[var(--hk-accent)]"
                        />
                        {theirs ? t('modpacks:takeTheirs') : t('modpacks:keepMine')}
                      </label>
                    ))}
                  </div>
                </div>
              ))}
            </Fold>
          )}
          {c.kept.length > 0 && (
            <Fold title={t('modpacks:kept', { count: c.kept.length })}>
              <Names list={c.kept} />
            </Fold>
          )}
          {c.own.length > 0 && (
            <Fold title={t('modpacks:own', { count: c.own.length })} open>
              <p>{t('modpacks:ownHelp')}</p>
              <Names list={c.own} />
            </Fold>
          )}
          {c.needsMib > c.hasMib && c.hasMib > 0 && (
            <Alert tone="warning">
              {t('modpacks:moreMemory', { needs: formatMiB(c.needsMib), has: formatMiB(c.hasMib) })}
            </Alert>
          )}
          {live ? (
            <Alert tone="warning">{t('modpacks:stopFirst')}</Alert>
          ) : (
            <p className="text-muted">{t('modpacks:backupFirst')}</p>
          )}
          {update.error && <Alert tone="critical">{update.error.message}</Alert>}
        </div>
      )}
    </Dialog>
  )
}

function Changes({ title, list }: { title: string; list: ModpackChange[] }) {
  if (list.length === 0) return null
  return (
    <Fold title={title} open={list.length <= 5}>
      <Names
        list={list.map((c) => {
          const versions = [c.from, c.to].filter(Boolean).join(' → ')
          return versions ? `${c.name}: ${versions}` : c.name
        })}
      />
    </Fold>
  )
}

function Names({ list }: { list: string[] }) {
  return (
    <ul className="flex flex-col gap-0.5 text-muted">
      {list.map((n) => (
        <li key={n} className="min-w-0 break-words">
          {n}
        </li>
      ))}
    </ul>
  )
}
