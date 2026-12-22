// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import clsx from 'clsx'
import { Fragment, useId, type ReactNode, type SelectHTMLAttributes } from 'react'
import type { Setting } from '../api/instances'
import { steamAccountsQuery } from '../api/steam'

const control =
  'min-h-11 w-full rounded-lg border bg-surface px-3 text-base text-fg focus:border-accent focus:outline-none'

function Wrap({
  id,
  label,
  hint,
  error,
  children,
}: {
  id: string
  label: ReactNode
  hint?: ReactNode
  error?: string
  children: ReactNode
}) {
  return (
    <div className="flex flex-col gap-1.5">
      <label htmlFor={id} className="text-sm font-medium">
        {label}
      </label>
      {children}
      {(error || hint) && (
        <p id={`${id}-hint`} className={clsx('text-sm', error ? 'text-danger' : 'text-muted')}>
          {error || hint}
        </p>
      )}
    </div>
  )
}

export interface SelectFieldProps extends SelectHTMLAttributes<HTMLSelectElement> {
  label: ReactNode
  hint?: ReactNode
  error?: string
  options: { value: string; label: string }[]
}

export { Wrap as FieldWrap, control as controlClass }

export function SelectField({ label, hint, error, options, className, id, ...rest }: SelectFieldProps) {
  const auto = useId()
  const fid = id ?? auto
  return (
    <Wrap id={fid} label={label} hint={hint} error={error}>
      <select
        id={fid}
        aria-invalid={error ? true : undefined}
        aria-describedby={hint || error ? `${fid}-hint` : undefined}
        className={clsx(control, error ? 'border-danger' : 'border-border', className)}
        {...rest}
      >
        {options.map((o) => (
          <option key={o.value} value={o.value}>
            {o.label}
          </option>
        ))}
      </select>
    </Wrap>
  )
}

/** A labelled on/off switch. */
export function Toggle({
  label,
  hint,
  checked,
  onChange,
  disabled,
}: {
  label: ReactNode
  hint?: ReactNode
  checked: boolean
  onChange: (v: boolean) => void
  disabled?: boolean
}) {
  const id = useId()
  return (
    <div className="flex items-start justify-between gap-4">
      <div className="min-w-0">
        <label htmlFor={id} className="text-sm font-medium">
          {label}
        </label>
        {hint && (
          <p id={`${id}-hint`} className="text-sm text-muted">
            {hint}
          </p>
        )}
      </div>
      <button
        id={id}
        type="button"
        role="switch"
        aria-checked={checked}
        aria-describedby={hint ? `${id}-hint` : undefined}
        disabled={disabled}
        onClick={() => onChange(!checked)}
        className={clsx(
          'relative mt-0.5 inline-flex h-7 w-12 shrink-0 items-center rounded-full transition disabled:opacity-60',
          checked ? 'bg-accent' : 'bg-border',
        )}
      >
        <span
          className={clsx(
            'inline-block size-5 rounded-full bg-white shadow transition-transform',
            checked ? 'translate-x-6' : 'translate-x-1',
          )}
        />
      </button>
    </div>
  )
}

/** The recommended value in words, or '' when there is none. */
function recommendedText(s: Setting): string {
  const v = s.recommended
  if (v === undefined || v === null || v === '') return ''
  if (typeof v === 'boolean') return v ? 'on' : 'off'
  const label = (x: unknown) => s.options?.find((o) => o.value === String(x))?.label ?? String(x)
  return Array.isArray(v) ? v.map(label).join(', ') : label(v)
}

/** One template setting as a form control. */
export function SettingInput({
  setting: s,
  value,
  onChange,
  error,
  extraHint,
  disabled,
}: {
  setting: Setting
  value: unknown
  onChange: (v: unknown) => void
  error?: string
  extraHint?: ReactNode
  disabled?: boolean
}) {
  const id = useId()
  const rec = recommendedText(s)
  const hint =
    s.help || extraHint || rec ? (
      <>
        {[s.help, extraHint].filter(Boolean).map((part, i) => (
          <Fragment key={i}>
            {i > 0 && ' '}
            {part}
          </Fragment>
        ))}
        {rec && (
          <span className="block">
            Recommended: {rec}.
            {!disabled && String(value) !== String(s.recommended) && (
              <button
                type="button"
                className="ml-2 font-medium text-accent underline"
                aria-label={`Use the recommended value for ${s.label}`}
                onClick={() => onChange(s.recommended)}
              >
                Use it
              </button>
            )}
          </span>
        )}
      </>
    ) : undefined
  if (s.type === 'bool') {
    return <Toggle label={s.label} hint={hint} checked={value === true} onChange={onChange} disabled={disabled} />
  }
  if (s.type === 'enum') {
    return (
      <SelectField
        label={s.label}
        hint={hint}
        error={error}
        value={String(value ?? '')}
        onChange={(e) => onChange(e.target.value)}
        options={(s.options ?? []).map((o) => ({ value: o.value, label: o.label || o.value }))}
        disabled={disabled}
      />
    )
  }
  if (s.type === 'multiselect') {
    return <MultiSelect setting={s} hint={hint} error={error} value={value} onChange={onChange} disabled={disabled} />
  }
  if (s.type === 'steamAccount') {
    return (
      <SteamAccountSelect setting={s} hint={hint} error={error} value={value} onChange={onChange} disabled={disabled} />
    )
  }
  const common = {
    id,
    disabled,
    'aria-invalid': error ? true : undefined,
    'aria-describedby': hint || error ? `${id}-hint` : undefined,
    className: clsx(control, error ? 'border-danger' : 'border-border'),
  }
  if (s.type === 'text') {
    return (
      <Wrap id={id} label={s.label} hint={hint} error={error}>
        <textarea
          {...common}
          rows={4}
          className={clsx(common.className, 'py-2 font-mono text-sm')}
          value={String(value ?? '')}
          onChange={(e) => onChange(e.target.value)}
        />
      </Wrap>
    )
  }
  if (s.type === 'secret') {
    return (
      <Wrap id={id} label={s.label} hint={hint} error={error}>
        <input
          {...common}
          type="password"
          value={String(value ?? '')}
          // A saved value is never sent back, only dots. Typing replaces it.
          onFocus={(e) => e.target.select()}
          onChange={(e) => onChange(e.target.value.replaceAll('•', ''))}
          autoComplete="new-password"
          spellCheck={false}
        />
      </Wrap>
    )
  }
  const list = s.suggestions ?? []
  const listId = list.length ? `${id}-list` : undefined
  return (
    <Wrap id={id} label={s.label} hint={hint} error={error}>
      <input
        {...common}
        type={s.type === 'int' || s.type === 'float' ? 'number' : 'text'}
        inputMode={s.type === 'int' ? 'numeric' : s.type === 'float' ? 'decimal' : undefined}
        step={s.type === 'float' ? 'any' : undefined}
        min={s.min ?? undefined}
        max={s.max ?? undefined}
        list={listId}
        value={value === undefined || value === null ? '' : String(value)}
        onChange={(e) => onChange(e.target.value)}
        autoComplete="off"
        spellCheck={false}
      />
      {listId && (
        <datalist id={listId}>
          {list.map((o) => (
            <option key={o.value} value={o.value}>
              {o.label}
            </option>
          ))}
        </datalist>
      )}
    </Wrap>
  )
}

interface ChoiceProps {
  setting: Setting
  hint?: ReactNode
  error?: string
  value: unknown
  onChange: (v: unknown) => void
  disabled?: boolean
}

/** A list of checkboxes; the value is the ticked options, in option order. */
function MultiSelect({ setting: s, hint, error, value, onChange, disabled }: ChoiceProps) {
  const id = useId()
  const picked = new Set(Array.isArray(value) ? value.map(String) : [])
  const toggle = (v: string) => {
    const next = new Set(picked)
    if (next.has(v)) next.delete(v)
    else next.add(v)
    onChange((s.options ?? []).map((o) => o.value).filter((o) => next.has(o)))
  }
  return (
    <fieldset className="flex flex-col gap-1.5" aria-describedby={hint || error ? `${id}-hint` : undefined}>
      <legend className="mb-1.5 text-sm font-medium">{s.label}</legend>
      <div className="flex flex-wrap gap-2">
        {(s.options ?? []).map((o) => (
          <label
            key={o.value}
            className={clsx(
              'flex min-h-11 cursor-pointer items-center gap-2 rounded-lg border px-3 text-sm',
              picked.has(o.value) ? 'border-accent bg-accent/10' : 'border-border',
              disabled && 'cursor-not-allowed opacity-60',
            )}
          >
            <input
              type="checkbox"
              className="size-4 accent-[var(--hk-accent)]"
              checked={picked.has(o.value)}
              onChange={() => toggle(o.value)}
              disabled={disabled}
            />
            {o.label || o.value}
          </label>
        ))}
      </div>
      {(error || hint) && (
        <p id={`${id}-hint`} className={clsx('text-sm', error ? 'text-danger' : 'text-muted')}>
          {error || hint}
        </p>
      )}
    </fieldset>
  )
}

/** Chooses one of the Steam accounts saved on the Steam accounts page. */
function SteamAccountSelect({ setting: s, hint, error, value, onChange, disabled }: ChoiceProps) {
  const { data, error: loadError } = useQuery(steamAccountsQuery)
  const current = String(value ?? '')
  const options = [{ value: '', label: 'None' }, ...(data ?? []).map((a) => ({ value: a.id, label: a.username }))]
  if (current && !options.some((o) => o.value === current)) {
    options.push({ value: current, label: 'A removed account' })
  }
  const note =
    data && data.length === 0
      ? 'No Steam account is saved yet: an admin adds one on the Steam accounts page.'
      : loadError
        ? `Could not load the Steam accounts: ${loadError.message}`
        : undefined
  return (
    <SelectField
      label={s.label}
      hint={
        hint || note ? (
          <>
            {hint}
            {hint && note ? ' ' : null}
            {note}
          </>
        ) : undefined
      }
      error={error}
      value={current}
      onChange={(e) => onChange(e.target.value)}
      options={options}
      disabled={disabled}
    />
  )
}
