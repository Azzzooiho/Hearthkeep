// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate, useParams, useSearch } from '@tanstack/react-router'
import { ArrowLeft, PartyPopper } from 'lucide-react'
import type { ReactNode } from 'react'
import { instancesQuery } from '../api/instances'
import { recapQuery, seasonsQuery } from '../api/seasons'
import { SelectField } from '../components/forms'
import { MemoryCard, Timeline } from '../components/Memories'
import { Alert, Card, CardTitle, Spinner } from '../components/ui'
import { t } from '../lib/i18n'
import { seasonTitle } from '../lib/memories'
import { statValue } from '../lib/stats'

/** Everyone's shared moments. */
export function MemoriesPage() {
  const { instance } = useSearch({ from: '/app/memories' })
  const navigate = useNavigate({ from: '/memories' })
  const { data: servers } = useQuery(instancesQuery)
  return (
    <div className="flex flex-col gap-6">
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight">{t('memories:memories')}</h1>
          <p className="text-sm text-muted">{t('memories:whatThisIs')}</p>
        </div>
        <Link
          to="/memories/recap"
          className="inline-flex min-h-11 items-center gap-2 rounded-lg border border-border px-4 text-sm font-medium hover:bg-surface-2"
        >
          <PartyPopper className="size-4" aria-hidden /> {t('memories:yearTogether')}
        </Link>
      </div>
      {(servers ?? []).length > 1 && (
        <div className="max-w-xs">
          <SelectField
            label={t('memories:server')}
            value={instance ?? ''}
            options={[
              { value: '', label: t('memories:allServers') },
              ...(servers ?? []).map((s) => ({ value: s.id, label: s.name })),
            ]}
            onChange={(e) => void navigate({ search: e.target.value ? { instance: e.target.value } : {} })}
          />
        </div>
      )}
      <Timeline instance={instance} />
    </div>
  )
}

/** One server's moments, of all seasons or one. */
export function MemoriesTab() {
  const { id } = useParams({ from: '/app/instances/$id' })
  const { season } = useSearch({ from: '/app/instances/$id/memories' })
  const navigate = useNavigate({ from: '/instances/$id/memories' })
  const { data } = useQuery({ ...seasonsQuery(id), retry: false })
  const seasons = data?.seasons ?? []
  return (
    <div className="flex flex-col gap-6">
      {seasons.length > 1 && (
        <div className="max-w-xs">
          <SelectField
            label={t('memories:season')}
            value={String(season ?? '')}
            options={[
              { value: '', label: t('memories:allSeasons') },
              ...seasons.map((s) => ({ value: String(s.number), label: seasonTitle(s) })),
            ]}
            onChange={(e) =>
              void navigate({ search: Number(e.target.value) ? { season: Number(e.target.value) } : {} })
            }
          />
        </div>
      )}
      <Timeline instance={id} season={season} />
    </div>
  )
}

function Names({ title, children }: { title: string; children: ReactNode }) {
  return (
    <Card>
      <CardTitle>{title}</CardTitle>
      {children}
    </Card>
  )
}

/** The group's best numbers and moments of a year. */
export function RecapPage() {
  const { year } = useSearch({ from: '/app/memories/recap' })
  const navigate = useNavigate({ from: '/memories/recap' })
  const recap = useQuery(recapQuery(year))
  const back = (
    <Link to="/memories" className="inline-flex min-h-11 w-fit items-center gap-1 text-sm text-muted hover:text-fg">
      <ArrowLeft className="size-4" aria-hidden /> {t('memories:memories')}
    </Link>
  )
  if (recap.isPending) return <Spinner label={t('memories:loading')} />
  if (recap.error)
    return (
      <div className="flex flex-col gap-3">
        {back}
        <Alert tone="critical">{recap.error.message}</Alert>
      </div>
    )
  const r = recap.data
  const numbers = r.numbers ?? []
  const moments = r.moments ?? []
  const winners = r.winners ?? []
  const newPlayers = r.newPlayers ?? []
  const years = r.years ?? []
  return (
    <div className="flex flex-col gap-6">
      {back}
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <h1 className="text-3xl font-semibold tracking-tight">{t('memories:yearTitle', { year: r.year })}</h1>
          {r.players > 0 && <p className="text-muted">{t('memories:playersThisYear', { count: r.players })}</p>}
        </div>
        {years.length > 1 && (
          <div className="w-32">
            <SelectField
              label={t('memories:year')}
              value={String(r.year)}
              options={years.map((y) => ({ value: String(y), label: String(y) }))}
              onChange={(e) => void navigate({ search: { year: Number(e.target.value) } })}
            />
          </div>
        )}
      </div>
      {!numbers.length && !moments.length && (
        <Card>
          <p className="font-medium">{t('memories:quietYear')}</p>
          <p className="text-sm text-muted">{t('memories:quietYearHint')}</p>
        </Card>
      )}
      {numbers.length > 0 && (
        <section className="flex flex-col gap-3">
          <h2 className="text-xl">{t('memories:inNumbers')}</h2>
          <dl className="grid grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-4">
            {numbers.map((n) => (
              <div key={n.id} className="flex flex-col rounded-xl border border-border bg-surface p-4">
                <dt className="text-sm text-muted">{t(`leaderboards:board_${n.id}`)}</dt>
                <dd className="text-2xl font-semibold">{statValue(n.total, n.unit)}</dd>
                <dd className="text-sm text-muted">
                  {t('memories:most', { name: n.best, value: statValue(n.value, n.unit) })}
                </dd>
              </div>
            ))}
          </dl>
        </section>
      )}
      <div className="grid gap-4 md:grid-cols-2">
        {newPlayers.length > 0 && (
          <Names title={t('memories:newFaces')}>
            <p className="text-sm">{newPlayers.join(', ')}</p>
          </Names>
        )}
        {winners.length > 0 && (
          <Names title={t('memories:racesDriven', { count: r.races })}>
            <ul className="flex flex-col gap-1 text-sm">
              {winners.map((w) => (
                <li key={w.name} className="flex justify-between gap-3">
                  <span className="truncate">{w.name}</span>
                  <span className="shrink-0">{t('memories:wins', { count: w.count })}</span>
                </li>
              ))}
            </ul>
          </Names>
        )}
      </div>
      {moments.length > 0 && (
        <section className="flex flex-col gap-3">
          <h2 className="text-xl">{t('memories:moments')}</h2>
          <ol className="grid items-start gap-4 sm:grid-cols-2 xl:grid-cols-3">
            {moments.map((m) => (
              <li key={m.id}>
                <MemoryCard memory={m} showServer />
              </li>
            ))}
          </ol>
        </section>
      )}
      <p className="text-sm text-muted">{t('memories:onlyHere')}</p>
    </div>
  )
}
