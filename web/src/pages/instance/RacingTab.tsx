// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Link, useParams } from '@tanstack/react-router'
import { Copy, Plus, Trash2, Upload } from 'lucide-react'
import { useRef, useState } from 'react'
import {
  contentQuery,
  entryListQuery,
  useInstallContent,
  useSaveEntryList,
  useInstanceTemplate,
  type Entry,
} from '../../api/games'
import { instanceQuery } from '../../api/instances'
import { SelectField } from '../../components/forms'
import { Alert, Button, Card, CardTitle, Field, Spinner } from '../../components/ui'
import { formatBytes } from '../../lib/format'
import { can } from '../../lib/permissions'

/** Assetto Corsa: cars and tracks on the server, and the grid of cars. */
export function RacingTab() {
  const { id } = useParams({ from: '/app/instances/$id' })
  const { data: inst } = useQuery(instanceQuery(id))
  const template = useInstanceTemplate(inst)
  return (
    <div className="flex flex-col gap-4">
      {template?.features.content && <ContentCard id={id} editable={can(inst, 'files.write')} />}
      {template?.features.entryList && (
        <GridCard id={id} editable={can(inst, 'settings')} running={inst?.state === 'running'} />
      )}
    </div>
  )
}

function ContentCard({ id, editable }: { id: string; editable: boolean }) {
  const content = useQuery(contentQuery(id))
  const install = useInstallContent(id)
  const fileRef = useRef<HTMLInputElement>(null)
  const [progress, setProgress] = useState<{
    sent: number
    total: number
  } | null>(null)
  const [added, setAdded] = useState<{
    cars: string[]
    tracks: string[]
  } | null>(null)
  const onFile = (file: File | undefined) => {
    if (!file) return
    setAdded(null)
    setProgress({ sent: 0, total: file.size })
    install.mutate(
      { file, onProgress: (sent) => setProgress({ sent, total: file.size }) },
      { onSuccess: (r) => setAdded(r), onSettled: () => setProgress(null) },
    )
  }
  return (
    <Card>
      <CardTitle
        action={
          editable && (
            <>
              <input
                ref={fileRef}
                type="file"
                accept=".zip,.tar,.tar.gz,.tgz"
                className="hidden"
                onChange={(e) => {
                  onFile(e.target.files?.[0])
                  e.target.value = ''
                }}
              />
              <Button
                icon={<Upload className="size-4" />}
                loading={install.isPending}
                onClick={() => fileRef.current?.click()}
              >
                Add cars or tracks
              </Button>
            </>
          )
        }
      >
        Cars and tracks
      </CardTitle>
      <p className="mb-3 text-sm text-muted">
        Upload a .zip with car or track folders, for example copied from your game's content/cars and content/tracks
        folders. The server needs every car on the grid and the track; players need the same ones in their game.
      </p>
      {progress && (
        <p className="mb-3 text-sm text-muted" role="status">
          Uploading… {formatBytes(progress.sent)} of {formatBytes(progress.total)}
        </p>
      )}
      {install.error && (
        <div className="mb-3">
          <Alert tone="critical" title="Nothing was added">
            {install.error.message}
          </Alert>
        </div>
      )}
      {added && (
        <div className="mb-3">
          <Alert tone="info" title="Added">
            {[...added.cars.map((c) => `car ${c}`), ...added.tracks.map((t) => `track ${t}`)].join(', ')}.
          </Alert>
        </div>
      )}
      {content.isPending ? (
        <Spinner label="Loading cars and tracks" />
      ) : content.error ? (
        <Alert tone="critical">{content.error.message}</Alert>
      ) : (
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <div>
            <h3 className="mb-2 text-sm font-semibold">Cars ({content.data.cars.length})</h3>
            {content.data.cars.length === 0 ? (
              <p className="text-sm text-muted">None yet.</p>
            ) : (
              <ul className="flex flex-col gap-1 text-sm">
                {content.data.cars.map((c) => (
                  <li key={c.id}>
                    <span className="font-medium">{c.name || c.id}</span>
                    <span className="text-muted">
                      {' '}
                      · {c.id} · {c.skins.length} {c.skins.length === 1 ? 'skin' : 'skins'}
                    </span>
                  </li>
                ))}
              </ul>
            )}
          </div>
          <div>
            <h3 className="mb-2 text-sm font-semibold">Tracks ({content.data.tracks.length})</h3>
            {content.data.tracks.length === 0 ? (
              <p className="text-sm text-muted">None yet.</p>
            ) : (
              <ul className="flex flex-col gap-1 text-sm">
                {content.data.tracks.map((t) => (
                  <li key={t.id}>
                    <span className="font-medium">{t.name || t.id}</span>
                    <span className="text-muted">
                      {' '}
                      · {t.id}
                      {t.layouts.some((l) => l) && ` · layouts: ${t.layouts.map((l) => l || '(main)').join(', ')}`}
                    </span>
                  </li>
                ))}
              </ul>
            )}
            <p className="mt-2 text-sm text-muted">
              Choose the track in{' '}
              <Link to="/instances/$id/settings" params={{ id }} className="text-accent underline">
                Settings
              </Link>
              .
            </p>
          </div>
        </div>
      )}
    </Card>
  )
}

const blank: Entry = {
  model: '',
  skin: '',
  driverName: '',
  team: '',
  guid: '',
  ballast: 0,
  restrictor: 0,
  spectatorMode: false,
}

function GridCard({ id, editable, running }: { id: string; editable: boolean; running: boolean }) {
  const list = useQuery(entryListQuery(id))
  if (list.isPending) return <Spinner label="Loading the grid" />
  if (list.error) return <Alert tone="critical">{list.error.message}</Alert>
  // A new list from the server starts a fresh draft.
  return <GridEditor key={JSON.stringify(list.data)} id={id} saved={list.data} editable={editable} running={running} />
}

function GridEditor({
  id,
  saved,
  editable,
  running,
}: {
  id: string
  saved: Entry[]
  editable: boolean
  running: boolean
}) {
  const content = useQuery(contentQuery(id))
  const save = useSaveEntryList(id)
  const [draft, setDraft] = useState<Entry[]>(saved)
  const dirty = JSON.stringify(draft) !== JSON.stringify(saved)
  const cars = content.data?.cars ?? []
  const set = (i: number, patch: Partial<Entry>) => setDraft(draft.map((e, j) => (j === i ? { ...e, ...patch } : e)))
  return (
    <Card>
      <CardTitle>
        Grid ({draft.length} {draft.length === 1 ? 'car' : 'cars'})
      </CardTitle>
      <p className="mb-3 text-sm text-muted">
        Each slot is one car players can pick; the number of slots is the player limit. Saving also updates the server's
        car list. {running && 'Restart the server to use the new grid.'}
      </p>
      <ol className="flex flex-col gap-3">
        {draft.map((e, i) => {
          const car = cars.find((c) => c.id === e.model)
          const modelOptions = [
            ...(car || !e.model ? [] : [{ value: e.model, label: `${e.model} (not uploaded)` }]),
            ...(e.model ? [] : [{ value: '', label: 'Choose a car' }]),
            ...cars.map((c) => ({
              value: c.id,
              label: c.name ? `${c.name} (${c.id})` : c.id,
            })),
          ]
          const skinOptions = [
            { value: '', label: 'Any skin' },
            ...(car?.skins ?? []).map((s) => ({ value: s, label: s })),
          ]
          if (e.skin && !car?.skins.includes(e.skin)) skinOptions.push({ value: e.skin, label: e.skin })
          return (
            <li key={i} className="rounded-lg border border-border p-3">
              <div className="mb-2 flex items-center justify-between">
                <span className="text-sm font-semibold">Slot {i + 1}</span>
                {editable && (
                  <div className="flex gap-1">
                    <Button
                      variant="ghost"
                      aria-label={`Copy slot ${i + 1}`}
                      icon={<Copy className="size-4" />}
                      onClick={() =>
                        setDraft([...draft.slice(0, i + 1), { ...e, guid: '', driverName: '' }, ...draft.slice(i + 1)])
                      }
                    />
                    <Button
                      variant="ghost"
                      aria-label={`Remove slot ${i + 1}`}
                      icon={<Trash2 className="size-4" />}
                      disabled={draft.length === 1}
                      onClick={() => setDraft(draft.filter((_, j) => j !== i))}
                    />
                  </div>
                )}
              </div>
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <SelectField
                  label="Car"
                  options={modelOptions}
                  value={e.model}
                  disabled={!editable}
                  onChange={(ev) => set(i, { model: ev.target.value, skin: '' })}
                />
                <SelectField
                  label="Skin"
                  options={skinOptions}
                  value={e.skin ?? ''}
                  disabled={!editable}
                  onChange={(ev) => set(i, { skin: ev.target.value })}
                />
                <Field
                  label="Driver name"
                  value={e.driverName ?? ''}
                  disabled={!editable}
                  maxLength={100}
                  onChange={(ev) => set(i, { driverName: ev.target.value })}
                />
                <Field
                  label="Reserved for Steam ID"
                  hint="Empty: anyone can take this car"
                  value={e.guid ?? ''}
                  inputMode="numeric"
                  disabled={!editable}
                  onChange={(ev) => set(i, { guid: ev.target.value.replace(/[^0-9;]/g, '') })}
                />
                <Field
                  label="Ballast (kg)"
                  type="number"
                  min={0}
                  max={1000}
                  value={e.ballast ?? 0}
                  disabled={!editable}
                  onChange={(ev) => set(i, { ballast: Number(ev.target.value) || 0 })}
                />
                <Field
                  label="Restrictor (%)"
                  type="number"
                  min={0}
                  max={100}
                  value={e.restrictor ?? 0}
                  disabled={!editable}
                  onChange={(ev) => set(i, { restrictor: Number(ev.target.value) || 0 })}
                />
              </div>
            </li>
          )
        })}
      </ol>
      {save.error && (
        <div className="mt-3">
          <Alert tone="critical">{save.error.message}</Alert>
        </div>
      )}
      {editable && (
        <div className="mt-4 flex flex-wrap gap-2">
          <Button
            variant="secondary"
            icon={<Plus className="size-4" />}
            onClick={() => setDraft([...draft, { ...blank, model: draft.at(-1)?.model ?? cars[0]?.id ?? '' }])}
          >
            Add a slot
          </Button>
          <Button
            disabled={!dirty || draft.some((e) => !e.model)}
            loading={save.isPending}
            onClick={() => save.mutate(draft)}
          >
            Save grid
          </Button>
          {dirty && (
            <Button variant="ghost" onClick={() => setDraft(saved)}>
              Undo changes
            </Button>
          )}
        </div>
      )}
    </Card>
  )
}
