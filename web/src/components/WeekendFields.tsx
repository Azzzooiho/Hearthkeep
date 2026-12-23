// SPDX-License-Identifier: AGPL-3.0-or-later
import { useId } from 'react'
import type { Plan, WeekendField } from '../api/racing'
import { known, t } from '../lib/i18n'
import { FieldWrap, SelectField, Toggle } from './forms'
import { Field } from './ui'

/** The words for an option. */
const optionName = (field: string, value: string) => {
  const key = `weekend:option_${field}_${value}`
  return known(key) ? t(key) : value
}

/** The hours and speeds of a session that is left out do not matter. */
const belongsTo = (key: string) => /^(practice|qualify|race)_(hour|speed)$/.exec(key)?.[1]

/** The options of one step, with the rarely needed ones folded away. */
export function WeekendFields({
  fields,
  step,
  plan,
  onChange,
}: {
  fields: WeekendField[]
  step: string
  plan: Plan
  onChange: (key: string, value: string) => void
}) {
  const mine = fields.filter((f) => {
    const session = belongsTo(f.key)
    return f.step === step && (!session || plan.values[`${session}_minutes`] !== '0')
  })
  const inputs = (more: boolean) =>
    mine
      .filter((f) => f.more === more)
      .map((f) => (
        <WeekendInput key={f.key} field={f} value={plan.values[f.key] ?? ''} onChange={(v) => onChange(f.key, v)} />
      ))
  const hidden = inputs(true)
  return (
    <div className="flex flex-col gap-4">
      <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">{inputs(false)}</div>
      {hidden.length > 0 && (
        <details className="rounded-lg border border-border px-3">
          <summary className="min-h-11 cursor-pointer py-2.5 text-sm font-medium">{t('weekend:moreOptions')}</summary>
          <div className="grid grid-cols-1 gap-4 pt-1 pb-4 sm:grid-cols-2">{hidden}</div>
        </details>
      )}
    </div>
  )
}

function WeekendInput({
  field: f,
  value,
  onChange,
}: {
  field: WeekendField
  value: string
  onChange: (v: string) => void
}) {
  const id = useId()
  const label = t(`weekend:field_${f.key}`)
  const help = `weekend:help_${f.key}`
  const hint = known(help) ? t(help) : undefined
  if (f.kind === 'bool') {
    return <Toggle label={label} hint={hint} checked={value === 'true'} onChange={(v) => onChange(String(v))} />
  }
  if (f.kind === 'choice') {
    const options = f.options.includes(value) || !value ? f.options : [value, ...f.options]
    return (
      <SelectField
        label={label}
        hint={hint}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        options={options.map((o) => ({ value: o, label: optionName(f.key, o) }))}
      />
    )
  }
  if (f.kind === 'float') {
    const percent = Math.round(Number(value) * 100) || 0
    return (
      <FieldWrap id={id} label={label} hint={hint}>
        <div className="flex min-h-11 items-center gap-3">
          <input
            id={id}
            type="range"
            min={f.min * 100}
            max={f.max * 100}
            step={5}
            value={percent}
            aria-valuetext={`${percent}%`}
            onChange={(e) => onChange(String(Number(e.target.value) / 100))}
            className="w-full accent-[var(--hk-accent)]"
          />
          <output htmlFor={id} className="w-12 text-right text-sm tabular-nums">
            {percent}%
          </output>
        </div>
      </FieldWrap>
    )
  }
  const time = f.kind === 'time'
  const clock = (m: number) => `${String(Math.floor(m / 60)).padStart(2, '0')}:${String(m % 60).padStart(2, '0')}`
  const bad = time
    ? value < clock(f.min) || value > clock(f.max)
    : !/^-?\d+$/.test(value) || Number(value) < f.min || Number(value) > f.max
  const limits = { min: time ? clock(f.min) : f.min, max: time ? clock(f.max) : f.max }
  return (
    <Field
      label={label}
      hint={hint}
      error={bad ? t('weekend:between', limits) : undefined}
      type={time ? 'time' : 'number'}
      inputMode={time || f.min < 0 ? undefined : 'numeric'}
      min={limits.min}
      max={limits.max}
      value={value}
      onChange={(e) => onChange(e.target.value)}
    />
  )
}
