// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { useParams } from '@tanstack/react-router'
import clsx from 'clsx'
import { CalendarClock, Pencil, Play, Plus, Square, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { instanceQuery, type Instance } from '../../api/instances'
import {
  bodyOf,
  schedulePreviewQuery,
  schedulesQuery,
  useScheduleOps,
  type Schedule,
  type ScheduleBody,
} from '../../api/schedules'
import { ConfirmDialog, Dialog } from '../../components/Dialog'
import { SelectField, Toggle } from '../../components/forms'
import { Alert, Button, Card, CardTitle, Field, Spinner } from '../../components/ui'
import { can, type Perm } from '../../lib/permissions'
import {
  actionLabels,
  actionPerm,
  canWarn,
  describeCron,
  fromCron,
  hourSteps,
  toCron,
  weekdays,
  type TaskAction,
  type When,
} from '../../lib/schedule'
import { t } from '../../lib/i18n'

const resultTone: Record<string, string> = {
  ok: 'text-ok',
  skipped: 'text-muted',
  failed: 'text-danger',
  running: 'text-accent',
}

/** A time as the server's clock shows it, so it matches the schedule. */
function when(iso: string, timeZone?: string): string {
  const opts: Intl.DateTimeFormatOptions = {
    weekday: 'short',
    day: 'numeric',
    month: 'short',
    hour: '2-digit',
    minute: '2-digit',
  }
  try {
    return new Date(iso).toLocaleString(undefined, { ...opts, timeZone })
  } catch {
    // Not a zone the browser knows, such as "CET (UTC+01:00)".
    return new Date(iso).toLocaleString(undefined, opts)
  }
}

/** Tasks that run on their own: nightly restarts, backups, updates. */
export function ScheduleTab() {
  const { id } = useParams({ from: '/app/instances/$id' })
  const { data: inst } = useQuery(instanceQuery(id))
  const list = useQuery(schedulesQuery(id))
  const ops = useScheduleOps(id)
  const [editing, setEditing] = useState<Schedule | 'new' | null>(null)
  const [deleting, setDeleting] = useState<Schedule | null>(null)
  if (!inst) return null
  const allowed = (a: TaskAction) => can(inst, actionPerm[a] as Perm)

  return (
    <div className="flex flex-col gap-4">
      <Card>
        <CardTitle
          action={
            <Button icon={<Plus className="size-4" />} onClick={() => setEditing('new')}>
              {t('schedule:addTask')}
            </Button>
          }
        >
          {t('schedule:scheduledTasks')}
        </CardTitle>
        <p className="text-sm text-muted">
          {t('schedule:tasksRunByThemselvesAt')}
          {list.data && <>{t('schedule:timesAreInTheServers', { timeZone: list.data.timeZone })}</>}
        </p>
      </Card>

      {list.isPending ? (
        <Spinner label={t('schedule:loadingTasks')} />
      ) : list.error ? (
        <Alert tone="critical">{list.error.message}</Alert>
      ) : list.data.schedules.length === 0 ? (
        <Card>
          <p className="text-sm text-muted">{t('schedule:noTasksYetAGood')}</p>
        </Card>
      ) : (
        <ul className="flex flex-col gap-2" aria-label={t('schedule:scheduledTasks')}>
          {list.data.schedules.map((s) => {
            const mine = allowed(s.action)
            return (
              <li
                key={s.id}
                className={clsx('rounded-xl border border-border bg-surface p-3', !s.enabled && 'opacity-75')}
              >
                <div className="flex flex-wrap items-start justify-between gap-2">
                  <div className="min-w-0">
                    <p className="font-medium">
                      {s.name}
                      {!s.enabled && <span className="ml-2 text-xs font-normal text-muted">{t('schedule:off')}</span>}
                    </p>
                    <p className="text-sm">
                      {actionLabels[s.action]}
                      {s.action === 'command' && <code className="ml-1 rounded bg-surface-2 px-1">{s.command}</code>}
                    </p>
                    <p className="flex items-center gap-1 text-sm text-muted">
                      <CalendarClock className="size-4 shrink-0" aria-hidden />
                      {describeCron(s.cron)}
                      {s.warnMinutes > 0 && ' ' + t('schedule:warnsMinBefore', { warnMinutes: s.warnMinutes })}
                      {s.onlyWhenEmpty && ' ' + t('schedule:onlyWhenNobodyIsOnline')}
                    </p>
                    {s.enabled && s.nextRuns[0] && (
                      <p className="text-sm text-muted">
                        {t('schedule:next', { value: when(s.nextRuns[0], list.data.timeZone) })}
                      </p>
                    )}
                    {s.running ? (
                      <p className="text-sm text-accent">{t('schedule:runningNow')}</p>
                    ) : (
                      s.lastRunAt && (
                        <p className={clsx('text-sm', resultTone[s.lastResult ?? ''] ?? 'text-muted')}>
                          {t('schedule:lastRun', {
                            lastRunAt: when(s.lastRunAt, list.data.timeZone),
                            lastMessage: s.lastMessage || s.lastResult,
                          })}
                        </p>
                      )
                    )}
                  </div>
                </div>
                {mine && (
                  <div className="mt-2 flex flex-wrap gap-2">
                    {s.running ? (
                      <Button
                        variant="secondary"
                        icon={<Square className="size-4" />}
                        onClick={() => ops.cancel.mutate(s.id)}
                      >
                        {t('schedule:cancelRun')}
                      </Button>
                    ) : (
                      <Button
                        variant="secondary"
                        icon={<Play className="size-4" />}
                        onClick={() => ops.run.mutate(s.id)}
                        loading={ops.run.isPending && ops.run.variables === s.id}
                      >
                        {t('schedule:runNow')}
                      </Button>
                    )}
                    <Button variant="ghost" icon={<Pencil className="size-4" />} onClick={() => setEditing(s)}>
                      {t('schedule:edit')}
                    </Button>
                    <Button
                      variant="ghost"
                      icon={<Trash2 className="size-4" />}
                      onClick={() => {
                        ops.remove.reset()
                        setDeleting(s)
                      }}
                    >
                      {t('schedule:delete')}
                    </Button>
                  </div>
                )}
              </li>
            )
          })}
        </ul>
      )}
      {(ops.run.error || ops.cancel.error) && (
        <Alert tone="critical">{(ops.run.error ?? ops.cancel.error)!.message}</Alert>
      )}

      {editing && list.data && (
        <TaskDialog
          id={id}
          inst={inst}
          task={editing === 'new' ? null : editing}
          canWarnPlayers={list.data.canWarn}
          allowed={allowed}
          onClose={() => setEditing(null)}
        />
      )}
      <ConfirmDialog
        open={deleting !== null}
        onClose={() => setDeleting(null)}
        onConfirm={() => deleting && ops.remove.mutate(deleting.id, { onSuccess: () => setDeleting(null) })}
        title={t('schedule:deleteTask')}
        confirmLabel={t('schedule:delete')}
        danger
        pending={ops.remove.isPending}
        error={ops.remove.error?.message}
      >
        <p>{t('schedule:willNoLongerRunA', { name: deleting?.name })}</p>
      </ConfirmDialog>
    </div>
  )
}

const actionOrder: TaskAction[] = ['restart', 'backup', 'update', 'update-check', 'command', 'stop', 'start']

function TaskDialog({
  id,
  inst,
  task,
  canWarnPlayers,
  allowed,
  onClose,
}: {
  id: string
  inst: Instance
  task: Schedule | null
  canWarnPlayers: boolean
  allowed: (a: TaskAction) => boolean
  onClose: () => void
}) {
  const ops = useScheduleOps(id)
  const firstAllowed = actionOrder.find(allowed) ?? 'restart'
  const [body, setBody] = useState<ScheduleBody>(
    task
      ? bodyOf(task)
      : {
          name: '',
          cron: '0 4 * * *',
          action: firstAllowed,
          command: '',
          warnMinutes: 5,
          onlyWhenEmpty: false,
          enabled: true,
        },
  )
  const [w, setW] = useState<When>(() => fromCron(body.cron))
  const [touched, setTouched] = useState(false)
  const cron = toCron(w)
  const preview = useQuery(schedulePreviewQuery(cron))
  const set = (patch: Partial<ScheduleBody>) => setBody((b) => ({ ...b, ...patch }))
  const action = body.action as TaskAction
  const mutation = task ? ops.update : ops.create

  const nameError = touched && !body.name.trim() ? t('schedule:giveTheTaskAName') : undefined
  const commandError =
    touched && action === 'command' && !body.command?.trim() ? t('schedule:typeTheCommandToSend') : undefined
  const cronError = cron === '' ? t('schedule:pickAValidTime') : preview.error ? preview.error.message : undefined
  const save = () => {
    setTouched(true)
    if (!body.name.trim() || (action === 'command' && !body.command?.trim()) || cronError) return
    const b: ScheduleBody = { ...body, cron, warnMinutes: canWarn(action) ? body.warnMinutes : 0 }
    if (task) ops.update.mutate({ scheduleId: task.id, body: b }, { onSuccess: onClose })
    else ops.create.mutate(b, { onSuccess: onClose })
  }

  return (
    <Dialog
      open
      onClose={onClose}
      title={task ? t('schedule:editTask') : t('schedule:addTask')}
      footer={
        <>
          <Button variant="secondary" onClick={onClose}>
            {t('schedule:cancel')}
          </Button>
          <Button onClick={save} loading={mutation.isPending}>
            {t('schedule:save')}
          </Button>
        </>
      }
    >
      <form
        className="flex flex-col gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          save()
        }}
      >
        <SelectField
          label={t('schedule:whatToDo')}
          value={action}
          onChange={(e) => set({ action: e.target.value as TaskAction })}
          options={actionOrder.filter(allowed).map((a) => ({ value: a, label: actionLabels[a] }))}
        />
        {action === 'command' && (
          <Field
            label={t('schedule:command')}
            hint={t('schedule:typedIntoTheServerConsole')}
            value={body.command ?? ''}
            onChange={(e) => set({ command: e.target.value })}
            error={commandError}
            autoComplete="off"
          />
        )}
        {action === 'update' && <p className="text-sm text-muted">{t('schedule:onlyRunsWhenANewer')}</p>}
        <Field
          label={t('schedule:name')}
          placeholder={actionLabels[action]}
          value={body.name}
          maxLength={60}
          onChange={(e) => set({ name: e.target.value })}
          error={nameError}
        />

        <fieldset className="flex flex-col gap-3">
          <legend className="mb-1 text-sm font-medium">{t('schedule:when')}</legend>
          <SelectField
            label={t('schedule:howOften')}
            value={w.kind}
            onChange={(e) => {
              const k = e.target.value as When['kind']
              const time = 'time' in w ? w.time : '04:00'
              setW(
                k === 'daily'
                  ? { kind: 'daily', time }
                  : k === 'weekly'
                    ? { kind: 'weekly', day: 1, time }
                    : k === 'hours'
                      ? { kind: 'hours', every: 6 }
                      : { kind: 'custom', cron: cron || '0 4 * * *' },
              )
            }}
            options={[
              { value: 'daily', label: t('schedule:everyDay') },
              { value: 'weekly', label: t('schedule:everyWeek') },
              { value: 'hours', label: t('schedule:everyFewHours') },
              { value: 'custom', label: t('schedule:customCron') },
            ]}
          />
          {w.kind === 'weekly' && (
            <SelectField
              label={t('schedule:day')}
              value={String(w.day)}
              onChange={(e) => setW({ ...w, day: Number(e.target.value) })}
              options={weekdays.map((d, i) => ({ value: String(i), label: d }))}
            />
          )}
          {(w.kind === 'daily' || w.kind === 'weekly') && (
            <Field
              label={t('schedule:time')}
              type="time"
              value={w.time}
              onChange={(e) => setW({ ...w, time: e.target.value })}
            />
          )}
          {w.kind === 'hours' && (
            <SelectField
              label={t('schedule:every')}
              value={String(w.every)}
              onChange={(e) => setW({ kind: 'hours', every: Number(e.target.value) })}
              options={hourSteps.map((h) => ({
                value: String(h),
                label: h === 1 ? '1 hour' : t('schedule:hours', { h }),
              }))}
            />
          )}
          {w.kind === 'custom' && (
            <Field
              label={t('schedule:cronExpression')}
              hint={t('schedule:fiveFieldsMinuteHourDay')}
              value={w.cron}
              onChange={(e) => setW({ kind: 'custom', cron: e.target.value })}
              autoComplete="off"
              spellCheck={false}
            />
          )}
          {cronError ? (
            <p className="text-sm text-danger">{cronError}</p>
          ) : (
            preview.data && (
              <p className="text-sm text-muted">
                {t('schedule:next2', {
                  value: preview.data.nextRuns.map((item) => when(item, preview.data.timeZone)).join(' · '),
                  timeZone: preview.data.timeZone,
                })}
              </p>
            )
          )}
        </fieldset>

        {canWarn(action) && (
          <SelectField
            label={t('schedule:warnPlayersBefore')}
            value={String(body.warnMinutes ?? 0)}
            disabled={!canWarnPlayers}
            hint={
              canWarnPlayers
                ? t('schedule:messagesInTheGameChat')
                : t('schedule:hasNoWayToMessage', { templateName: inst.templateName })
            }
            onChange={(e) => set({ warnMinutes: Number(e.target.value) })}
            options={[0, 1, 5, 10, 15, 30, 60].map((m) => ({
              value: String(m),
              label: m === 0 ? t('schedule:noWarning') : t('schedule:minutes', { m, count: m }),
            }))}
          />
        )}
        {action !== 'start' && action !== 'update-check' && (
          <Toggle
            label={t('schedule:onlyWhenNobodyIsOnline2')}
            hint={t('schedule:skipsTheRunWhilePlayers')}
            checked={Boolean(body.onlyWhenEmpty)}
            onChange={(v) => set({ onlyWhenEmpty: v })}
          />
        )}
        <Toggle label={t('schedule:turnedOn')} checked={body.enabled} onChange={(v) => set({ enabled: v })} />
        {mutation.error && <Alert tone="critical">{mutation.error.message}</Alert>}
        <button type="submit" hidden />
      </form>
    </Dialog>
  )
}
