// SPDX-License-Identifier: AGPL-3.0-or-later
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { Crown, DoorOpen, EyeOff, Flag, Flame, Hourglass, ImagePlus, Pencil, Plus, Sprout, Star } from 'lucide-react'
import { useCallback, useEffect, useId, useMemo, useState } from 'react'
import { instancesQuery } from '../api/instances'
import { memoriesQuery, photoUrl, useMemories, type Memory } from '../api/seasons'
import { t } from '../lib/i18n'
import { dateField, dayOf, memoryTitle, monthOf } from '../lib/memories'
import { can } from '../lib/permissions'
import { ConfirmDialog, Dialog } from './Dialog'
import { SelectField, Toggle } from './forms'
import { Alert, Button, Card, Field, Spinner } from './ui'

const icons = { own: Star, first: Flame, played: Hourglass, joined: DoorOpen, race: Flag, title: Crown, season: Sprout }

/** The timeline of one server, or of all that the user can see. */
export function Timeline({ instance, season }: { instance?: string; season?: number }) {
  const memories = useInfiniteQuery(memoriesQuery(instance, season))
  const { data: servers } = useQuery(instancesQuery)
  const [open, setOpen] = useState<Memory | 'new' | null>(null)
  const close = useCallback(() => setOpen(null), [])
  const mine = (servers ?? []).filter((s) => can(s, 'memories') && (!instance || s.id === instance))
  if (memories.isPending) return <Spinner label={t('memories:loading')} />
  if (memories.error) return <Alert tone="critical">{memories.error.message}</Alert>
  const list = memories.data.pages.flatMap((p) => p.memories ?? [])
  const months: { name: string; list: Memory[] }[] = []
  for (const m of list) {
    const name = monthOf(m.at)
    if (months.at(-1)?.name !== name) months.push({ name, list: [] })
    months.at(-1)!.list.push(m)
  }
  return (
    <div className="flex flex-col gap-6">
      {mine.length > 0 && (
        <Button className="w-fit" icon={<Plus className="size-4" />} onClick={() => setOpen('new')}>
          {t('memories:add')}
        </Button>
      )}
      {!list.length && (
        <Card>
          <p className="font-medium">{t('memories:nothingYet')}</p>
          <p className="text-sm text-muted">{t('memories:howTheyCome')}</p>
        </Card>
      )}
      {months.map((month) => (
        <section key={month.name} className="flex flex-col gap-3">
          <h2 className="text-lg first-letter:uppercase">{month.name}</h2>
          <ol className="grid items-start gap-4 sm:grid-cols-2 xl:grid-cols-3">
            {month.list.map((m) => (
              <li key={m.id}>
                <MemoryCard memory={m} showServer={!instance} onEdit={() => setOpen(m)} />
              </li>
            ))}
          </ol>
        </section>
      ))}
      {memories.hasNextPage && (
        <Button
          variant="secondary"
          className="self-center"
          loading={memories.isFetchingNextPage}
          onClick={() => void memories.fetchNextPage()}
        >
          {t('memories:older')}
        </Button>
      )}
      {open && (
        <MemoryDialog
          key={open === 'new' ? 0 : open.id}
          memory={open === 'new' ? undefined : open}
          servers={mine}
          onClose={close}
        />
      )}
    </div>
  )
}

export function MemoryCard({
  memory: m,
  showServer,
  onEdit,
}: {
  memory: Memory
  showServer?: boolean
  onEdit?: () => void
}) {
  const Icon = icons[m.kind]
  const title = memoryTitle(m)
  const race = m.kind === 'race' && typeof m.data.race === 'number' ? m.data.race : 0
  return (
    <article className="overflow-hidden rounded-xl border border-border bg-surface">
      {m.photo && (
        <a href={photoUrl(m)} target="_blank" rel="noreferrer">
          <img
            src={photoUrl(m)}
            alt={t('memories:photoOf', { title })}
            loading="lazy"
            className="aspect-[4/3] w-full bg-surface-2 object-cover"
          />
        </a>
      )}
      <div className="flex gap-3 p-4">
        <span className="flex size-9 shrink-0 items-center justify-center rounded-full bg-accent/15 text-accent">
          <Icon className="size-4" aria-hidden />
        </span>
        <div className="min-w-0 flex-1">
          <h3 className="font-semibold break-words">{title}</h3>
          {m.text && <p className="mt-1 text-sm break-words whitespace-pre-line">{m.text}</p>}
          <p className="mt-1 text-sm text-muted">
            {[dayOf(m.at), showServer && m.instance, m.author && t('memories:by', { author: m.author })]
              .filter(Boolean)
              .join(' · ')}
          </p>
          {m.hidden && (
            <p className="mt-1 flex items-center gap-1.5 text-sm text-muted">
              <EyeOff className="size-4" aria-hidden /> {t('memories:hidden')}
            </p>
          )}
          {race > 0 && (
            <Link
              to="/instances/$id/results/$race"
              params={{ id: m.instanceId, race: String(race) }}
              className="inline-flex min-h-11 items-center text-sm font-medium text-accent underline"
            >
              {t('memories:theResult')}
            </Link>
          )}
        </div>
        {m.canEdit && onEdit && (
          <Button
            variant="ghost"
            className="-mt-2 -mr-2 px-3"
            aria-label={t('memories:change', { title })}
            onClick={onEdit}
          >
            <Pencil className="size-4" />
          </Button>
        )}
      </div>
    </article>
  )
}

function MemoryDialog({
  memory,
  servers,
  onClose,
}: {
  memory?: Memory
  servers: { id: string; name: string }[]
  onClose: () => void
}) {
  const { save, photo, remove } = useMemories()
  // A memory that was saved while its photo was refused is not made twice.
  const [saved, setSaved] = useState(memory)
  const [instance, setInstance] = useState(memory?.instanceId ?? servers[0]?.id ?? '')
  const [title, setTitle] = useState(memory?.title ?? '')
  const [text, setText] = useState(memory?.text ?? '')
  const [today] = useState(() => dateField(new Date()))
  const before = memory ? dateField(memory.at) : today
  const [day, setDay] = useState(before)
  const [hidden, setHidden] = useState(memory?.hidden ?? false)
  const [file, setFile] = useState<File | null>(null)
  const [dropPhoto, setDropPhoto] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const stopDeleting = useCallback(() => setDeleting(false), [])
  const picker = useId()
  const area = useId()
  const own = !memory || memory.kind === 'own'
  const shown = useMemo(() => (file ? URL.createObjectURL(file) : ''), [file])
  useEffect(() => () => URL.revokeObjectURL(shown), [shown])
  const picture = shown || (memory?.photo && !dropPhoto ? photoUrl(memory) : '')
  const error = save.error ?? photo.error
  const submit = () =>
    save.mutate(
      {
        instance,
        id: saved?.id ?? 0,
        title: title.trim(),
        text,
        at: own && day && day !== before ? new Date(`${day}T12:00`).toISOString() : undefined,
        hidden,
      },
      {
        onSuccess: (m) => {
          setSaved(m)
          if (file || (dropPhoto && memory?.photo)) photo.mutate({ instance, id: m.id, file }, { onSuccess: onClose })
          else onClose()
        },
      },
    )
  if (deleting && memory)
    return (
      <ConfirmDialog
        open
        onClose={stopDeleting}
        onConfirm={() => remove.mutate(memory, { onSuccess: onClose })}
        title={t('memories:deleteTitle', { title: memoryTitle(memory) })}
        confirmLabel={t('memories:deleteForever')}
        danger
        pending={remove.isPending}
        error={remove.error?.message}
      >
        <p>{t('memories:deleting')}</p>
      </ConfirmDialog>
    )
  return (
    <Dialog
      open
      onClose={onClose}
      title={memory ? t('memories:change', { title: memoryTitle(memory) }) : t('memories:add')}
      footer={
        <>
          {memory && (
            <Button variant="ghost" className="mr-auto" onClick={() => setDeleting(true)}>
              {t('memories:delete')}
            </Button>
          )}
          <Button variant="secondary" onClick={onClose}>
            {t('memories:cancel')}
          </Button>
          <Button
            loading={save.isPending || photo.isPending}
            disabled={!instance || (own && !title.trim())}
            onClick={submit}
          >
            {t('memories:save')}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-4">
        {!memory && servers.length > 1 && (
          <SelectField
            label={t('memories:server')}
            value={instance}
            disabled={!!saved}
            options={servers.map((s) => ({ value: s.id, label: s.name }))}
            onChange={(e) => setInstance(e.target.value)}
          />
        )}
        <Field
          label={t('memories:titleField')}
          hint={own ? undefined : t('memories:emptyForOurWords', { title: memoryTitle({ ...memory, title: '' }) })}
          value={title}
          maxLength={100}
          onChange={(e) => setTitle(e.target.value)}
        />
        <div className="flex flex-col gap-1.5">
          <label htmlFor={area} className="text-sm font-medium">
            {t('memories:story')}
          </label>
          <textarea
            id={area}
            rows={4}
            maxLength={4000}
            value={text}
            onChange={(e) => setText(e.target.value)}
            className="rounded-lg border border-border bg-surface px-3 py-2 text-base focus:border-accent focus:outline-none"
          />
        </div>
        {own && (
          <Field
            type="date"
            label={t('memories:day')}
            value={day}
            max={today}
            onChange={(e) => setDay(e.target.value)}
          />
        )}
        <div className="flex flex-col gap-2">
          {picture && <img src={picture} alt="" className="max-h-56 w-full rounded-lg bg-surface-2 object-contain" />}
          <div className="flex flex-wrap items-center gap-2">
            <input
              id={picker}
              type="file"
              accept="image/jpeg,image/png,image/webp"
              className="peer sr-only"
              onChange={(e) => {
                setFile(e.target.files?.[0] ?? null)
                photo.reset()
              }}
            />
            <label
              htmlFor={picker}
              className="inline-flex min-h-11 cursor-pointer items-center gap-2 rounded-lg border border-border px-4 text-sm font-medium peer-focus-visible:outline-2 peer-focus-visible:outline-accent hover:bg-surface-2"
            >
              <ImagePlus className="size-4" aria-hidden />
              {picture ? t('memories:otherPhoto') : t('memories:addPhoto')}
            </label>
            {picture && (
              <Button
                variant="ghost"
                onClick={() => {
                  setFile(null)
                  setDropPhoto(true)
                }}
              >
                {t('memories:removePhoto')}
              </Button>
            )}
          </div>
          <p className="text-sm text-muted">{t('memories:photoHint')}</p>
        </div>
        {memory?.canHide && (
          <Toggle label={t('memories:hide')} hint={t('memories:hideHint')} checked={hidden} onChange={setHidden} />
        )}
        {error && (
          <Alert tone="critical" title={photo.error ? t('memories:savedWithoutPhoto') : undefined}>
            {error.message}
          </Alert>
        )}
      </div>
    </Dialog>
  )
}
