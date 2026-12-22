// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { useParams } from '@tanstack/react-router'
import { Download, Upload } from 'lucide-react'
import { useRef, useState } from 'react'
import { uploadWorld, useWorldOps, worldsQuery, worldUrl, type World } from '../../api/content'
import { useInstanceTemplate } from '../../api/games'
import { instanceQuery, useSaveSettings } from '../../api/instances'
import { Dialog } from '../../components/Dialog'
import { DropZone } from '../../components/DropZone'
import { Alert, Button, Card, CardTitle, Spinner } from '../../components/ui'
import { formatBytes, timeAgo } from '../../lib/format'
import { can } from '../../lib/permissions'
import { Trans } from '../../components/Trans'
import { t } from '../../lib/i18n'

/** The server's worlds: use another one, download one, bring one in. */
export function WorldsTab() {
  const { id } = useParams({ from: '/app/instances/$id' })
  const { data: inst } = useQuery(instanceQuery(id))
  const template = useInstanceTemplate(inst)
  const list = useQuery(worldsQuery(id))
  const save = useSaveSettings(id)
  const running = ['running', 'starting', 'stopping'].includes(inst?.state ?? '')
  const settings = can(inst, 'settings')
  const worlds = template?.worlds
  if (list.isPending || !inst || !template) return <Spinner label={t('worlds:lookingForWorlds')} />
  if (!worlds) return <Alert tone="info">{t('worlds:thisGamesWorldsCannotBe')}</Alert>
  if (list.error) return <Alert tone="critical">{list.error.message}</Alert>
  const use = (w: World) => save.mutate({ [worlds.setting]: w.folder }, { onSuccess: () => void list.refetch() })
  return (
    <div className="flex flex-col gap-4">
      <Card>
        <CardTitle>{t('worlds:worldsOnThisServer')}</CardTitle>
        {save.error && <Alert tone="critical">{save.error.message}</Alert>}
        {save.isSuccess && (
          <Alert tone={running ? 'warning' : 'info'}>
            {running ? t('worlds:chosenRestartTheServerTo') : t('worlds:chosenTheServerUsesIt')}
          </Alert>
        )}
        {list.data.length === 0 ? (
          <p className="text-sm text-muted">{t('worlds:noneYetTheGameMakes')}</p>
        ) : (
          <ul className="mt-2 divide-y divide-border rounded-lg border border-border">
            {list.data.map((w) => (
              <li key={w.folder} className="flex flex-wrap items-center gap-2 px-3 py-2">
                <div className="min-w-0 flex-1 basis-56">
                  <p className="truncate font-medium">
                    {w.folder}
                    {w.active && (
                      <span className="ml-2 rounded-full bg-ok/15 px-2 py-0.5 text-xs text-ok">
                        {t('worlds:inUse')}
                      </span>
                    )}
                  </p>
                  <p className="text-sm text-muted">
                    {t('worlds:saved', {
                      value: w.name !== w.folder && `"${w.name}" · `,
                      version: w.version && t('worlds:version', { version: w.version }) + ' ',
                      savedAt: timeAgo(w.savedAt),
                    })}
                  </p>
                </div>
                {settings && !w.active && (
                  <Button variant="secondary" disabled={save.isPending} onClick={() => use(w)}>
                    {t('worlds:useThisWorld')}
                  </Button>
                )}
                {w.active && running ? (
                  <span className="text-sm text-muted">{t('worlds:stopTheServerToDownload')}</span>
                ) : (
                  <a
                    href={worldUrl(id, w.folder)}
                    download
                    aria-label={t('worlds:download2', { folder: w.folder })}
                    className="inline-flex min-h-11 items-center gap-2 rounded-lg px-3 text-sm font-medium hover:bg-surface-2"
                  >
                    <Download className="size-4" aria-hidden /> {t('worlds:download')}
                  </a>
                )}
              </li>
            ))}
          </ul>
        )}
      </Card>
      {can(inst, 'files.write') && settings && (
        <ImportCard
          id={id}
          bedrock={worlds.edition === 'bedrock'}
          running={running}
          installed={!!inst.installedAt}
          serverVersion={inst.installed.version}
        />
      )}
    </div>
  )
}

function ImportCard({
  id,
  bedrock,
  running,
  installed,
  serverVersion,
}: {
  id: string
  bedrock: boolean
  running: boolean
  installed: boolean
  serverVersion?: string
}) {
  const input = useRef<HTMLInputElement>(null)
  const abort = useRef<AbortController | null>(null)
  const ops = useWorldOps(id)
  const [sending, setSending] = useState<{ name: string; sent: number; total: number } | null>(null)
  const [error, setError] = useState('')
  const [found, setFound] = useState<World[] | null>(null)
  const [done, setDone] = useState('')

  const send = async (files: FileList | null) => {
    const f = files?.[0]
    if (!f) return
    setError('')
    setDone('')
    const ctl = new AbortController()
    abort.current = ctl
    try {
      setSending({ name: f.name, sent: 0, total: f.size })
      await uploadWorld(id, f, (sent) => setSending({ name: f.name, sent, total: f.size }), ctl.signal)
      setFound(await ops.check.mutateAsync(f.name))
    } catch (e) {
      setError(ctl.signal.aborted ? t('worlds:uploadCancelled') : (e as Error).message)
    } finally {
      setSending(null)
      if (input.current) input.current.value = ''
    }
  }
  const close = () => {
    setFound(null)
    ops.add.reset()
    ops.discard.mutate()
  }
  const ready = installed && !running
  return (
    <Card>
      <CardTitle>{t('worlds:importASinglePlayerWorld')}</CardTitle>
      <p className="text-sm text-muted">{t('worlds:playOnWithAWorld')}</p>
      <details className="my-2 text-sm">
        <summary className="flex min-h-11 cursor-pointer items-center font-medium">
          {t('worlds:whereDoIFindMy')}
        </summary>
        {bedrock ? (
          <ol className="list-decimal space-y-1 pl-5 text-muted">
            <li>{t('worlds:inMinecraftTapPlayThen')}</li>
            <li>
              <Trans i18nKey="worlds:scrollDownAndChooseExport" components={{ 1: <b /> }} />
            </li>
            <li>{t('worlds:dropThatFileHere')}</li>
          </ol>
        ) : (
          <ol className="list-decimal space-y-1 pl-5 text-muted">
            <li>{t('worlds:inMinecraftChooseSingleplayerClick')}</li>
            <li>{t('worlds:closeMinecraftGoUpOne')}</li>
            <li>{t('worlds:onWindowsRightClickIt')}</li>
            <li>{t('worlds:dropThatZipFileHere')}</li>
          </ol>
        )}
      </details>
      {!installed && <Alert tone="info">{t('worlds:installTheServerFirst')}</Alert>}
      {running && <Alert tone="info">{t('worlds:stopTheServerFirstThen')}</Alert>}
      {error && <Alert tone="critical">{error}</Alert>}
      {done && <Alert tone="info">{done}</Alert>}
      {ready && (
        <DropZone onFiles={(f) => void send(f)} disabled={!!sending} className="mt-2">
          <div className="flex flex-col items-center gap-3 rounded-xl border-2 border-dashed border-border p-6 text-center">
            {sending ? (
              <>
                <p className="max-w-full truncate text-sm" role="status">
                  {sending.sent < sending.total
                    ? t('worlds:uploadingOf', {
                        name: sending.name,
                        sent: formatBytes(sending.sent),
                        total: formatBytes(sending.total),
                      })
                    : t('worlds:unpackingAndChecking')}
                </p>
                <progress
                  className="w-full"
                  max={sending.total || 1}
                  value={sending.sent}
                  aria-label={t('worlds:upload')}
                />
                {sending.sent < sending.total && (
                  <Button variant="ghost" onClick={() => abort.current?.abort()}>
                    {t('worlds:cancel')}
                  </Button>
                )}
              </>
            ) : (
              <>
                <p className="text-sm text-muted">
                  {t('worlds:dropYourWorldHereOr', { value: bedrock ? '.mcworld' : '.zip' })}
                </p>
                <Button icon={<Upload className="size-4" />} onClick={() => input.current?.click()}>
                  {t('worlds:chooseAFile')}
                </Button>
              </>
            )}
            <input
              ref={input}
              type="file"
              hidden
              aria-label={t('worlds:worldFile')}
              accept=".zip,.mcworld,.tar,.gz,.tgz"
              onChange={(e) => void send(e.target.files)}
            />
          </div>
        </DropZone>
      )}
      {found && (
        <ImportDialog
          worlds={found}
          serverVersion={serverVersion}
          busy={ops.add.isPending}
          error={ops.add.error?.message}
          onClose={close}
          onImport={(w) =>
            ops.add.mutate(
              { folder: w.folder, acceptNewer: w.newer },
              {
                onSuccess: (r) => {
                  setFound(null)
                  setDone(t('worlds:importedAsStartTheServer', { folder: r.folder }))
                },
              },
            )
          }
        />
      )}
    </Card>
  )
}

function ImportDialog({
  worlds,
  serverVersion,
  busy,
  error,
  onClose,
  onImport,
}: {
  worlds: World[]
  serverVersion?: string
  busy: boolean
  error?: string
  onClose: () => void
  onImport: (w: World) => void
}) {
  const [picked, setPicked] = useState(0)
  const [sure, setSure] = useState(false)
  const w = worlds[picked]!
  return (
    <Dialog
      open
      onClose={busy ? () => {} : onClose}
      title={worlds.length > 1 ? t('worlds:whichWorld') : t('worlds:importThisWorld')}
      footer={
        <>
          <Button variant="ghost" onClick={onClose} disabled={busy}>
            {t('worlds:cancel')}
          </Button>
          <Button onClick={() => onImport(w)} loading={busy} disabled={w.newer && !sure}>
            {t('worlds:importAndUseIt')}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-3">
        {error && <Alert tone="critical">{error}</Alert>}
        <fieldset className="flex flex-col gap-2">
          <legend className="sr-only">{t('worlds:world')}</legend>
          {worlds.map((x, i) => (
            <label
              key={x.folder}
              className="flex min-h-11 cursor-pointer items-center gap-3 rounded-lg border border-border px-3 py-2"
            >
              {worlds.length > 1 && (
                <input
                  type="radio"
                  name="world"
                  checked={i === picked}
                  onChange={() => {
                    setPicked(i)
                    setSure(false)
                  }}
                  className="size-4 accent-[var(--hk-accent)]"
                />
              )}
              <span className="min-w-0">
                <span className="block truncate font-medium">{x.name}</span>
                <span className="block text-sm text-muted">
                  {x.version ? t('worlds:lastPlayedInVersion', { version: x.version }) : t('worlds:versionUnknown')}
                </span>
              </span>
            </label>
          ))}
        </fieldset>
        {w.newer ? (
          <>
            <Alert tone="warning" title={t('worlds:thisWorldIsNewerThan')}>
              {t('worlds:itWasLastPlayedIn', { version: w.version, serverVersion })}
            </Alert>
            <label className="flex min-h-11 items-center gap-3 text-sm">
              <input
                type="checkbox"
                checked={sure}
                onChange={(e) => setSure(e.target.checked)}
                className="size-5 accent-[var(--hk-accent)]"
              />
              {t('worlds:importItAnywayIKept')}
            </label>
          </>
        ) : (
          <p className="text-sm text-muted">
            {serverVersion && w.version && w.version !== serverVersion
              ? t('worlds:theServerBringsItUp', { serverVersion })
              : t('worlds:theServerUsesItFrom')}
          </p>
        )}
      </div>
    </Dialog>
  )
}
