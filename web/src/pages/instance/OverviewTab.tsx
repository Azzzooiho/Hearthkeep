// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate, useParams, useRouteContext } from '@tanstack/react-router'
import { Copy, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { instanceQuery, networkQuery, useCloneInstance, useDeleteInstance, usePatchInstance } from '../../api/instances'
import { useInstanceTemplate } from '../../api/games'
import { ConfirmDialog, Dialog } from '../../components/Dialog'
import { JoinAddresses } from '../../components/JoinAddresses'
import { Toggle } from '../../components/forms'
import { Alert, Button, Card, CardTitle, Field, Meter } from '../../components/ui'
import { can, canPanel } from '../../lib/permissions'
import { formatBytes } from '../../lib/format'
import { formatDuration } from '../../lib/instances'
import { useNow } from '../../lib/useNow'

export function OverviewTab() {
  const { id } = useParams({ from: '/app/instances/$id' })
  const { data: inst } = useQuery(instanceQuery(id))
  const net = useQuery(networkQuery(id))
  const now = useNow()
  if (!inst) return null
  const running = inst.state === 'running'
  const memLimit = inst.usage?.memoryLimitBytes ?? 0
  return (
    <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
      <Card>
        <CardTitle>Status</CardTitle>
        <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 text-sm">
          <dt className="text-muted">Players</dt>
          <dd className="tabular-nums">
            {running && inst.players ? `${inst.players.online} of ${inst.players.max}` : '–'}
            {running && inst.players && inst.players.names.length > 0 && (
              <span className="block text-muted">{inst.players.names.join(', ')}</span>
            )}
          </dd>
          <dt className="text-muted">Uptime</dt>
          <dd>{running && inst.startedAt ? formatDuration(now - Date.parse(inst.startedAt)) : '–'}</dd>
          {inst.state !== 'running' && inst.exitCode != null && (
            <>
              <dt className="text-muted">Last exit</dt>
              <dd>
                code {inst.exitCode}
                {inst.oomKilled && <span className="text-danger"> · out of memory</span>}
              </dd>
            </>
          )}
          <dt className="text-muted">Installed</dt>
          <dd>
            {inst.installedAt
              ? `${Object.entries(inst.installed ?? {})
                  .filter(([k]) => ['flavor', 'version', 'loader', 'java'].includes(k))
                  .map(([k, v]) => (k === 'java' ? `Java ${v}` : v))
                  .join(' · ')} on ${new Date(inst.installedAt).toLocaleDateString()}`
              : 'Not yet'}
          </dd>
        </dl>
        {inst.oomKilled && inst.state !== 'running' && (
          <div className="mt-3">
            <Alert tone="warning">
              The server ran out of memory and was stopped. Raise its memory in Settings or reduce what it loads.
            </Alert>
          </div>
        )}
      </Card>

      {net.data && net.data.addresses.length > 0 && (
        <Card>
          <CardTitle
            action={
              <Link
                to="/instances/$id/join"
                params={{ id }}
                className="inline-flex min-h-11 items-center text-sm font-medium text-accent underline"
              >
                Steps for friends
              </Link>
            }
          >
            How to join
          </CardTitle>
          <JoinAddresses net={net.data} />
        </Card>
      )}

      <Card>
        <CardTitle>Resources</CardTitle>
        {running && inst.usage ? (
          <div className="flex flex-col gap-4">
            <Meter
              label="Memory"
              value={memLimit ? (inst.usage.memoryBytes / memLimit) * 100 : 0}
              detail={`${formatBytes(inst.usage.memoryBytes)}${memLimit ? ` / ${formatBytes(memLimit)}` : ''}`}
            />
            <Meter
              label="CPU"
              value={Math.min(100, inst.usage.cpuPercent)}
              detail={`${inst.usage.cpuPercent.toFixed(0)}% of one core`}
            />
          </div>
        ) : (
          <p className="text-sm text-muted">Shown while the server is running.</p>
        )}
      </Card>

      <UploadCard />
      <ManageCard />
    </div>
  )
}

// UploadCard explains which program files the user must upload themselves,
// for templates the panel cannot download (for example the official
// Assetto Corsa server).
function UploadCard() {
  const { id } = useParams({ from: '/app/instances/$id' })
  const { data: inst } = useQuery(instanceQuery(id))
  const tpl = useInstanceTemplate(inst)
  const upload = tpl?.upload
  if (!inst || !upload) return null
  return (
    <Card>
      <CardTitle>Server files to upload</CardTitle>
      <p className="text-sm whitespace-pre-line">{upload.instructions}</p>
      {upload.requires && upload.requires.length > 0 && (
        <p className="mt-3 text-sm">
          The server can't start until these are there: <span className="font-mono">{upload.requires.join(', ')}</span>
        </p>
      )}
      {can(inst, 'files.write') && (
        <Link to="/instances/$id/files" params={{ id }} className="mt-3 inline-block text-sm text-accent underline">
          Open the file manager
        </Link>
      )}
    </Card>
  )
}

function ManageCard() {
  const { id } = useParams({ from: '/app/instances/$id' })
  const { data: inst } = useQuery(instanceQuery(id))
  const navigate = useNavigate()
  const patch = usePatchInstance(id)
  const del = useDeleteInstance(id)
  const clone = useCloneInstance(id)
  const [renaming, setRenaming] = useState(false)
  const [name, setName] = useState('')
  const [cloning, setCloning] = useState(false)
  const [cloneName, setCloneName] = useState('')
  const [deleting, setDeleting] = useState(false)
  const [confirmText, setConfirmText] = useState('')
  const { session } = useRouteContext({ from: '/app' })
  if (!inst || !can(inst, 'instance.manage')) return null
  const live = inst.state === 'running' || inst.state === 'starting' || inst.state === 'stopping' || !!inst.busy
  const mayClone = canPanel(session, 'instances.create')
  return (
    <Card className="lg:col-span-2">
      <CardTitle>Manage</CardTitle>
      <div className="flex flex-col gap-4">
        <Toggle
          label="Start with the panel"
          hint="Start this server when the panel or the machine starts."
          checked={inst.autostart}
          onChange={(v) => patch.mutate({ autostart: v })}
          disabled={patch.isPending}
        />
        <Toggle
          label="Restart after a crash"
          hint="Waits 10 seconds, then longer after each crash in a row. After 3 crashes in 10 minutes it stops trying."
          checked={inst.restartOnCrash}
          onChange={(v) => patch.mutate({ restartOnCrash: v })}
          disabled={patch.isPending}
        />
        {patch.error && !renaming && <Alert tone="critical">{patch.error.message}</Alert>}
        <div className="flex flex-wrap gap-2">
          <Button
            variant="secondary"
            onClick={() => {
              setName(inst.name)
              patch.reset()
              setRenaming(true)
            }}
          >
            Rename
          </Button>
          {mayClone && (
            <Button
              variant="secondary"
              icon={<Copy className="size-4" />}
              disabled={live}
              onClick={() => {
                setCloneName(`${inst.name} (copy)`.slice(0, 64))
                clone.reset()
                setCloning(true)
              }}
            >
              Clone
            </Button>
          )}
          <Button
            variant="danger"
            icon={<Trash2 className="size-4" />}
            disabled={live}
            onClick={() => {
              setConfirmText('')
              del.reset()
              setDeleting(true)
            }}
          >
            Delete
          </Button>
        </div>
        {live && <p className="text-sm text-muted">Stop the server to clone or delete it.</p>}
      </div>

      <Dialog
        open={renaming}
        onClose={() => setRenaming(false)}
        title="Rename server"
        footer={
          <>
            <Button variant="secondary" onClick={() => setRenaming(false)}>
              Cancel
            </Button>
            <Button
              loading={patch.isPending}
              disabled={!name.trim()}
              onClick={() => patch.mutate({ name: name.trim() }, { onSuccess: () => setRenaming(false) })}
            >
              Save
            </Button>
          </>
        }
      >
        <div className="flex flex-col gap-3">
          <Field label="Name" value={name} maxLength={64} onChange={(e) => setName(e.target.value)} />
          {patch.error && <Alert tone="critical">{patch.error.message}</Alert>}
        </div>
      </Dialog>

      <Dialog
        open={cloning}
        onClose={() => setCloning(false)}
        title="Clone server"
        footer={
          <>
            <Button variant="secondary" onClick={() => setCloning(false)}>
              Cancel
            </Button>
            <Button
              loading={clone.isPending}
              disabled={!cloneName.trim()}
              onClick={() =>
                clone.mutate(cloneName.trim(), {
                  onSuccess: (c) => {
                    setCloning(false)
                    void navigate({ to: '/instances/$id', params: { id: c.id } })
                  },
                })
              }
            >
              Clone
            </Button>
          </>
        }
      >
        <div className="flex flex-col gap-3 text-sm">
          <p>The copy gets all files, worlds and settings, and its own ports. It is not started.</p>
          <Field
            label="Name of the copy"
            value={cloneName}
            maxLength={64}
            onChange={(e) => setCloneName(e.target.value)}
          />
          {clone.error && <Alert tone="critical">{clone.error.message}</Alert>}
        </div>
      </Dialog>

      <ConfirmDialog
        open={deleting}
        onClose={() => setDeleting(false)}
        onConfirm={() => {
          if (confirmText !== inst.name) return
          del.mutate(undefined, { onSuccess: () => void navigate({ to: '/instances' }) })
        }}
        title="Delete server?"
        confirmLabel="Delete forever"
        danger
        pending={del.isPending}
        error={del.error?.message}
      >
        <p>
          This deletes <strong>{inst.name}</strong> with all its files, worlds and backups. It cannot be undone. To keep
          a backup, download it first.
        </p>
        <Field
          label={`Type the server's name to confirm`}
          value={confirmText}
          onChange={(e) => setConfirmText(e.target.value)}
          placeholder={inst.name}
          autoComplete="off"
        />
      </ConfirmDialog>
    </Card>
  )
}
