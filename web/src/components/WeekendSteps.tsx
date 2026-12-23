// SPDX-License-Identifier: AGPL-3.0-or-later
import { Copy, Minus, Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import type { Plan, Seat, WeekendInfo } from '../api/racing'
import { t } from '../lib/i18n'
import { emptySeat, pitsOf, seatsOf, setSeats } from '../lib/racing'
import { SelectField } from './forms'
import { Button, Field } from './ui'

interface StepProps {
  info: WeekendInfo
  plan: Plan
  onChange: (p: Plan) => void
}

const matches = (find: string, ...texts: string[]) => texts.some((x) => x.toLowerCase().includes(find.toLowerCase()))

export function TrackStep({ info, plan, onChange }: StepProps) {
  const [find, setFind] = useState('')
  const track = info.tracks.find((x) => x.id === plan.track)
  const shown = info.tracks.filter((x) => x.id === plan.track || matches(find, x.id, x.name))
  if (!info.tracks.length) return <p className="text-sm text-muted">{t('weekend:noTracks')}</p>
  return (
    <div className="flex flex-col gap-4">
      {info.tracks.length > 8 && (
        <Field label={t('weekend:findATrack')} type="search" value={find} onChange={(e) => setFind(e.target.value)} />
      )}
      <fieldset>
        <legend className="sr-only">{t('weekend:step_track')}</legend>
        <div className="grid max-h-96 grid-cols-1 gap-2 overflow-y-auto p-1 sm:grid-cols-2 lg:grid-cols-3">
          {shown.map((x) => {
            const pits = Math.max(0, ...x.layouts.map((l) => l.pits))
            return (
              <label
                key={x.id}
                className="flex min-h-14 cursor-pointer items-center gap-3 rounded-lg border border-border px-3 py-2 text-sm has-checked:border-accent has-checked:bg-accent/10"
              >
                <input
                  type="radio"
                  name="track"
                  className="size-4 accent-[var(--hk-accent)]"
                  checked={x.id === plan.track}
                  onChange={() => onChange({ ...plan, track: x.id, layout: x.layouts[0]?.id ?? '' })}
                />
                <span className="min-w-0">
                  <span className="block font-medium break-words">{x.name || x.id}</span>
                  <span className="text-muted">
                    {pits ? t('weekend:upToCars', { count: pits }) : t('weekend:roomUnknown')}
                  </span>
                </span>
              </label>
            )
          })}
        </div>
      </fieldset>
      {track && track.layouts.length > 1 && (
        <SelectField
          label={t('weekend:layout')}
          value={plan.layout ?? ''}
          onChange={(e) => onChange({ ...plan, layout: e.target.value })}
          options={track.layouts.map((l) => ({
            value: l.id,
            label:
              (l.name || l.id || t('weekend:mainLayout')) +
              (l.pits ? ` (${t('weekend:upToCars', { count: l.pits })})` : ''),
          }))}
        />
      )}
    </div>
  )
}

/** Assetto Corsa: how many of each car wait on the grid. */
export function CarsStep({ info, plan, onChange }: StepProps) {
  const [find, setFind] = useState('')
  const grid = plan.grid ?? []
  const seats = seatsOf(grid)
  const pits = pitsOf(info, plan)
  const shown = info.cars.filter((c) => seats[c.id] || matches(find, c.id, c.name))
  const set = (model: string, n: number) => onChange({ ...plan, grid: setSeats(grid, model, n) })
  if (!info.cars.length) return <p className="text-sm text-muted">{t('weekend:noCars')}</p>
  return (
    <div className="flex flex-col gap-4">
      <p className="text-sm text-muted">{t('weekend:carsHint')}</p>
      <p className="text-sm font-medium" role="status">
        {pits ? t('weekend:carsOfRoom', { count: grid.length, pits }) : t('weekend:carsOnGrid', { count: grid.length })}
      </p>
      {info.cars.length > 8 && (
        <Field label={t('weekend:findACar')} type="search" value={find} onChange={(e) => setFind(e.target.value)} />
      )}
      <ul className="flex max-h-96 flex-col gap-2 overflow-y-auto p-1">
        {shown.map((c) => {
          const n = seats[c.id] ?? 0
          const name = c.name || c.id
          return (
            <li
              key={c.id}
              className="flex items-center justify-between gap-3 rounded-lg border border-border px-3 py-1.5"
            >
              <span className="min-w-0 text-sm font-medium break-words">{name}</span>
              <span className="flex shrink-0 items-center gap-1">
                <Button
                  variant="ghost"
                  className="px-3"
                  aria-label={t('weekend:fewer', { name })}
                  icon={<Minus className="size-4" />}
                  disabled={!n}
                  onClick={() => set(c.id, n - 1)}
                />
                <span className="w-7 text-center tabular-nums" aria-label={t('weekend:seatsOf', { count: n, name })}>
                  {n}
                </span>
                <Button
                  variant="ghost"
                  className="px-3"
                  aria-label={t('weekend:oneMore', { name })}
                  icon={<Plus className="size-4" />}
                  onClick={() => set(c.id, n + 1)}
                />
              </span>
            </li>
          )
        })}
      </ul>
    </div>
  )
}

/** Who sits where: seats of cars, or drivers with a booked place in ACC. */
export function GridStep({ info, plan, onChange }: StepProps) {
  const acc = info.game === 'acc'
  const grid = plan.grid ?? []
  const set = (next: Seat[]) => onChange({ ...plan, grid: next })
  const change = (i: number, patch: Partial<Seat>) => set(grid.map((s, j) => (j === i ? { ...s, ...patch } : s)))
  const number = (v: string) => Math.trunc(Number(v)) || 0
  return (
    <div className="flex flex-col gap-3">
      <p className="text-sm text-muted">{acc ? t('weekend:gridHintAcc') : t('weekend:gridHint')}</p>
      <ol className="flex flex-col gap-2">
        {grid.map((s, i) => {
          const car = info.cars.find((c) => c.id === s.model)
          const n = i + 1
          const models = info.cars.map((c) => ({ value: c.id, label: c.name || c.id }))
          if (acc) models.unshift({ value: '', label: t('weekend:anyCar') })
          else if (!car) models.unshift({ value: s.model, label: s.model || t('weekend:chooseACar') })
          const skins = (car?.skins ?? []).map((x) => ({ value: x, label: x }))
          if (s.skin && !car?.skins.includes(s.skin)) skins.push({ value: s.skin, label: s.skin })
          const who = s.driverName || (s.guid ? s.guid : t('weekend:anyone'))
          return (
            <li key={i} className="rounded-lg border border-border">
              <details open={acc && !s.guid}>
                <summary className="flex min-h-12 cursor-pointer items-center gap-3 px-3 py-2 text-sm">
                  <span className="w-6 shrink-0 text-right text-muted tabular-nums">{n}</span>
                  <span className="min-w-0 grow">
                    <span className="block font-medium break-words">
                      {car ? car.name || car.id : s.model || t('weekend:anyCar')}
                    </span>
                    <span className="text-muted">{who}</span>
                  </span>
                </summary>
                <div className="grid grid-cols-1 gap-3 border-t border-border p-3 sm:grid-cols-2">
                  <Field
                    label={t('weekend:driver')}
                    value={s.driverName ?? ''}
                    maxLength={100}
                    onChange={(e) => change(i, { driverName: e.target.value })}
                  />
                  <Field
                    label={t('weekend:steamId')}
                    hint={acc ? t('weekend:steamIdHint') : t('weekend:steamIdOptional')}
                    inputMode="numeric"
                    value={s.guid ?? ''}
                    onChange={(e) => change(i, { guid: e.target.value.replace(acc ? /\D/g : /[^0-9;]/g, '') })}
                  />
                  <SelectField
                    label={t('weekend:car')}
                    value={s.model}
                    options={models}
                    onChange={(e) => change(i, { model: e.target.value, skin: '' })}
                  />
                  {acc ? (
                    <Field
                      label={t('weekend:raceNumber')}
                      hint={t('weekend:raceNumberHint')}
                      type="number"
                      min={0}
                      max={998}
                      value={s.number ?? 0}
                      onChange={(e) => change(i, { number: number(e.target.value) })}
                    />
                  ) : (
                    <SelectField
                      label={t('weekend:skin')}
                      value={s.skin ?? ''}
                      options={[{ value: '', label: t('weekend:anySkin') }, ...skins]}
                      onChange={(e) => change(i, { skin: e.target.value })}
                    />
                  )}
                  <Field
                    label={t('weekend:ballast')}
                    hint={t('weekend:ballastHint')}
                    type="number"
                    min={0}
                    max={acc ? 40 : 1000}
                    value={s.ballast ?? 0}
                    onChange={(e) => change(i, { ballast: number(e.target.value) })}
                  />
                  <Field
                    label={t('weekend:restrictor')}
                    hint={t('weekend:restrictorHint')}
                    type="number"
                    min={0}
                    max={acc ? 20 : 100}
                    value={s.restrictor ?? 0}
                    onChange={(e) => change(i, { restrictor: number(e.target.value) })}
                  />
                  <div className="flex flex-wrap gap-2 sm:col-span-2">
                    {!acc && (
                      <Button
                        variant="secondary"
                        icon={<Copy className="size-4" />}
                        onClick={() => set([...grid.slice(0, n), { ...s, guid: '', driverName: '' }, ...grid.slice(n)])}
                      >
                        {t('weekend:copySeat')}
                      </Button>
                    )}
                    <Button
                      variant="secondary"
                      icon={<Trash2 className="size-4" />}
                      onClick={() => set(grid.filter((_, j) => j !== i))}
                    >
                      {t('weekend:removeSeat', { n })}
                    </Button>
                  </div>
                </div>
              </details>
            </li>
          )
        })}
      </ol>
      <div>
        <Button
          variant="secondary"
          icon={<Plus className="size-4" />}
          onClick={() =>
            set([...grid, { ...emptySeat, model: acc ? '' : (grid.at(-1)?.model ?? info.cars[0]?.id ?? '') }])
          }
        >
          {acc ? t('weekend:addADriver') : t('weekend:addASeat')}
        </Button>
      </div>
    </div>
  )
}
