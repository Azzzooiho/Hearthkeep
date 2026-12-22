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
  if (list.isPending || !inst || !template) return <Spinner label="Looking for worlds" />
  if (!worlds) return <Alert tone="info">This game's worlds cannot be managed here.</Alert>
  if (list.error) return <Alert tone="critical">{list.error.message}</Alert>
  const use = (w: World) => save.mutate({ [worlds.setting]: w.folder }, { onSuccess: () => void list.refetch() })
  return (
    <div className="flex flex-col gap-4">
      <Card>
        <CardTitle>Worlds on this server</CardTitle>
        {save.error && <Alert tone="critical">{save.error.message}</Alert>}
        {save.isSuccess && (
          <Alert tone={running ? 'warning' : 'info'}>
            {running ? 'Chosen. Restart the server to play in it.' : 'Chosen. The server uses it from the next start.'}
          </Alert>
        )}
        {list.data.length === 0 ? (
          <p className="text-sm text-muted">
            None yet. The game makes one at the first start, or bring in your own below.
          </p>
        ) : (
          <ul className="mt-2 divide-y divide-border rounded-lg border border-border">
            {list.data.map((w) => (
              <li key={w.folder} className="flex flex-wrap items-center gap-2 px-3 py-2">
                <div className="min-w-0 flex-1 basis-56">
                  <p className="truncate font-medium">
                    {w.folder}
                    {w.active && <span className="ml-2 rounded-full bg-ok/15 px-2 py-0.5 text-xs text-ok">In use</span>}
                  </p>
                  <p className="text-sm text-muted">
                    {w.name !== w.folder && `"${w.name}" · `}
                    {w.version && `Version ${w.version} · `}
                    saved {timeAgo(w.savedAt)}
                  </p>
                </div>
                {settings && !w.active && (
                  <Button variant="secondary" disabled={save.isPending} onClick={() => use(w)}>
                    Use this world
                  </Button>
                )}
                {w.active && running ? (
                  <span className="text-sm text-muted">Stop the server to download it</span>
                ) : (
                  <a
                    href={worldUrl(id, w.folder)}
                    download
                    aria-label={`Download ${w.folder}`}
                    className="inline-flex min-h-11 items-center gap-2 rounded-lg px-3 text-sm font-medium hover:bg-surface-2"
                  >
                    <Download className="size-4" aria-hidden /> Download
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
      setError(ctl.signal.aborted ? 'Upload cancelled.' : (e as Error).message)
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
      <CardTitle>Import a single-player world</CardTitle>
      <p className="text-sm text-muted">
        Play on with a world from your own game. It is added next to the ones above, so nothing is lost.
      </p>
      <details className="my-2 text-sm">
        <summary className="flex min-h-11 cursor-pointer items-center font-medium">Where do I find my world?</summary>
        {bedrock ? (
          <ol className="list-decimal space-y-1 pl-5 text-muted">
            <li>In Minecraft, tap Play, then the pencil next to your world.</li>
            <li>
              Scroll down and choose <b>Export World</b>. You get a file ending in .mcworld. Consoles cannot export.
            </li>
            <li>Drop that file here.</li>
          </ol>
        ) : (
          <ol className="list-decimal space-y-1 pl-5 text-muted">
            <li>In Minecraft, choose Singleplayer, click your world, then Edit, then Open World Folder.</li>
            <li>Close Minecraft, go up one folder, and find the folder with your world's name.</li>
            <li>On Windows, right-click it and choose Compress to ZIP file (or Send to, Compressed folder).</li>
            <li>Drop that ZIP file here.</li>
          </ol>
        )}
      </details>
      {!installed && <Alert tone="info">Install the server first.</Alert>}
      {running && <Alert tone="info">Stop the server first, then come back here.</Alert>}
      {error && <Alert tone="critical">{error}</Alert>}
      {done && <Alert tone="info">{done}</Alert>}
      {ready && (
        <DropZone onFiles={(f) => void send(f)} disabled={!!sending} className="mt-2">
          <div className="flex flex-col items-center gap-3 rounded-xl border-2 border-dashed border-border p-6 text-center">
            {sending ? (
              <>
                <p className="max-w-full truncate text-sm" role="status">
                  {sending.sent < sending.total
                    ? `Uploading ${sending.name}: ${formatBytes(sending.sent)} of ${formatBytes(sending.total)}`
                    : 'Unpacking and checking…'}
                </p>
                <progress className="w-full" max={sending.total || 1} value={sending.sent} aria-label="Upload" />
                {sending.sent < sending.total && (
                  <Button variant="ghost" onClick={() => abort.current?.abort()}>
                    Cancel
                  </Button>
                )}
              </>
            ) : (
              <>
                <p className="text-sm text-muted">Drop your world here ({bedrock ? '.mcworld' : '.zip'}), or</p>
                <Button icon={<Upload className="size-4" />} onClick={() => input.current?.click()}>
                  Choose a file
                </Button>
              </>
            )}
            <input
              ref={input}
              type="file"
              hidden
              aria-label="World file"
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
                  setDone(`Imported as "${r.folder}". Start the server to play in it.`)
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
      title={worlds.length > 1 ? 'Which world?' : 'Import this world?'}
      footer={
        <>
          <Button variant="ghost" onClick={onClose} disabled={busy}>
            Cancel
          </Button>
          <Button onClick={() => onImport(w)} loading={busy} disabled={w.newer && !sure}>
            Import and use it
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-3">
        {error && <Alert tone="critical">{error}</Alert>}
        <fieldset className="flex flex-col gap-2">
          <legend className="sr-only">World</legend>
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
                  {x.version ? `Last played in version ${x.version}` : 'Version unknown'}
                </span>
              </span>
            </label>
          ))}
        </fieldset>
        {w.newer ? (
          <>
            <Alert tone="warning" title="This world is newer than the server">
              It was last played in {w.version}, but the server runs {serverVersion}. Older versions can damage newer
              worlds. Better: cancel, change the server's version in Settings, then import again.
            </Alert>
            <label className="flex min-h-11 items-center gap-3 text-sm">
              <input
                type="checkbox"
                checked={sure}
                onChange={(e) => setSure(e.target.checked)}
                className="size-5 accent-[var(--hk-accent)]"
              />
              Import it anyway. I kept my own copy.
            </label>
          </>
        ) : (
          <p className="text-sm text-muted">
            {serverVersion && w.version && w.version !== serverVersion
              ? `The server (${serverVersion}) brings it up to its version at the first start. That can take a few minutes, and older versions cannot open it afterwards.`
              : 'The server uses it from the next start. Its current world stays.'}
          </p>
        )}
      </div>
    </Dialog>
  )
}
