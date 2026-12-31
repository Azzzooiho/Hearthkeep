// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Link, useRouteContext } from '@tanstack/react-router'
import { Check, Undo2 } from 'lucide-react'
import { usePatchInstance, type Instance } from '../api/instances'
import { memoryAdviceQuery, useAnswerMemoryAdvice, type MemoryAdvice } from '../api/memory'
import { formatMemory, formatMiB } from '../lib/format'
import { can } from '../lib/permissions'
import { t } from '../lib/i18n'
import { NeedChart } from './NeedChart'
import { Alert, Button, Card, CardTitle } from './ui'

const guide = 'https://github.com/Azzzooiho/hearthkeep/blob/main/docs/memory.md'

const titles = {
  learning: t('memoryAdvice:titleLearning'),
  fine: t('memoryAdvice:titleFine'),
  lower: t('memoryAdvice:titleLower'),
  raise: t('memoryAdvice:titleRaise'),
  back: t('memoryAdvice:titleBack'),
  full: t('memoryAdvice:titleFull'),
}

/** The suggestion, or why there is none, in one sentence. */
function sentence(a: MemoryAdvice, name: string) {
  const v = { name, need: formatMemory(a.needBytes), from: formatMiB(a.fromMiB), to: formatMiB(a.toMiB) }
  const n = a.evidence.players
  switch (a.state) {
    case 'lower':
      return n
        ? t('memoryAdvice:lowerPlayers', { ...v, players: t('memoryAdvice:countPlayers', { count: n }) })
        : t('memoryAdvice:lower', v)
    case 'raise':
      return t('memoryAdvice:raise', v)
    case 'back':
      return t('memoryAdvice:back', v)
    case 'full':
      return t('memoryAdvice:full', v)
    case 'learning':
      return t('memoryAdvice:learning', v)
    default:
      return a.kind === 'java'
        ? t('memoryAdvice:fine', v)
        : a.kind === 'fixed'
          ? t('memoryAdvice:fineFixed', v)
          : t('memoryAdvice:fineCeiling', v)
  }
}

/** How much memory a server really needs, with the evidence and what to do. */
export function MemoryAdviceCard({ inst }: { inst: Instance }) {
  const { session } = useRouteContext({ from: '/app' })
  const { data: a } = useQuery(memoryAdviceQuery(inst.id))
  const answer = useAnswerMemoryAdvice(inst.id)
  if (!a || !inst.installedAt) return null
  const may = can(inst, 'memory')
  const change = a.toMiB !== a.fromMiB
  const to = formatMiB(a.toMiB)
  const s = a.signs
  const label =
    a.state === 'lower'
      ? t('memoryAdvice:applyLower', { to })
      : a.state === 'back'
        ? t('memoryAdvice:applyBack', { to })
        : t('memoryAdvice:applyRaise', { to })
  return (
    <Card className="lg:col-span-2">
      <CardTitle>{t('memoryAdvice:title')}</CardTitle>
      <div className="grid gap-6 lg:grid-cols-2">
        <div className="flex flex-col gap-3">
          {a.waiting && <Alert>{t('memoryAdvice:waiting', { from: formatMiB(a.fromMiB) })}</Alert>}
          <div>
            <h3 className="font-display text-xl leading-snug">{titles[a.state]}</h3>
            <p className="mt-1 max-w-prose">{sentence(a, inst.name)}</p>
          </div>
          {(a.state === 'raise' || a.state === 'back' || a.state === 'full') && (
            <ul className="flex list-disc flex-col gap-1 pl-5 text-sm">
              {s.outOfMemory > 0 && <li>{t('memoryAdvice:signOut', { count: s.outOfMemory })}</li>}
              {s.tidying > 0 && <li>{t('memoryAdvice:signTidy', { count: s.tidying })}</li>}
              {s.full > 0 && <li>{t('memoryAdvice:signFull', { count: s.full })}</li>}
            </ul>
          )}
          {s.machineShort >= 3 && (
            <Alert tone="warning">
              <p>{t('memoryAdvice:machineShort')}</p>
              {session.user.isAdmin && (
                <Link to="/shelf" className="inline-flex min-h-11 items-center font-medium text-accent">
                  {t('running:seeWhatFits')}
                </Link>
              )}
            </Alert>
          )}
          {(a.state === 'learning' || a.state === 'lower') && <Evidence advice={a} />}
          {may && change && (
            <>
              <div className="flex flex-wrap gap-2">
                <Button
                  loading={answer.isPending && answer.variables.do === 'apply'}
                  onClick={() => answer.mutate({ do: 'apply', toMiB: a.toMiB })}
                >
                  {label}
                </Button>
                {a.state !== 'back' && (
                  <Button
                    variant="secondary"
                    loading={answer.isPending && answer.variables.do === 'keep'}
                    onClick={() => answer.mutate({ do: 'keep', toMiB: a.toMiB })}
                  >
                    {t('memoryAdvice:keep', { from: formatMiB(a.fromMiB) })}
                  </Button>
                )}
              </div>
              <p className="text-sm text-muted">
                {t('memoryAdvice:restart')} {a.state !== 'back' && t('memoryAdvice:keepHint')}
              </p>
            </>
          )}
          {may && !!a.undoMiB && a.state !== 'back' && (
            <Button
              variant="secondary"
              className="w-fit"
              icon={<Undo2 className="size-4" />}
              loading={answer.isPending && answer.variables.do === 'undo'}
              onClick={() => answer.mutate({ do: 'undo' })}
            >
              {t('memoryAdvice:undo', { to: formatMiB(a.undoMiB) })}
            </Button>
          )}
          {answer.error && <Alert tone="critical">{answer.error.message}</Alert>}
          {a.times && <WhenToRun advice={a} inst={inst} />}
          <a
            href={guide}
            target="_blank"
            rel="noreferrer"
            className="inline-flex min-h-11 w-fit items-center text-sm font-medium text-accent"
          >
            {t('memoryAdvice:how')}
          </a>
        </div>
        <NeedChart advice={a} />
      </div>
    </Card>
  )
}

/** What was seen so far, and how much is needed. */
function Evidence({ advice: a }: { advice: MemoryAdvice }) {
  const e = a.evidence
  const sees = e.players != null
  const rows = [
    { key: 'days', label: t('memoryAdvice:days'), n: e.days, goal: a.goals.days },
    sees
      ? { key: 'play', label: t('memoryAdvice:play'), n: Math.floor(e.playedHours), goal: a.goals.playedHours }
      : { key: 'play', label: t('memoryAdvice:ran'), n: Math.floor(e.ranHours), goal: a.goals.ranHours },
  ]
  return (
    <dl className="grid max-w-sm grid-cols-[1fr_auto] gap-x-4 gap-y-2 text-sm">
      {rows.map((r) => (
        <Row
          key={r.key}
          label={r.label}
          done={!a.missing.includes(r.key)}
          text={a.missing.includes(r.key) ? t('memoryAdvice:daysOf', { n: r.n, goal: r.goal }) : String(r.n)}
          part={r.n / r.goal}
        />
      ))}
      {sees && (e.players! > 0 || e.usual > 0) && (
        <Row
          label={t('memoryAdvice:players')}
          done={!a.missing.includes('players')}
          text={
            a.missing.includes('players')
              ? t('memoryAdvice:playersOf', { n: e.players, goal: e.usual })
              : String(e.players)
          }
          part={e.usual ? e.players! / e.usual : 1}
        />
      )}
    </dl>
  )
}

function Row({ label, text, done, part }: { label: string; text: string; done: boolean; part: number }) {
  return (
    <>
      <dt className="flex flex-col gap-1">
        <span className="text-muted">{label}</span>
        <span className="h-1.5 overflow-hidden rounded-full bg-surface-2" aria-hidden>
          <span
            className={done ? 'block h-full rounded-full bg-ok' : 'block h-full rounded-full bg-accent'}
            style={{ width: `${Math.min(100, Math.max(done ? 100 : 2, part * 100))}%` }}
          />
        </span>
      </dt>
      <dd className="flex items-center gap-1 self-end tabular-nums">
        {done && <Check className="size-4 text-ok" role="img" aria-label={t('memoryAdvice:enough')} />}
        {text}
      </dd>
    </>
  )
}

/** For games that need the same memory whatever you set: run them only when someone plays. */
function WhenToRun({ advice: a, inst }: { advice: MemoryAdvice; inst: Instance }) {
  const patch = usePatchInstance(inst.id)
  const w = a.times!
  if (w.ranHours < 10) return null
  const v = { ran: Math.round(w.ranHours), played: Math.round(w.playedHours * 10) / 10 }
  const hour = (h: number) => `${String(h).padStart(2, '0')}:00`
  const wasted = w.playedHours < w.ranHours * 0.6
  return (
    <div className="border-t border-border pt-3 text-sm">
      <h3 className="font-medium">{t('memoryAdvice:timesTitle')}</h3>
      <p className="mt-1 max-w-prose">
        {!w.playedHours
          ? t('memoryAdvice:timesNobody', v)
          : w.fromHour === w.toHour
            ? t('memoryAdvice:timesAllDay', v)
            : t('memoryAdvice:times', { ...v, from: hour(w.fromHour), to: hour(w.toHour) })}{' '}
        {a.stopWhenEmpty ? t('memoryAdvice:timesDone') : wasted && t('memoryAdvice:timesAdvice')}
      </p>
      {wasted && !a.stopWhenEmpty && can(inst, 'instance.manage') && (
        <Button
          variant="secondary"
          className="mt-3"
          loading={patch.isPending}
          onClick={() => patch.mutate({ stopWhenEmpty: 30 })}
        >
          {t('memoryAdvice:timesButton')}
        </Button>
      )}
      {patch.error && <Alert tone="critical">{patch.error.message}</Alert>}
    </div>
  )
}
