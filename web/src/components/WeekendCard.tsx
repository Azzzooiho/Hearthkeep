// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import clsx from 'clsx'
import { AlertTriangle, ArrowLeft, ArrowRight, Check, CircleAlert, Flag, Save, Trash2 } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { instanceQuery } from '../api/instances'
import {
  useApplyWeekend,
  useDeleteWeekend,
  useSaveWeekend,
  weekendCheckQuery,
  weekendQuery,
  type Issue,
  type Plan,
  type WeekendInfo,
} from '../api/racing'
import { known, t } from '../lib/i18n'
import { can } from '../lib/permissions'
import { setValue, trackLabel } from '../lib/racing'
import { ConfirmDialog, Dialog } from './Dialog'
import { Toggle } from './forms'
import { Alert, Button, Card, CardTitle, Field, Spinner } from './ui'
import { WeekendFields } from './WeekendFields'
import { CarsStep, GridStep, TrackStep } from './WeekendSteps'

const steps = ['track', 'cars', 'sessions', 'weather', 'rules', 'grid', 'review'] as const
type Step = (typeof steps)[number]

/** Plans a race weekend step by step. */
export function WeekendCard({ id }: { id: string }) {
  const q = useQuery(weekendQuery(id))
  return (
    <Card>
      <CardTitle>{t('weekend:title')}</CardTitle>
      {q.isPending ? (
        <Spinner />
      ) : q.error ? (
        <Alert tone="critical" title={t('weekend:couldNotOpen')}>
          {q.error.message}
        </Alert>
      ) : (
        <Builder id={id} info={q.data} />
      )}
    </Card>
  )
}

/** The value, once it has stopped changing for a moment. */
function useSettled<T>(value: T): T {
  const [settled, setSettled] = useState(value)
  useEffect(() => {
    const timer = setTimeout(() => setSettled(value), 350)
    return () => clearTimeout(timer)
  }, [value])
  return settled
}

function Builder({ id, info }: { id: string; info: WeekendInfo }) {
  const [plan, setPlan] = useState<Plan>(info.now)
  const [step, setStep] = useState<Step>('track')
  const [done, setDone] = useState(false)
  const settled = useSettled(plan)
  const check = useQuery(weekendCheckQuery(id, settled))
  const issues = check.data?.issues ?? []
  const body = useRef<HTMLHeadingElement>(null)
  const change = (p: Plan) => {
    setDone(false)
    setPlan(p)
  }
  const go = (s: Step) => {
    setStep(s)
    // The next step starts at its top, for eyes and for screen readers.
    requestAnimationFrame(() => body.current?.focus())
  }
  const at = steps.indexOf(step)
  const stepProps = { info, plan, onChange: change }
  return (
    <div className="flex flex-col gap-5">
      <p className="text-sm text-muted">{t('weekend:intro')}</p>
      <StartFrom id={id} info={info} plan={plan} onChange={change} />
      <nav aria-label={t('weekend:steps')} className="-mx-1 overflow-x-auto px-1 pb-1">
        <ol className="flex gap-1.5">
          {steps.map((s, i) => {
            const mine = issues.filter((x) => (s === 'review' ? false : x.step === s))
            const bad = mine.some((x) => x.blocks)
            return (
              <li key={s} className="shrink-0">
                <button
                  type="button"
                  aria-current={s === step ? 'step' : undefined}
                  onClick={() => go(s)}
                  className={clsx(
                    'flex min-h-11 items-center gap-1.5 rounded-lg border px-3 text-sm',
                    s === step ? 'border-accent bg-accent/10 font-medium' : 'border-border hover:bg-surface-2',
                  )}
                >
                  {i + 1}. {t(`weekend:step_${s}`)}
                  {bad && <CircleAlert className="size-4 text-danger" aria-label={t('weekend:hasProblems')} />}
                </button>
              </li>
            )
          })}
        </ol>
      </nav>
      <section className="flex flex-col gap-4">
        <h3 ref={body} tabIndex={-1} className="text-base font-semibold outline-none">
          {t(`weekend:step_${step}`)}
        </h3>
        {step === 'track' && <TrackStep {...stepProps} />}
        {step === 'cars' && info.game !== 'acc' && <CarsStep {...stepProps} />}
        {step === 'grid' && <GridStep {...stepProps} />}
        {step !== 'track' && step !== 'review' && (
          <WeekendFields
            fields={info.fields}
            step={step}
            plan={plan}
            onChange={(k, v) => change(setValue(plan, k, v))}
          />
        )}
        {step === 'sessions' && info.game === 'assettoserver' && (
          <p className="text-sm text-muted">{t('weekend:noResultFiles')}</p>
        )}
        {step === 'review' ? (
          <Review
            id={id}
            info={info}
            plan={plan}
            issues={issues}
            files={check.data?.files ?? []}
            error={check.error?.message}
            ready={settled === plan && !check.isPlaceholderData && !!check.data && !issues.some((x) => x.blocks)}
            done={done}
            onDone={() => setDone(true)}
            go={go}
          />
        ) : (
          <Issues issues={issues.filter((x) => x.step === step)} />
        )}
      </section>
      <div className="flex justify-between gap-2">
        <Button
          variant="secondary"
          icon={<ArrowLeft className="size-4" />}
          disabled={at === 0}
          onClick={() => go(steps[at - 1]!)}
        >
          {t('weekend:back')}
        </Button>
        {at < steps.length - 1 && (
          <Button variant={'secondary'} onClick={() => go(steps[at + 1]!)}>
            {t('weekend:next', { step: t(`weekend:step_${steps[at + 1]!}`) })}
            <ArrowRight className="size-4" aria-hidden />
          </Button>
        )}
      </div>
    </div>
  )
}

function issueText(i: Issue): string {
  const field = i.values.field
  return t(`weekend:issue_${i.code}`, {
    ...i.values,
    field: field && known(`weekend:field_${field}`) ? t(`weekend:field_${field}`) : field,
  })
}

function Issues({ issues, go }: { issues: Issue[]; go?: (s: Step) => void }) {
  if (!issues.length) return null
  return (
    <ul className="flex flex-col gap-2">
      {issues.map((i, n) => {
        const Icon = i.blocks ? CircleAlert : AlertTriangle
        return (
          <li
            key={`${i.code}${n}`}
            className={clsx(
              'flex items-start gap-3 rounded-lg border p-3 text-sm',
              i.blocks ? 'border-danger/50 bg-danger/10' : 'border-warn/50 bg-warn/10',
            )}
          >
            <Icon className={clsx('mt-0.5 size-4 shrink-0', i.blocks ? 'text-danger' : 'text-warn')} aria-hidden />
            <div className="min-w-0">
              <span>{issueText(i)}</span>{' '}
              {go && (
                <button type="button" className="font-medium text-accent underline" onClick={() => go(i.step as Step)}>
                  {t('weekend:goTo', { step: t(`weekend:step_${i.step}`) })}
                </button>
              )}
            </div>
          </li>
        )
      })}
    </ul>
  )
}

function StartFrom({
  id,
  info,
  plan,
  onChange,
}: {
  id: string
  info: WeekendInfo
  plan: Plan
  onChange: (p: Plan) => void
}) {
  const remove = useDeleteWeekend(id)
  const [removing, setRemoving] = useState<{ id: number; name: string } | null>(null)
  const chip =
    'inline-flex min-h-11 items-center rounded-lg border border-border bg-surface px-3 text-sm hover:border-accent'
  const own = info.saved.filter((s) => s.preset)
  const saved = info.saved.filter((s) => !s.preset)
  const use = (values: Record<string, string>) => onChange({ ...plan, values: { ...plan.values, ...values } })
  const bin = (s: { id: number; name: string }) => (
    <Button
      variant="ghost"
      className="px-3"
      aria-label={t('weekend:deleteSaved', { name: s.name })}
      icon={<Trash2 className="size-4" />}
      onClick={() => setRemoving(s)}
    />
  )
  return (
    <div className="flex flex-col gap-3">
      <div>
        <p className="mb-1.5 text-sm font-medium">{t('weekend:presets')}</p>
        <div className="flex flex-wrap gap-2">
          {info.presets.map((p) => (
            <button key={p.id} type="button" className={chip} onClick={() => use(p.values)}>
              {t(`weekend:preset_${p.id}`)}
            </button>
          ))}
          {own.map((p) => (
            <span key={p.id} className="inline-flex">
              <button type="button" className={chip} onClick={() => use(p.plan.values)}>
                {p.name}
              </button>
              {bin(p)}
            </span>
          ))}
        </div>
        <p className="mt-1.5 text-sm text-muted">{t('weekend:presetsHint')}</p>
      </div>
      {saved.length > 0 && (
        <div>
          <p className="mb-1.5 text-sm font-medium">{t('weekend:savedWeekends')}</p>
          <div className="flex flex-wrap gap-2">
            {saved.map((s) => (
              <span key={s.id} className="inline-flex">
                <button
                  type="button"
                  className={chip}
                  onClick={() => onChange({ ...s.plan, values: { ...info.now.values, ...s.plan.values } })}
                >
                  {s.name}
                </button>
                {bin(s)}
              </span>
            ))}
          </div>
        </div>
      )}
      <ConfirmDialog
        open={!!removing}
        onClose={() => setRemoving(null)}
        onConfirm={() => removing && remove.mutate(removing.id, { onSuccess: () => setRemoving(null) })}
        title={t('weekend:deleteTitle', { name: removing?.name })}
        confirmLabel={t('weekend:deleteIt')}
        danger
        pending={remove.isPending}
        error={remove.error?.message}
      >
        <p>{t('weekend:deleteBody')}</p>
      </ConfirmDialog>
    </div>
  )
}

function Review({
  id,
  info,
  plan,
  issues,
  files,
  error,
  ready,
  done,
  onDone,
  go,
}: {
  id: string
  info: WeekendInfo
  plan: Plan
  issues: Issue[]
  files: { path: string; text: string; changed: boolean }[]
  error?: string
  ready: boolean
  done: boolean
  onDone: () => void
  go: (s: Step) => void
}) {
  const { data: inst } = useQuery(instanceQuery(id))
  const apply = useApplyWeekend(id)
  const [asking, setAsking] = useState(false)
  const [saving, setSaving] = useState(false)
  const running = inst
    ? inst.state !== 'stopped' && inst.state !== 'crashed' && inst.state !== 'sleeping'
    : info.running
  const mayRestart = can(inst, 'power')
  const v = plan.values
  const track = info.tracks.find((x) => x.id === plan.track)
  const minutes = (k: string) => Number(v[k] ?? 0)
  const sessions = [
    minutes('practice_minutes') && t('weekend:practiceOf', { minutes: v.practice_minutes }),
    minutes('qualify_minutes') && t('weekend:qualifyOf', { minutes: v.qualify_minutes }),
    minutes('race_laps') && t('weekend:raceOfLaps', { laps: v.race_laps }),
    minutes('race_minutes') && t('weekend:raceOf', { minutes: v.race_minutes }),
  ].filter(Boolean)
  const slots = info.game === 'acc' ? minutes('car_slots') : (plan.grid ?? []).length
  const booked = (plan.grid ?? []).filter((s) => s.guid).length
  const layout = track?.layouts.find((l) => l.id === (plan.layout ?? ''))
  const facts: [string, string][] = [
    [t('weekend:step_track'), trackLabel(track?.name || plan.track, layout?.name || (plan.layout ?? ''))],
    [t('weekend:step_sessions'), sessions.join(', ')],
    [
      t('weekend:step_grid'),
      [t('weekend:places', { count: slots }), booked ? t('weekend:booked', { count: booked }) : '']
        .filter(Boolean)
        .join(', '),
    ],
  ]
  const run = (restart: boolean) =>
    apply.mutate(
      { weekend: plan, restart },
      {
        onSuccess: () => {
          setAsking(false)
          onDone()
        },
      },
    )
  const changed = files.filter((f) => f.changed)
  return (
    <div className="flex flex-col gap-4">
      <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1.5 text-sm">
        {facts.map(([k, x]) => (
          <div key={k} className="contents">
            <dt className="text-muted">{k}</dt>
            <dd className="font-medium break-words">{x || '–'}</dd>
          </div>
        ))}
      </dl>
      <Issues issues={issues} go={go} />
      {error && <Alert tone="critical">{error}</Alert>}
      {done ? (
        <Alert tone="info" title={t('weekend:isSet')}>
          {running ? t('weekend:isSetRestarting') : t('weekend:isSetStopped')}
        </Alert>
      ) : (
        ready && (
          <p className="flex items-center gap-2 text-sm">
            <Check className="size-4 text-ok" aria-hidden />
            {changed.length ? t('weekend:looksGood') : t('weekend:nothingChanges')}
          </p>
        )
      )}
      {!asking && apply.error && (
        <Alert tone="critical" title={t('weekend:notSet')}>
          {apply.error.message}
        </Alert>
      )}
      <div className="flex flex-wrap gap-2">
        <Button
          icon={<Flag className="size-4" />}
          disabled={!ready || done || (running && !mayRestart)}
          loading={apply.isPending}
          onClick={() => (running ? setAsking(true) : run(false))}
        >
          {t('weekend:useNow')}
        </Button>
        <Button variant="secondary" icon={<Save className="size-4" />} onClick={() => setSaving(true)}>
          {t('weekend:saveForLater')}
        </Button>
      </div>
      {running && !mayRestart && <p className="text-sm text-muted">{t('weekend:needsPower')}</p>}
      {files.length > 0 && (
        <details className="rounded-lg border border-border px-3">
          <summary className="min-h-11 cursor-pointer py-2.5 text-sm font-medium">{t('weekend:advanced')}</summary>
          <div className="flex flex-col gap-3 pb-4">
            <p className="text-sm text-muted">{t('weekend:advancedHint')}</p>
            {files.map((f) => (
              <details key={f.path}>
                <summary className="cursor-pointer py-1 font-mono text-sm break-all">
                  {f.path} <span className="font-sans text-muted">{f.changed ? t('weekend:changes') : ''}</span>
                </summary>
                <pre tabIndex={0} className="max-h-80 overflow-auto rounded-lg bg-surface-2 p-3 text-xs">
                  {f.text}
                </pre>
              </details>
            ))}
          </div>
        </details>
      )}
      <ConfirmDialog
        open={asking}
        onClose={() => setAsking(false)}
        onConfirm={() => run(true)}
        title={t('weekend:restartTitle')}
        confirmLabel={t('weekend:restartNow')}
        danger
        pending={apply.isPending}
        error={apply.error?.message}
      >
        <p>{t('weekend:restartBody', { name: inst?.name })}</p>
        <p>{t('weekend:restartOrSave')}</p>
      </ConfirmDialog>
      {saving && <SaveDialog id={id} plan={plan} onClose={() => setSaving(false)} />}
    </div>
  )
}

function SaveDialog({ id, plan, onClose }: { id: string; plan: Plan; onClose: () => void }) {
  const save = useSaveWeekend(id)
  const [name, setName] = useState('')
  const [preset, setPreset] = useState(false)
  return (
    <Dialog
      open
      onClose={onClose}
      title={t('weekend:saveForLater')}
      footer={
        <>
          <Button variant="secondary" onClick={onClose}>
            {t('dialog:cancel')}
          </Button>
          <Button
            disabled={!name.trim()}
            loading={save.isPending}
            onClick={() => save.mutate({ name: name.trim(), preset, plan }, { onSuccess: onClose })}
          >
            {t('weekend:save')}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-4">
        <Field
          label={t('weekend:name')}
          hint={t('weekend:nameHint')}
          value={name}
          maxLength={100}
          onChange={(e) => setName(e.target.value)}
        />
        <Toggle label={t('weekend:asPreset')} hint={t('weekend:asPresetHint')} checked={preset} onChange={setPreset} />
        {save.error && <Alert tone="critical">{save.error.message}</Alert>}
      </div>
    </Dialog>
  )
}
