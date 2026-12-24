// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Link, useParams } from '@tanstack/react-router'
import clsx from 'clsx'
import { Check, Download, Loader2, Pencil, Sprout, Trash2, Trophy } from 'lucide-react'
import { useCallback, useState } from 'react'
import { instanceQuery, type Instance } from '../../api/instances'
import { seasonArchiveUrl, seasonsQuery, useSeasons, type SeasonDetail, type Seasons } from '../../api/seasons'
import { ConfirmDialog, Dialog } from '../../components/Dialog'
import { SeasonFlow } from '../../components/SeasonFlow'
import { Alert, Button, Card, CardTitle, Field, Spinner } from '../../components/ui'
import { formatBytes } from '../../lib/format'
import { t } from '../../lib/i18n'
import { dayOf, seasonTitle } from '../../lib/memories'
import { can } from '../../lib/permissions'

/** The server's seasons, and the way to a fresh world. */
export function SeasonsTab() {
  const { id } = useParams({ from: '/app/instances/$id' })
  const { data: inst } = useQuery(instanceQuery(id))
  const seasons = useQuery(seasonsQuery(id))
  const [flow, setFlow] = useState(false)
  if (seasons.isPending || !inst) return <Spinner label={t('seasons:loading')} />
  if (seasons.error) return <Alert tone="critical">{seasons.error.message}</Alert>
  const list = seasons.data.seasons ?? []
  const [current, ...past] = list
  const manage = can(inst, 'seasons')
  if (seasons.data.step) return <SeasonProgress step={seasons.data.step} />
  if (flow && current) return <SeasonFlow inst={inst} current={current} onClose={() => setFlow(false)} />
  return (
    <div className="flex flex-col gap-6">
      {inst.message && !inst.problem && inst.state === 'running' && <Alert tone="critical">{inst.message}</Alert>}
      {current && (
        <Card>
          <div className="flex flex-wrap items-center justify-between gap-4">
            <div>
              <h2 className="text-xl">{seasonTitle(current)}</h2>
              <p className="text-sm text-muted">{t('seasons:since', { day: dayOf(current.startedAt) })}</p>
            </div>
            {manage && (
              <Button icon={<Sprout className="size-4" />} disabled={!inst.installedAt} onClick={() => setFlow(true)}>
                {t('seasons:startANewSeason')}
              </Button>
            )}
          </div>
          {manage && <p className="mt-3 text-sm text-muted">{t('seasons:whatItDoes')}</p>}
        </Card>
      )}
      <section className="flex flex-col gap-3">
        <h2 className="text-xl">{t('seasons:pastSeasons')}</h2>
        {!past.length && <p className="text-sm text-muted">{t('seasons:noneYet')}</p>}
        <ul className="grid gap-4 md:grid-cols-2">
          {past.map((s) => (
            <li key={s.number}>
              <PastSeason inst={inst} season={s} />
            </li>
          ))}
        </ul>
      </section>
    </div>
  )
}

function PastSeason({ inst, season: s }: { inst: Instance; season: SeasonDetail }) {
  const { rename, dropArchive } = useSeasons(inst.id)
  const [name, setName] = useState<string | null>(null)
  const [dropping, setDropping] = useState(false)
  const closeName = useCallback(() => setName(null), [])
  const closeDrop = useCallback(() => setDropping(false), [])
  const manage = can(inst, 'seasons')
  const title = seasonTitle(s)
  const link = 'inline-flex min-h-11 items-center text-sm font-medium text-accent underline'
  return (
    <Card className="h-full">
      <CardTitle
        action={
          manage && (
            <Button
              variant="ghost"
              className="px-3"
              aria-label={t('seasons:renameSeason', { name: title })}
              onClick={() => setName(title)}
            >
              <Pencil className="size-4" />
            </Button>
          )
        }
      >
        {title}
      </CardTitle>
      <p className="text-sm text-muted">
        {t('seasons:fromTo', { from: dayOf(s.startedAt), to: s.endedAt ? dayOf(s.endedAt) : '' })}
      </p>
      {s.winner && (
        <p className="mt-2 flex items-center gap-2 text-sm">
          <Trophy className="size-4 shrink-0 text-accent" aria-hidden />
          {t('seasons:playedMost', { name: s.winner, count: s.players })}
        </p>
      )}
      <div className="flex flex-wrap gap-x-4">
        <Link to="/instances/$id/leaderboards" params={{ id: inst.id }} search={{ season: s.number }} className={link}>
          {t('seasons:finalLeaderboards')}
        </Link>
        <Link to="/instances/$id/memories" params={{ id: inst.id }} search={{ season: s.number }} className={link}>
          {t('seasons:memories')}
        </Link>
      </div>
      {manage &&
        (s.archiveSize ? (
          <div className="mt-3 flex flex-wrap items-center gap-2 border-t border-border pt-3">
            <a
              href={seasonArchiveUrl(inst.id, s.number)}
              download
              className="inline-flex min-h-11 items-center gap-2 rounded-lg border border-border px-4 text-sm font-medium hover:bg-surface-2"
            >
              <Download className="size-4" aria-hidden />
              {t('seasons:downloadTheWorld', { size: formatBytes(s.archiveSize) })}
            </a>
            <Button
              variant="ghost"
              icon={<Trash2 className="size-4" />}
              aria-label={t('seasons:deleteTheWorldOf', { name: title })}
              onClick={() => setDropping(true)}
            >
              {t('seasons:delete')}
            </Button>
          </div>
        ) : (
          <p className="mt-3 border-t border-border pt-3 text-sm text-muted">{t('seasons:worldIsGone')}</p>
        ))}
      <Dialog
        open={name !== null}
        onClose={closeName}
        title={t('seasons:renameSeason', { name: title })}
        footer={
          <>
            <Button variant="secondary" onClick={closeName}>
              {t('seasons:cancel')}
            </Button>
            <Button
              loading={rename.isPending}
              disabled={!name?.trim()}
              onClick={() => rename.mutate({ season: s.number, name: name!.trim() }, { onSuccess: closeName })}
            >
              {t('seasons:saveName')}
            </Button>
          </>
        }
      >
        <div className="flex flex-col gap-3">
          <Field
            label={t('seasons:name')}
            value={name ?? ''}
            maxLength={60}
            onChange={(e) => setName(e.target.value)}
          />
          {rename.error && <Alert tone="critical">{rename.error.message}</Alert>}
        </div>
      </Dialog>
      <ConfirmDialog
        open={dropping}
        onClose={closeDrop}
        onConfirm={() => dropArchive.mutate(s.number, { onSuccess: closeDrop })}
        title={t('seasons:deleteTheWorldOf', { name: title })}
        confirmLabel={t('seasons:deleteForever')}
        danger
        pending={dropArchive.isPending}
        error={dropArchive.error?.message}
      >
        <p>{t('seasons:deletingTheWorld')}</p>
      </ConfirmDialog>
    </Card>
  )
}

const steps = ['stopping', 'packing', 'checking', 'moving', 'finishing'] as const

function SeasonProgress({ step }: { step: NonNullable<Seasons['step']> }) {
  const at = steps.indexOf(step)
  return (
    <Card>
      <CardTitle>{t('seasons:changing')}</CardTitle>
      <ol className="flex flex-col gap-3" aria-live="polite">
        {steps.map((s, i) => (
          <li
            key={s}
            aria-current={i === at ? 'step' : undefined}
            className={clsx('flex items-center gap-3 text-sm', i > at && 'text-muted', i === at && 'font-medium')}
          >
            {i < at ? (
              <Check className="size-5 shrink-0 text-ok" aria-label={t('seasons:done')} />
            ) : i === at ? (
              <Loader2 className="size-5 shrink-0 animate-spin text-accent" aria-hidden />
            ) : (
              <span className="mx-1.5 size-2 shrink-0 rounded-full bg-border" aria-hidden />
            )}
            {t(`seasons:step_${s}`)}
          </li>
        ))}
      </ol>
      <p className="mt-4 text-sm text-muted">{t('seasons:youCanLeave')}</p>
    </Card>
  )
}
