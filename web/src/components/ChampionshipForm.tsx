// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { racesQuery, type ChampionshipPlan, type Points, type RaceSummary, type Standing } from '../api/racing'
import { t } from '../lib/i18n'
import { trackLabel } from '../lib/racing'
import { SelectField, Toggle } from './forms'
import { Alert, Button, Field } from './ui'

const same = (a: Points, b: Points) => JSON.stringify(a.positions) === JSON.stringify(b.positions)

/** "25, 18, 15" as numbers; null when something else is in there. */
function parsePoints(text: string): number[] | null {
  const parts = text.split(/[\s,;]+/).filter(Boolean)
  const out = parts.map(Number)
  return out.length && out.every((n) => Number.isInteger(n) && n >= 0 && n <= 1000) ? out : null
}

const raceLabel = (r: RaceSummary) =>
  t('championships:raceLabel', {
    track: trackLabel(r.track, r.layout),
    when: new Date(r.at).toLocaleDateString(),
    winner: r.winner,
  })

export function ChampionshipForm({
  id,
  start,
  people = [],
  presets,
  pending,
  error,
  onSave,
  onCancel,
}: {
  id: string
  start?: ChampionshipPlan
  /** The drivers so far, to put into teams. */
  people?: Standing[]
  presets: Record<string, Points>
  pending: boolean
  error?: string
  onSave: (p: ChampionshipPlan) => void
  onCancel: () => void
}) {
  const races = useQuery(racesQuery(id, 'race', 200)).data?.races ?? []
  const names = ['grandPrix', 'classic', 'everyone'].filter((n) => presets[n])
  const first = start?.points ??
    presets.grandPrix ?? { positions: [25, 18, 15, 12, 10, 8, 6, 4, 2, 1], pole: 0, fastest: 1 }
  const [plan, setPlan] = useState<ChampionshipPlan>(
    start ?? {
      name: '',
      points: first,
      drop: 0,
      teams: [],
      rounds: [{ name: '', race: 0, qualify: 0 }],
      finished: false,
    },
  )
  const [system, setSystem] = useState(() => names.find((n) => same(presets[n]!, first)) ?? 'own')
  const [text, setText] = useState((first.positions ?? []).join(', '))
  const positions = parsePoints(text)
  const change = (p: Partial<ChampionshipPlan>) => setPlan({ ...plan, ...p })
  const rounds = plan.rounds
  const setRound = (i: number, patch: Partial<(typeof rounds)[number]>) =>
    change({ rounds: rounds.map((r, j) => (j === i ? { ...r, ...patch } : r)) })
  const teams = plan.teams ?? []
  const drivers = new Map(people.flatMap((s) => (s.driver ? [[s.driver.key, s.driver.name] as const] : [])))
  for (const d of teams.flatMap((x) => x.drivers ?? [])) if (!drivers.has(d)) drivers.set(d, d)
  const teamOf = (d: string) => teams.findIndex((x) => x.drivers?.includes(d))
  const count = (v: string) => Math.max(0, Math.trunc(Number(v)) || 0)
  const ready = plan.name.trim() && positions && rounds.length > 0 && rounds.every((r) => r.name.trim())
  return (
    <form
      className="flex flex-col gap-6"
      onSubmit={(e) => {
        e.preventDefault()
        if (ready) onSave({ ...plan, name: plan.name.trim(), points: { ...plan.points, positions } })
      }}
    >
      <Field
        label={t('championships:name')}
        value={plan.name}
        maxLength={100}
        placeholder={t('championships:namePlaceholder')}
        onChange={(e) => change({ name: e.target.value })}
      />

      <fieldset className="flex flex-col gap-3">
        <legend className="mb-2 font-semibold">{t('championships:races')}</legend>
        <p className="text-sm text-muted">{t('championships:racesHint')}</p>
        <ol className="flex flex-col gap-3">
          {rounds.map((r, i) => (
            <li key={i} className="rounded-lg border border-border p-3">
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <Field
                  label={t('championships:raceName', { n: i + 1 })}
                  value={r.name}
                  maxLength={100}
                  onChange={(e) => setRound(i, { name: e.target.value })}
                />
                <SelectField
                  label={t('championships:itsResult')}
                  value={String(r.race ?? 0)}
                  onChange={(e) => {
                    const race = races.find((x) => String(x.id) === e.target.value)
                    setRound(i, {
                      race: race?.id ?? 0,
                      qualify: race?.qualifying ?? 0,
                      name: r.name || race?.track || '',
                    })
                  }}
                  options={[
                    { value: '0', label: t('championships:notDriven') },
                    ...races
                      .filter((x) => x.id === r.race || !rounds.some((o) => o.race === x.id))
                      .map((x) => ({ value: String(x.id), label: raceLabel(x) })),
                    ...(r.race && !races.some((x) => x.id === r.race)
                      ? [{ value: String(r.race), label: t('championships:olderResult') }]
                      : []),
                  ]}
                />
              </div>
              <div className="mt-2 flex items-center justify-between gap-2 text-sm text-muted">
                <span>
                  {r.race ? (r.qualify ? t('championships:poleFound') : t('championships:noQualifying')) : ''}
                </span>
                <Button
                  variant="ghost"
                  disabled={rounds.length === 1}
                  icon={<Trash2 className="size-4" />}
                  onClick={() => change({ rounds: rounds.filter((_, j) => j !== i) })}
                >
                  {t('championships:removeRace', { n: i + 1 })}
                </Button>
              </div>
            </li>
          ))}
        </ol>
        <div>
          <Button
            variant="secondary"
            icon={<Plus className="size-4" />}
            onClick={() => change({ rounds: [...rounds, { name: '', race: 0, qualify: 0 }] })}
          >
            {t('championships:addARace')}
          </Button>
        </div>
      </fieldset>

      <fieldset className="grid grid-cols-1 gap-4 sm:grid-cols-2">
        <legend className="mb-2 font-semibold">{t('championships:points')}</legend>
        <SelectField
          label={t('championships:system')}
          value={system}
          onChange={(e) => {
            const p = presets[e.target.value]
            setSystem(e.target.value)
            if (p) {
              setText((p.positions ?? []).join(', '))
              change({ points: p })
            }
          }}
          options={[
            ...names.map((n) => ({ value: n, label: t(`championships:points_${n}`) })),
            { value: 'own', label: t('championships:own') },
          ]}
        />
        <Field
          label={t('championships:perPlace')}
          hint={t('championships:perPlaceHint')}
          error={positions ? undefined : t('championships:perPlaceError')}
          value={text}
          onChange={(e) => {
            setText(e.target.value)
            setSystem('own')
          }}
        />
        <Field
          label={t('championships:forPole')}
          type="number"
          min={0}
          max={1000}
          value={plan.points.pole}
          onChange={(e) => change({ points: { ...plan.points, pole: count(e.target.value) } })}
        />
        <Field
          label={t('championships:forFastest')}
          type="number"
          min={0}
          max={1000}
          value={plan.points.fastest}
          onChange={(e) => change({ points: { ...plan.points, fastest: count(e.target.value) } })}
        />
        <Field
          label={t('championships:drop')}
          hint={t('championships:dropHint')}
          type="number"
          min={0}
          max={Math.max(0, rounds.length - 1)}
          value={plan.drop ?? 0}
          onChange={(e) => change({ drop: Math.min(count(e.target.value), Math.max(0, rounds.length - 1)) })}
        />
      </fieldset>

      <fieldset className="flex flex-col gap-3">
        <legend className="mb-2 font-semibold">{t('championships:teams')}</legend>
        <p className="text-sm text-muted">{t('championships:teamsHint')}</p>
        {teams.map((x, i) => (
          <div key={i} className="flex items-end gap-2">
            <div className="grow">
              <Field
                label={t('championships:teamName', { n: i + 1 })}
                value={x.name}
                maxLength={100}
                onChange={(e) => change({ teams: teams.map((o, j) => (j === i ? { ...o, name: e.target.value } : o)) })}
              />
            </div>
            <Button
              variant="ghost"
              aria-label={t('championships:removeTeam', { n: i + 1 })}
              icon={<Trash2 className="size-4" />}
              onClick={() => change({ teams: teams.filter((_, j) => j !== i) })}
            />
          </div>
        ))}
        <div>
          <Button
            variant="secondary"
            icon={<Plus className="size-4" />}
            onClick={() => change({ teams: [...teams, { name: '', drivers: [] }] })}
          >
            {t('championships:addATeam')}
          </Button>
        </div>
        {teams.length > 0 && drivers.size > 0 && (
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            {[...drivers].map(([key, name]) => (
              <SelectField
                key={key}
                label={name}
                value={String(teamOf(key))}
                onChange={(e) =>
                  change({
                    teams: teams.map((x, i) => ({
                      ...x,
                      drivers: [
                        ...(x.drivers ?? []).filter((d) => d !== key),
                        ...(String(i) === e.target.value ? [key] : []),
                      ],
                    })),
                  })
                }
                options={[
                  { value: '-1', label: t('championships:noTeam') },
                  ...teams.map((x, i) => ({
                    value: String(i),
                    label: x.name || t('championships:teamName', { n: i + 1 }),
                  })),
                ]}
              />
            ))}
          </div>
        )}
      </fieldset>

      {start && (
        <Toggle
          label={t('championships:isFinished')}
          hint={t('championships:isFinishedHint')}
          checked={!!plan.finished}
          onChange={(finished) => change({ finished })}
        />
      )}
      {error && <Alert tone="critical">{error}</Alert>}
      <div className="flex flex-wrap gap-2">
        <Button type="submit" disabled={!ready} loading={pending}>
          {t('championships:save')}
        </Button>
        <Button variant="secondary" onClick={onCancel}>
          {t('dialog:cancel')}
        </Button>
      </div>
    </form>
  )
}
