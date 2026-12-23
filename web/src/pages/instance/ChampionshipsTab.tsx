// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate, useParams } from '@tanstack/react-router'
import { ArrowLeft, ChevronRight, Pencil, Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { instanceQuery } from '../../api/instances'
import {
  championshipQuery,
  championshipsQuery,
  useDeleteChampionship,
  useSaveChampionship,
  type ChampionshipPlan,
  type Standing,
} from '../../api/racing'
import { ChampionshipForm } from '../../components/ChampionshipForm'
import { ConfirmDialog } from '../../components/Dialog'
import { DriverName } from '../../components/DriverName'
import { Alert, Button, Card, CardTitle, Spinner } from '../../components/ui'
import { t } from '../../lib/i18n'
import { can } from '../../lib/permissions'

/** The championships of a race server. */
export function ChampionshipsTab() {
  const { id } = useParams({ from: '/app/instances/$id' })
  const { data: inst } = useQuery(instanceQuery(id))
  const q = useQuery(championshipsQuery(id))
  const save = useSaveChampionship(id)
  const navigate = useNavigate()
  const [adding, setAdding] = useState(false)
  if (q.isPending) return <Spinner />
  if (q.error) return <Alert tone="critical">{q.error.message}</Alert>
  const editable = can(inst, 'racing')
  if (adding) {
    return (
      <Card>
        <CardTitle>{t('championships:start')}</CardTitle>
        <ChampionshipForm
          id={id}
          presets={q.data.points}
          pending={save.isPending}
          error={save.error?.message}
          onCancel={() => setAdding(false)}
          onSave={(plan) =>
            save.mutate(plan, {
              onSuccess: (c) =>
                void navigate({
                  to: '/instances/$id/championships/$championship',
                  params: { id, championship: String(c.id) },
                }),
            })
          }
        />
      </Card>
    )
  }
  return (
    <Card>
      <CardTitle
        action={
          editable && (
            <Button icon={<Plus className="size-4" />} onClick={() => setAdding(true)}>
              {t('championships:start')}
            </Button>
          )
        }
      >
        {t('championships:title')}
      </CardTitle>
      {q.data.championships.length === 0 ? (
        <div>
          <p className="font-medium">{t('championships:noneYet')}</p>
          <p className="text-sm text-muted">{t('championships:whatItIs')}</p>
        </div>
      ) : (
        <ul className="flex flex-col gap-2">
          {q.data.championships.map((c) => (
            <li key={c.id}>
              <Link
                to="/instances/$id/championships/$championship"
                params={{ id, championship: String(c.id) }}
                className="flex min-h-14 items-center gap-3 rounded-lg border border-border px-3 py-2 text-sm hover:border-accent"
              >
                <span className="min-w-0 grow">
                  <span className="block font-medium break-words">{c.name}</span>
                  <span className="text-muted">
                    {[
                      t('championships:racesDriven', { raced: c.raced, count: c.rounds }),
                      c.leader &&
                        t(c.finished ? 'championships:wonBy' : 'championships:ledBy', {
                          name: c.leader,
                          count: c.points,
                        }),
                    ]
                      .filter(Boolean)
                      .join(' · ')}
                  </span>
                </span>
                <ChevronRight className="size-4 shrink-0 text-muted" aria-hidden />
              </Link>
            </li>
          ))}
        </ul>
      )}
    </Card>
  )
}

export function ChampionshipPage() {
  const { id, championship } = useParams({ from: '/app/instances/$id/championships/$championship' })
  const { data: inst } = useQuery(instanceQuery(id))
  const q = useQuery(championshipQuery(id, Number(championship)))
  const list = useQuery(championshipsQuery(id))
  const save = useSaveChampionship(id, Number(championship))
  const remove = useDeleteChampionship(id)
  const navigate = useNavigate()
  const [editing, setEditing] = useState(false)
  const [asking, setAsking] = useState(false)
  const back = (
    <Link
      to="/instances/$id/championships"
      params={{ id }}
      className="inline-flex min-h-11 items-center gap-2 self-start text-sm text-accent"
    >
      <ArrowLeft className="size-4" aria-hidden />
      {t('championships:all')}
    </Link>
  )
  if (q.isPending) return <Spinner />
  if (q.error) {
    return (
      <div className="flex flex-col gap-4">
        {back}
        <Alert tone="critical">{q.error.message}</Alert>
      </div>
    )
  }
  const { plan, drivers, teams } = q.data
  const editable = can(inst, 'racing')
  if (editing) {
    return (
      <Card>
        <CardTitle>{t('championships:change')}</CardTitle>
        <ChampionshipForm
          id={id}
          start={plan}
          people={drivers}
          presets={list.data?.points ?? {}}
          pending={save.isPending}
          error={save.error?.message}
          onCancel={() => setEditing(false)}
          onSave={(p) => save.mutate(p, { onSuccess: () => setEditing(false) })}
        />
      </Card>
    )
  }
  const raced = plan.rounds.filter((r) => r.race).length
  return (
    <div className="flex flex-col gap-4">
      {back}
      <Card>
        <CardTitle
          action={
            editable && (
              <Button variant="secondary" icon={<Pencil className="size-4" />} onClick={() => setEditing(true)}>
                {t('championships:change')}
              </Button>
            )
          }
        >
          {plan.name}
        </CardTitle>
        <p className="mb-3 text-sm text-muted">
          {[
            t('championships:racesDriven', { raced, count: plan.rounds.length }),
            plan.drop ? t('championships:drops', { count: plan.drop }) : '',
            plan.finished ? t('championships:finished') : '',
          ]
            .filter(Boolean)
            .join(' · ')}
        </p>
        {drivers.length === 0 ? (
          <p className="text-sm">{t('championships:nobodyYet')}</p>
        ) : (
          <Table id={id} rows={drivers} plan={plan} label={t('championships:drivers')} />
        )}
      </Card>
      {teams.length > 0 && (
        <Card>
          <CardTitle>{t('championships:teams')}</CardTitle>
          <Table id={id} rows={teams} plan={plan} label={t('championships:teams')} />
        </Card>
      )}
      <Card>
        <CardTitle>{t('championships:races')}</CardTitle>
        <ol className="flex flex-col gap-1.5 text-sm">
          {plan.rounds.map((r, i) => (
            <li key={i} className="flex gap-3">
              <span className="w-6 shrink-0 text-right text-muted tabular-nums">{i + 1}</span>
              {r.race ? (
                <Link
                  to="/instances/$id/results/$race"
                  params={{ id, race: String(r.race) }}
                  className="text-accent underline"
                >
                  {r.name}
                </Link>
              ) : (
                <span>
                  {r.name} <span className="text-muted">{t('championships:notDrivenYet')}</span>
                </span>
              )}
            </li>
          ))}
        </ol>
        <p className="mt-3 text-sm text-muted">{t('championships:pointsAre', { points: pointsText(plan) })}</p>
      </Card>
      {editable && (
        <div>
          <Button variant="ghost" icon={<Trash2 className="size-4" />} onClick={() => setAsking(true)}>
            {t('championships:delete')}
          </Button>
        </div>
      )}
      <ConfirmDialog
        open={asking}
        onClose={() => setAsking(false)}
        onConfirm={() =>
          remove.mutate(Number(championship), {
            onSuccess: () => void navigate({ to: '/instances/$id/championships', params: { id } }),
          })
        }
        title={t('championships:deleteTitle', { name: plan.name })}
        confirmLabel={t('championships:delete')}
        danger
        pending={remove.isPending}
        error={remove.error?.message}
      >
        <p>{t('championships:deleteBody')}</p>
      </ConfirmDialog>
    </div>
  )
}

function pointsText(p: ChampionshipPlan): string {
  return [
    (p.points.positions ?? []).join('–'),
    p.points.pole ? t('championships:poleGives', { count: p.points.pole }) : '',
    p.points.fastest ? t('championships:fastestGives', { count: p.points.fastest }) : '',
  ]
    .filter(Boolean)
    .join(', ')
}

function Table({ rows, plan, label }: { id: string; rows: Standing[]; plan: ChampionshipPlan; label: string }) {
  const dropped = rows.some((r) => r.rounds.some((s) => s.dropped))
  return (
    <>
      <div className="-mx-4 overflow-x-auto px-4 sm:-mx-5 sm:px-5">
        <table className="w-full text-left text-sm" aria-label={label}>
          <thead className="text-muted">
            <tr className="border-b border-border">
              <th className="w-8 py-2 pr-2 font-medium">{t('races:pos')}</th>
              <th className="py-2 pr-3 font-medium">{t('championships:name')}</th>
              <th className="py-2 pr-4 text-right font-medium">{t('championships:points')}</th>
              {plan.rounds.map((r, i) => (
                <th key={i} className="px-1.5 py-2 text-right font-medium">
                  <abbr title={r.name} className="no-underline">
                    {i + 1}
                  </abbr>
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {rows.map((r, n) => (
              <tr key={n} className="border-b border-border/60 align-top">
                <td className="py-2 pr-2 font-medium tabular-nums">{r.position}</td>
                <td className="py-2 pr-3">
                  {r.driver ? <DriverName person={r.driver} /> : <span className="font-medium">{r.name}</span>}
                  {r.driver && r.team && <span className="block text-muted">{r.team}</span>}
                </td>
                <td className="py-2 pr-4 text-right font-semibold tabular-nums">{r.points}</td>
                {r.rounds.map((s, i) => (
                  <td key={i} className="px-1.5 py-2 text-right tabular-nums">
                    {!s.raced ? (
                      <span className="text-muted">–</span>
                    ) : s.dropped ? (
                      <s className="text-muted">{s.points}</s>
                    ) : (
                      s.points
                    )}
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {dropped && <p className="mt-2 text-sm text-muted">{t('championships:droppedHint')}</p>}
    </>
  )
}
