// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { useParams } from '@tanstack/react-router'
import { RotateCcw } from 'lucide-react'
import { useId, useState } from 'react'
import { gamerulesQuery, useSetGamerules } from '../../api/gamerules'
import { instanceQuery } from '../../api/instances'
import { Dialog } from '../../components/Dialog'
import { SelectField, Toggle } from '../../components/forms'
import { Alert, Button, Card, CardTitle, Field, Spinner } from '../../components/ui'
import { changesFor, rows, type Row, type Value } from '../../lib/gamerules'
import { t } from '../../lib/i18n'
import { CropsCard } from './CropsCard'

const groups = ['players', 'mobs', 'world', 'drops', 'chat', 'other'] as const
const dimensionNames: Record<string, string> = {
  'minecraft:overworld': t('gamerules:overworld'),
  'minecraft:the_nether': t('gamerules:nether'),
  'minecraft:the_end': t('gamerules:end'),
}
const words = (v: Value) => (typeof v === 'boolean' ? (v ? t('gamerules:on') : t('gamerules:off')) : String(v))

/** Minecraft's game rules, in plain words. */
export function GamerulesTab() {
  const { id } = useParams({ from: '/app/instances/$id' })
  const { data: inst } = useQuery(instanceQuery(id))
  const rules = useQuery(gamerulesQuery(id))
  const set = useSetGamerules(id)
  const [dimension, setDimension] = useState('')
  const [find, setFind] = useState('')
  const [onlyChanged, setOnlyChanged] = useState(false)
  const [resetting, setResetting] = useState(false)

  if (rules.isPending) return <Spinner label={t('gamerules:loading')} />
  if (rules.error) return <Alert tone="critical">{rules.error.message}</Alert>
  const { sets, world } = rules.data
  if (sets.length === 0)
    return (
      <div className="flex flex-col gap-4">
        <Alert tone="info" title={t('gamerules:noWorld')}>
          {t('gamerules:noWorldBody')}
        </Alert>
        <CropsCard id={id} />
      </div>
    )

  const all = rows(sets, dimension)
  const changed = all.filter((r) => r.changed)
  const q = find.trim().toLowerCase()
  const shown = all.filter(
    (r) => (!onlyChanged || r.changed) && (!q || `${r.title} ${r.help} ${r.name}`.toLowerCase().includes(q)),
  )
  const change = (row: Row, v: Value) => set.mutate(changesFor(row, v))
  return (
    <div className="flex flex-col gap-4">
      <Card>
        <CardTitle>{t('gamerules:title')}</CardTitle>
        <p className="text-sm text-muted">{t('gamerules:intro', { world })}</p>
        <p className="mt-1 text-sm text-muted">
          {inst?.state === 'running' ? t('gamerules:live') : t('gamerules:later')}
        </p>
        <div className="mt-4 grid gap-4 sm:grid-cols-2">
          <Field label={t('gamerules:find')} type="search" value={find} onChange={(e) => setFind(e.target.value)} />
          {sets.length > 1 && (
            <SelectField
              label={t('gamerules:where')}
              hint={t('gamerules:whereHint')}
              value={dimension}
              onChange={(e) => setDimension(e.target.value)}
              options={[
                { value: '', label: t('gamerules:everywhere') },
                ...sets.map((s) => ({ value: s.dimension, label: dimensionNames[s.dimension] ?? s.dimension })),
              ]}
            />
          )}
        </div>
        <div className="mt-4 flex flex-wrap items-center justify-between gap-3">
          <Toggle label={t('gamerules:onlyChanged')} checked={onlyChanged} onChange={setOnlyChanged} />
          {changed.length > 0 && (
            <Button
              variant="secondary"
              icon={<RotateCcw className="size-4" aria-hidden />}
              disabled={set.isPending}
              onClick={() => setResetting(true)}
            >
              {t('gamerules:resetAll', { count: changed.length })}
            </Button>
          )}
        </div>
      </Card>
      {set.error && <Alert tone="critical">{set.error.message}</Alert>}
      {shown.length === 0 && q && <p className="text-sm text-muted">{t('gamerules:nothing', { q: find.trim() })}</p>}
      {groups.map((g) => {
        const list = shown.filter((r) => r.group === g)
        if (list.length === 0) return null
        return (
          <Card key={g}>
            <CardTitle>{g === 'other' ? t('gamerules:otherRules') : t(`gamerules:group_${g}`)}</CardTitle>
            {g === 'other' && <p className="mb-2 text-sm text-muted">{t('gamerules:otherHint')}</p>}
            <ul className="divide-y divide-border">
              {list.map((r) => (
                <li key={r.name} className="py-3">
                  <Rule row={r} busy={set.isPending} onChange={(v) => change(r, v)} />
                </li>
              ))}
            </ul>
          </Card>
        )
      })}
      <CropsCard id={id} />
      {resetting && (
        <Dialog open title={t('gamerules:resetTitle')} onClose={() => setResetting(false)}>
          <p className="text-sm">{t('gamerules:resetBody')}</p>
          <ul className="my-3 max-h-60 list-disc overflow-y-auto pl-5 text-sm">
            {changed.map((r) => (
              <li key={r.name}>
                {r.title} ({t('gamerules:standard', { value: words(r.standard!) })})
              </li>
            ))}
          </ul>
          <Button
            loading={set.isPending}
            onClick={() =>
              set.mutate(
                changed.flatMap((r) => changesFor(r, r.standard!)),
                { onSettled: () => setResetting(false) },
              )
            }
          >
            {t('gamerules:resetAll', { count: changed.length })}
          </Button>
        </Dialog>
      )}
    </div>
  )
}

function Rule({ row, busy, onChange }: { row: Row; busy: boolean; onChange: (v: Value) => void }) {
  const hint = (
    <>
      {row.help && <span className="block">{row.help}</span>}
      {row.differs && <span className="block text-warn">{t('gamerules:differs')}</span>}
      <span className="flex flex-wrap items-center gap-x-3 gap-y-1">
        {row.standard !== undefined && <span>{t('gamerules:standard', { value: words(row.standard) })}</span>}
        {row.changed && (
          <span className="rounded-full bg-accent/15 px-2 text-xs text-accent">{t('gamerules:changed')}</span>
        )}
        {row.waiting && (
          <span className="rounded-full bg-warn/15 px-2 text-xs text-warn">{t('gamerules:waiting')}</span>
        )}
      </span>
    </>
  )
  return (
    <div className="flex flex-col gap-1">
      {typeof row.value === 'boolean' ? (
        <Toggle label={row.title} hint={hint} checked={row.value} disabled={busy} onChange={onChange} />
      ) : (
        <NumberRule key={String(row.value)} row={row} value={row.value} hint={hint} busy={busy} onChange={onChange} />
      )}
      {row.changed && (
        <button
          type="button"
          disabled={busy}
          onClick={() => onChange(row.standard!)}
          aria-label={t('gamerules:resetRule', { rule: row.title })}
          className="inline-flex min-h-11 w-fit items-center gap-1 text-sm font-medium text-accent hover:underline"
        >
          <RotateCcw className="size-3.5" aria-hidden /> {t('gamerules:reset')}
        </button>
      )}
    </div>
  )
}

function NumberRule({
  row,
  value,
  hint,
  busy,
  onChange,
}: {
  row: Row
  value: number
  hint: React.ReactNode
  busy: boolean
  onChange: (v: Value) => void
}) {
  const id = useId()
  const [text, setText] = useState(String(value))
  const valid = /^-?\d{1,10}$/.test(text)
  const dirty = text !== String(value)
  return (
    <form
      className="flex items-start justify-between gap-4"
      onSubmit={(e) => {
        e.preventDefault()
        if (valid && dirty) onChange(Number(text))
      }}
    >
      <div className="min-w-0">
        <label htmlFor={id} className="text-sm font-medium">
          {row.title}
        </label>
        <div id={`${id}-hint`} className="text-sm text-muted">
          {hint}
        </div>
      </div>
      <div className="flex shrink-0 flex-col items-end gap-2">
        <input
          id={id}
          inputMode="numeric"
          value={text}
          onChange={(e) => setText(e.target.value.trim())}
          aria-describedby={`${id}-hint`}
          aria-invalid={!valid || undefined}
          className="min-h-11 w-24 rounded-lg border border-border bg-surface px-3 text-right text-base focus:border-accent focus:outline-none"
        />
        {dirty && (
          <Button
            type="submit"
            disabled={!valid}
            loading={busy}
            aria-label={t('gamerules:setRule', { rule: row.title })}
          >
            {t('gamerules:set')}
          </Button>
        )}
      </div>
    </form>
  )
}
