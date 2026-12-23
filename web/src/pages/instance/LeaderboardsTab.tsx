// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate, useParams, useSearch } from '@tanstack/react-router'
import { ArrowLeft } from 'lucide-react'
import { playerStatsQuery, statsQuery, useHidePlayer, type Board, type Season } from '../../api/friends'
import { instanceQuery } from '../../api/instances'
import { Face } from '../../components/Face'
import { SelectField, Toggle } from '../../components/forms'
import { Alert, Card, CardTitle, Spinner } from '../../components/ui'
import { timeAgo } from '../../lib/format'
import { can } from '../../lib/permissions'
import { faceOf, statValue, thingName } from '../../lib/stats'
import { t } from '../../lib/i18n'

/** Who played most, dug most and fell most. */
export function LeaderboardsTab() {
  const { id } = useParams({ from: '/app/instances/$id' })
  const { season } = useSearch({ from: '/app/instances/$id/leaderboards' })
  const navigate = useNavigate({ from: '/instances/$id/leaderboards' })
  const { data: inst } = useQuery(instanceQuery(id))
  const stats = useQuery(statsQuery(id, season))
  if (stats.isPending) return <Spinner label={t('leaderboards:loading')} />
  if (stats.error) return <Alert tone="critical">{stats.error.message}</Alert>
  const s = stats.data
  const boards = s.boards ?? []
  const hidden = (s.players ?? []).filter((p) => p.hidden)
  const group = (fun: boolean) => boards.filter((b) => b.fun === fun)
  return (
    <div className="flex flex-col gap-6">
      <SeasonPicker
        seasons={s.seasons ?? []}
        value={s.season}
        onChange={(n) => void navigate({ search: { season: n } })}
      />
      {!boards.length && (
        <Card>
          <p className="font-medium">{t('leaderboards:nothingYet')}</p>
          <p className="text-sm text-muted">{t('leaderboards:playABit')}</p>
        </Card>
      )}
      <Boards id={id} season={season} boards={group(false)} title={t('leaderboards:theBigOnes')} />
      <Boards id={id} season={season} boards={group(true)} title={t('leaderboards:justForFun')} />
      {(s.players ?? []).length > 0 && (
        <section className="flex flex-col gap-3">
          <h2 className="text-xl">{t('leaderboards:everyone')}</h2>
          <ul className="flex flex-wrap gap-2">
            {(s.players ?? []).map((p) => (
              <li key={p.accountId}>
                <PlayerLink
                  id={id}
                  season={season}
                  account={p.accountId}
                  className="inline-flex min-h-11 items-center gap-2 rounded-lg border border-border bg-surface px-3 text-sm hover:border-accent"
                >
                  <Face src={faceOf(id, p.accountId)} name={p.name} className="size-6 rounded" />
                  {p.name}
                  {p.hidden && <span className="text-muted">{t('leaderboards:hidden')}</span>}
                </PlayerLink>
              </li>
            ))}
          </ul>
        </section>
      )}
      <p className="text-sm text-muted">
        {t('leaderboards:whereTheNumbersComeFrom')}
        {s.updatedAt && ' ' + t('leaderboards:updated', { ago: timeAgo(s.updatedAt) })}
        {hidden.length > 0 && can(inst, 'friends') && ' ' + t('leaderboards:onlyYouSeeHidden')}
      </p>
    </div>
  )
}

function PlayerLink({
  id,
  season,
  account,
  className,
  children,
}: {
  id: string
  season?: number
  account: string
  className?: string
  children: React.ReactNode
}) {
  return (
    <Link
      to="/instances/$id/leaderboards/$account"
      params={{ id, account }}
      search={season ? { season } : {}}
      className={className}
    >
      {children}
    </Link>
  )
}

const seasonName = (s: Season) =>
  s.name ? s.name : s.endedAt ? t('leaderboards:season', { n: s.number }) : t('leaderboards:thisSeason')

function SeasonPicker({
  seasons,
  value,
  onChange,
}: {
  seasons: Season[]
  value: number
  onChange: (n?: number) => void
}) {
  if (seasons.length < 2) return null
  return (
    <div className="max-w-xs">
      <SelectField
        label={t('leaderboards:whichSeason')}
        value={String(value)}
        options={seasons.map((s) => ({ value: String(s.number), label: seasonName(s) }))}
        onChange={(e) => {
          const s = seasons.find((x) => String(x.number) === e.target.value)
          onChange(s?.endedAt ? s.number : undefined)
        }}
      />
    </div>
  )
}

function Boards({ id, season, boards, title }: { id: string; season?: number; boards: Board[]; title: string }) {
  if (!boards.length) return null
  return (
    <section className="flex flex-col gap-3">
      <h2 className="text-xl">{title}</h2>
      <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-3">
        {boards.map((b) => (
          <BoardCard key={b.id} id={id} season={season} board={b} />
        ))}
      </div>
    </section>
  )
}

function BoardCard({ id, season, board: b }: { id: string; season?: number; board: Board }) {
  const list = b.entries ?? []
  const best = list[0]?.value ?? 1
  return (
    <Card>
      <h3 className="mb-3 font-semibold">{t(`leaderboards:board_${b.id}`)}</h3>
      <ol className="flex flex-col gap-2">
        {list.map((e) => (
          <li key={e.accountId}>
            <PlayerLink
              id={id}
              season={season}
              account={e.accountId}
              className="flex min-h-11 items-center gap-3 rounded-lg text-sm hover:bg-surface-2"
            >
              <span className="w-5 shrink-0 text-right text-muted tabular-nums">
                {/* Equal numbers share a place. */}
                {list.findIndex((x) => x.value === e.value) + 1}
              </span>
              <Face src={faceOf(id, e.accountId)} name={e.name} className="size-8" />
              <span className="min-w-0 flex-1">
                <span className="flex justify-between gap-3">
                  <span className="truncate font-medium">{e.name}</span>
                  <span className="shrink-0 tabular-nums">{statValue(e.value, b.unit)}</span>
                </span>
                {/* How far behind the first place, at a glance; the number says it too. */}
                <span aria-hidden className="mt-1 block h-1 rounded-full bg-surface-2">
                  <span
                    className="block h-1 rounded-full bg-accent"
                    style={{ width: `${Math.max(1, (e.value / best) * 100)}%` }}
                  />
                </span>
              </span>
            </PlayerLink>
          </li>
        ))}
      </ol>
    </Card>
  )
}

/** One player's own page. */
export function PlayerPage() {
  const { id, account } = useParams({ from: '/app/instances/$id/leaderboards/$account' })
  const { season } = useSearch({ from: '/app/instances/$id/leaderboards/$account' })
  const navigate = useNavigate({ from: '/instances/$id/leaderboards/$account' })
  const { data: inst } = useQuery(instanceQuery(id))
  const player = useQuery(playerStatsQuery(id, account, season))
  const hide = useHidePlayer(id)
  const back = (
    <Link
      to="/instances/$id/leaderboards"
      params={{ id }}
      search={season ? { season } : {}}
      className="inline-flex min-h-11 w-fit items-center gap-1 text-sm text-muted hover:text-fg"
    >
      <ArrowLeft className="size-4" aria-hidden /> {t('leaderboards:allLeaderboards')}
    </Link>
  )
  if (player.isPending) return <Spinner label={t('leaderboards:loading')} />
  if (player.error)
    return (
      <div className="flex flex-col gap-3">
        {back}
        <Alert tone="critical">{player.error.message}</Alert>
      </div>
    )
  const p = player.data
  const firsts = Object.entries(p.firsts ?? {}).sort((a, b) => a[1].localeCompare(b[1]))
  return (
    <div className="flex flex-col gap-4">
      {back}
      <div className="flex items-center gap-4">
        <Face src={faceOf(id, p.accountId)} name={p.name} className="size-16" />
        <div>
          <h2 className="text-2xl">{p.name}</h2>
          <p className="text-sm text-muted">{t('leaderboards:updated', { ago: timeAgo(p.updatedAt) })}</p>
        </div>
      </div>
      <SeasonPicker
        seasons={p.seasons ?? []}
        value={p.season}
        onChange={(n) => void navigate({ search: { season: n } })}
      />
      <Card>
        <CardTitle>{t('leaderboards:inNumbers')}</CardTitle>
        <dl className="grid grid-cols-2 gap-4 sm:grid-cols-3 lg:grid-cols-4">
          {(p.stats ?? []).map((s) => (
            <div key={s.id} className="flex flex-col">
              <dt className="text-sm text-muted">{t(`leaderboards:board_${s.id}`)}</dt>
              <dd className="text-xl">{statValue(s.value, s.unit)}</dd>
              {!!s.rank && (
                <dd className="text-sm text-muted">
                  {s.rank === 1 ? t('leaderboards:firstPlace') : t('leaderboards:place', { rank: s.rank })}
                </dd>
              )}
            </div>
          ))}
        </dl>
      </Card>
      <div className="grid gap-4 md:grid-cols-3">
        {firsts.length > 0 && (
          <Card>
            <CardTitle>{t('leaderboards:firstTimes')}</CardTitle>
            <ul className="flex flex-col gap-2 text-sm">
              {firsts.map(([k, at]) => (
                <li key={k} className="flex justify-between gap-3">
                  <span>{t(`leaderboards:first_${k}`)}</span>
                  <span className="shrink-0 text-muted">{new Date(at).toLocaleDateString()}</span>
                </li>
              ))}
            </ul>
          </Card>
        )}
        <Things title={t('leaderboards:minedMost')} list={p.blocks ?? []} />
        <Things title={t('leaderboards:foughtMost')} list={p.mobs ?? []} />
      </div>
      {can(inst, 'friends') && (
        <Card>
          <Toggle
            label={t('leaderboards:hideThisPlayer')}
            hint={t('leaderboards:hidingKeepsCounting')}
            checked={p.hidden}
            disabled={hide.isPending}
            onChange={(hidden) => hide.mutate({ account, hidden })}
          />
          {hide.error && <Alert tone="critical">{hide.error.message}</Alert>}
        </Card>
      )}
    </div>
  )
}

function Things({ title, list }: { title: string; list: { id: string; count: number }[] }) {
  if (!list.length) return null
  return (
    <Card>
      <CardTitle>{title}</CardTitle>
      <ul className="flex flex-col gap-2 text-sm">
        {list.map((x) => (
          <li key={x.id} className="flex justify-between gap-3">
            <span>{thingName(x.id)}</span>
            <span className="shrink-0 tabular-nums">{statValue(x.count, 'count')}</span>
          </li>
        ))}
      </ul>
    </Card>
  )
}
