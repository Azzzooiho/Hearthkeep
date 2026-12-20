// SPDX-License-Identifier: AGPL-3.0-or-later
// Richer form controls that templates ask for with `editor:`.
import { useQuery } from '@tanstack/react-query'
import clsx from 'clsx'
import { ArrowDown, ArrowUp, ExternalLink, Plus, X } from 'lucide-react'
import { useId, useState, type ComponentProps } from 'react'
import { contentQuery } from '../api/games'
import { ApiError } from '../api/client'
import { curseForgeNamesQuery } from '../api/mods'
import { parseModIds } from '../lib/mods'
import { controlClass, FieldWrap, SelectField, SettingInput } from './forms'
import { Button } from './ui'

type SettingInputProps = ComponentProps<typeof SettingInput>

/**
 * A template setting as a form control, using the template's editor when it
 * names one. instanceId and values let the track pickers read the server's
 * uploaded content and the chosen track; without them they fall back to a
 * text box.
 */
export function SettingControl({
  instanceId,
  values,
  ...props
}: SettingInputProps & { instanceId?: string; values?: Record<string, unknown> }) {
  const s = props.setting
  if (s.editor === 'curseforgeMods') {
    return <CurseForgeModsEditor {...props} />
  }
  if (instanceId && (s.editor === 'track' || s.editor === 'trackLayout')) {
    return <TrackSelect {...props} instanceId={instanceId} values={values ?? {}} />
  }
  return <SettingInput {...props} />
}

/** An ordered list of CurseForge project IDs, with their names when the panel has a key. */
function CurseForgeModsEditor({ setting: s, value, onChange, error, disabled }: SettingInputProps) {
  const id = useId()
  const ids = parseModIds(value)
  const [adding, setAdding] = useState('')
  const [addError, setAddError] = useState('')
  const names = useQuery(curseForgeNamesQuery(ids))
  const byId = new Map((names.data ?? []).map((p) => [p.id, p]))
  const noKey = names.error instanceof ApiError && names.error.status === 422
  const set = (next: string[]) => onChange(next.join(','))
  const move = (i: number, by: number) => {
    const next = [...ids]
    const [x] = next.splice(i, 1) as [string]
    next.splice(i + by, 0, x)
    set(next)
  }
  const add = () => {
    const found = parseModIds(adding.replace(/\s+/g, ','))
    if (found.length === 0) return
    const bad = found.find((x) => !/^[0-9]{1,10}$/.test(x))
    if (bad) {
      setAddError(`"${bad}" is not a project ID. It is a number, shown as "Project ID" on the mod's CurseForge page.`)
      return
    }
    setAddError('')
    setAdding('')
    set([...ids, ...found.filter((x) => !ids.includes(x))])
  }
  return (
    <FieldWrap id={id} label={s.label} hint={s.help} error={error || addError}>
      {ids.length === 0 ? (
        <p className="text-sm text-muted">No mods.</p>
      ) : (
        <ol className="divide-y divide-border rounded-lg border border-border" aria-label={`${s.label}, in load order`}>
          {ids.map((mid, i) => {
            const p = byId.get(mid)
            return (
              <li key={mid} className="flex items-center gap-2 px-3 py-2">
                <span className="w-6 shrink-0 text-right text-sm text-muted">{i + 1}.</span>
                <div className="min-w-0 flex-1">
                  <p className="truncate font-medium">
                    {p ? p.name : `Mod ${mid}`}
                    {p?.pageUrl && (
                      <a
                        href={p.pageUrl}
                        target="_blank"
                        rel="noreferrer noopener"
                        className="ml-1 inline-flex align-middle text-muted hover:text-fg"
                        aria-label={`Open ${p.name} on CurseForge`}
                      >
                        <ExternalLink className="size-3.5" />
                      </a>
                    )}
                  </p>
                  <p className="text-sm text-muted">
                    ID {mid}
                    {names.isSuccess && !p && ' · not found on CurseForge'}
                  </p>
                </div>
                <Button
                  variant="ghost"
                  className="px-2"
                  aria-label={`Move ${p?.name ?? mid} up`}
                  icon={<ArrowUp className="size-4" />}
                  disabled={disabled || i === 0}
                  onClick={() => move(i, -1)}
                />
                <Button
                  variant="ghost"
                  className="px-2"
                  aria-label={`Move ${p?.name ?? mid} down`}
                  icon={<ArrowDown className="size-4" />}
                  disabled={disabled || i === ids.length - 1}
                  onClick={() => move(i, 1)}
                />
                <Button
                  variant="ghost"
                  className="px-2"
                  aria-label={`Remove ${p?.name ?? mid}`}
                  icon={<X className="size-4" />}
                  disabled={disabled}
                  onClick={() => set(ids.filter((x) => x !== mid))}
                />
              </li>
            )
          })}
        </ol>
      )}
      {noKey && ids.length > 0 && (
        <p className="text-sm text-muted">
          Mod names show once an administrator adds a CurseForge key on the Mod sites page. The IDs work without it.
        </p>
      )}
      <div className="flex gap-2">
        <input
          id={id}
          className={clsx(controlClass, 'border-border')}
          inputMode="numeric"
          placeholder="Project ID, e.g. 928708"
          value={adding}
          disabled={disabled}
          onChange={(e) => setAdding(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter') {
              e.preventDefault()
              add()
            }
          }}
          autoComplete="off"
        />
        <Button
          variant="secondary"
          icon={<Plus className="size-4" />}
          onClick={add}
          disabled={disabled || !adding.trim()}
        >
          Add
        </Button>
      </div>
    </FieldWrap>
  )
}

/** A choice of the tracks, or of the chosen track's layouts, uploaded to the server. */
function TrackSelect({
  instanceId,
  values,
  ...props
}: SettingInputProps & { instanceId: string; values: Record<string, unknown> }) {
  const { setting: s, value, onChange, error, disabled } = props
  const content = useQuery(contentQuery(instanceId))
  const tracks = content.data?.tracks ?? []
  if (!content.isSuccess || tracks.length === 0) {
    const hint = content.isSuccess ? 'Upload tracks in the Cars & grid tab to pick them from a list.' : undefined
    return <SettingInput {...props} extraHint={props.extraHint ?? hint} />
  }
  const current = String(value ?? '')
  let options: { value: string; label: string }[]
  if (s.editor === 'track') {
    options = tracks.map((t) => ({ value: t.id, label: t.name && t.name !== t.id ? `${t.name} (${t.id})` : t.id }))
  } else {
    // The layout belongs to the track chosen in the setting named "track".
    const track = tracks.find((t) => t.id === String(values.track ?? ''))
    const layouts = track?.layouts ?? ['']
    options = layouts.map((l) => ({ value: l, label: l === '' ? 'Default layout' : l }))
  }
  if (!options.some((o) => o.value === current)) {
    options = [{ value: current, label: current === '' ? '(none)' : `${current} (not uploaded)` }, ...options]
  }
  return (
    <SelectField
      label={s.label}
      hint={s.help}
      error={error}
      value={current}
      disabled={disabled}
      onChange={(e) => onChange(e.target.value)}
      options={options}
    />
  )
}
