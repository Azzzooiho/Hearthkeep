// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Link, useRouteContext } from '@tanstack/react-router'
import clsx from 'clsx'
import { ChevronDown, CircleAlert, CircleCheck, CircleHelp, TriangleAlert, Undo2 } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import {
  gateQuery,
  safetyQuery,
  useGate,
  useSafety,
  type Gate,
  type SafetyCheck,
  type SafetyFix,
  type SafetyItem,
  type SafetyReport,
  type SafetyStatus,
} from '../api/safety'
import { statusQuery } from '../api/hooks'
import { permissionsQuery } from '../api/users'
import { CopyLine } from '../components/CopyLine'
import { ConfirmDialog } from '../components/Dialog'
import { Toggle } from '../components/forms'
import { GatesPanel } from '../components/Gates'
import { FixDialog, LockDialog, TrialNotice } from '../components/SafetyFixes'
import { SafetyHouse } from '../components/SafetyHouse'
import { Alert, Button, Spinner } from '../components/ui'
import { timeAgo } from '../lib/format'
import { t } from '../lib/i18n'

const marks: Record<SafetyStatus, { Icon: typeof CircleCheck; cls: string }> = {
  ok: { Icon: CircleCheck, cls: 'text-ok' },
  warn: { Icon: TriangleAlert, cls: 'text-warn' },
  bad: { Icon: CircleAlert, cls: 'text-danger' },
  unknown: { Icon: CircleHelp, cls: 'text-muted' },
}
const rank = { bad: 0, warn: 1, unknown: 2, ok: 3 }

/** Admin page: whether anything is open that should not be. */
export function SafetyPage() {
  const { data, error } = useQuery(safetyQuery)
  const { data: gate } = useQuery(gateQuery)
  const [asked, setAsked] = useState<{ fix: SafetyFix; name: string } | null>(null)
  const checks = [...(data?.checks ?? [])].sort((a, b) => rank[a.status] - rank[b.status])
  return (
    <div className="flex flex-col gap-6">
      <div>
        <h1 className="text-3xl leading-tight">{t('safety:title')}</h1>
        <p className="mt-1 max-w-prose text-muted">{t('safety:intro')}</p>
      </div>
      <TrialNotice gate={gate} />
      {data ? (
        <>
          <Result report={data} />
          <GatesPanel />
          <Look report={data} />
          <p className="-mb-3 text-sm text-muted">{t('safety:seeWhatChanges')}</p>
          <ul className="overflow-hidden rounded-xl border border-border bg-surface">
            {checks.map((c) => (
              <Answer key={c.id} check={c} onFix={(fix, name) => setAsked({ fix, name })} />
            ))}
          </ul>
          <DoneList report={data} />
          <section className="max-w-prose">
            <h2 className="text-lg">{t('safety:limitsTitle')}</h2>
            <ul className="mt-2 flex list-disc flex-col gap-2 pl-5 text-sm text-muted">
              <li>{t('safety:limitsFlood')}</li>
              <li>{t('safety:limitsKnown')}</li>
              <li>{t('safety:limitsMods')}</li>
            </ul>
          </section>
        </>
      ) : error ? (
        <Alert tone="critical">{error.message}</Alert>
      ) : (
        <Spinner label={t('safety:loading')} />
      )}
      {asked &&
        (asked.fix.kind === 'panel' ? (
          <LockDialog onClose={() => setAsked(null)} />
        ) : (
          <FixDialog fix={asked.fix} name={asked.name} onClose={() => setAsked(null)} />
        ))}
    </div>
  )
}

/** The house, and in one sentence how things are. */
function Result({ report }: { report: SafetyReport }) {
  const count = (s: SafetyStatus) => report.checks.filter((c) => c.status === s).length
  const of = (id: SafetyCheck['id']) => report.checks.find((c) => c.id === id)?.status ?? 'unknown'
  const house = { door: of('panel'), fence: of('fence'), number: of('address') }
  const [bad, warn, unknown] = [count('bad'), count('warn'), count('unknown')]
  const title = bad
    ? t('safety:resultTitle_bad', { count: bad })
    : warn
      ? t('safety:resultTitle_warn', { count: warn })
      : t(`safety:resultTitle_${unknown ? 'unknown' : 'ok'}`)
  const also = [
    bad > 0 && warn > 0 && t('safety:alsoWarn', { count: warn }),
    unknown > 0 && t('safety:alsoUnknown', { count: unknown }),
  ].filter(Boolean)
  const parts = [
    {
      id: 'panel',
      name: t('safety:door'),
      hint: t('safety:doorHint'),
      status: house.door,
      text: t(`safety:door_${house.door}`),
    },
    {
      id: 'fence',
      name: t('safety:fence'),
      hint: t('safety:fenceHint'),
      status: house.fence,
      text: t(`safety:fence_${house.fence}`),
    },
    {
      id: 'address',
      name: t('safety:number'),
      hint: t('safety:numberHint'),
      status: house.number,
      text: t(`safety:number_${house.number}`),
    },
  ]
  return (
    <section className="timber grid items-center gap-x-8 gap-y-4 rounded-2xl p-5 sm:p-7 md:grid-cols-[minmax(0,5fr)_minmax(0,6fr)]">
      <SafetyHouse {...house} label={parts.map((p) => `${p.name}: ${p.text}.`).join(' ')} />
      <div className="flex min-w-0 flex-col gap-4">
        <div role="status">
          <p className="font-display text-2xl leading-tight text-balance sm:text-3xl">{title}</p>
          {also.length > 0 && <p className="mt-1 text-muted">{also.join(' ')}</p>}
        </div>
        <dl className="flex flex-col divide-y divide-border">
          {parts.map((p) => {
            const m = marks[p.status]
            return (
              <div key={p.id} className="flex flex-wrap items-center justify-between gap-x-4 py-2">
                <dt>
                  {p.name} <span className="text-sm text-muted">{p.hint}</span>
                </dt>
                <dd className="flex items-center gap-1.5 text-sm font-medium">
                  <m.Icon className={clsx('size-4 shrink-0', m.cls)} aria-hidden />
                  {p.text}
                </dd>
              </div>
            )
          })}
        </dl>
      </div>
    </section>
  )
}

/** Looking again, also from the internet when that is wanted. */
function Look({ report }: { report: SafetyReport }) {
  const { check } = useSafety()
  // check-host.net publishes every test, so that has to be chosen.
  const [outside, setOutside] = useState(false)
  return (
    <section className="flex flex-col gap-3 text-sm">
      <label className="flex min-h-11 max-w-prose items-start gap-3">
        <input
          type="checkbox"
          className="mt-0.5 size-5 shrink-0 accent-accent"
          checked={outside}
          disabled={check.isPending}
          onChange={(e) => setOutside(e.target.checked)}
        />
        <span>
          <span className="font-medium">{t('safety:outsideLabel')}</span>
          <span className="block text-muted">{t('safety:outsideHint')}</span>
        </span>
      </label>
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
        <Button loading={check.isPending} onClick={() => check.mutate(outside)}>
          {t('safety:checkAgain')}
        </Button>
        <p className="text-muted">
          {check.isPending
            ? `${t('safety:checking')}…`
            : [
                report.lookedAt ? t('safety:looked', { when: timeAgo(report.lookedAt) }) : t('safety:neverLooked'),
                report.outsideAt
                  ? t('safety:outsideLooked', { when: timeAgo(report.outsideAt) })
                  : t('safety:outsideNever'),
              ].join(' ')}
        </p>
      </div>
      {check.error && <Alert tone="critical">{check.error.message}</Alert>}
    </section>
  )
}

/** The words for a check's answer. Most only depend on how it went. */
function answerText(c: SafetyCheck): string {
  const code = c.code === 'asked' || c.code === 'listed' ? c.status : c.code
  return t(`safety:answer_${c.id}_${code}`, c.values)
}

function Answer({ check: c, onFix }: { check: SafetyCheck; onFix: (f: SafetyFix, name: string) => void }) {
  const { data: gate } = useQuery(gateQuery)
  const m = marks[c.status]
  const open = c.status === 'bad' || c.status === 'warn'
  const more = c.items.length > 0 || !!c.fix || hasExtra(c, gate)
  const line = 'grid min-h-16 grid-cols-[auto_1fr_auto] items-start gap-x-3 px-4 py-4 sm:px-5'
  const head = (
    <>
      <m.Icon className={clsx('mt-1 size-5', m.cls)} aria-hidden />
      <span className="min-w-0">
        <span className="flex flex-wrap items-baseline justify-between gap-x-4">
          <h2 className="text-lg leading-snug">{t(`safety:question_${c.id}`)}</h2>
          <span className={clsx('text-sm font-medium', m.cls)}>{t(`safety:status_${c.status}`)}</span>
        </span>
        <span className="mt-0.5 block max-w-prose text-sm">{answerText(c)}</span>
      </span>
      {more ? (
        <ChevronDown className="mt-1 size-5 text-muted transition-transform group-open:rotate-180" aria-hidden />
      ) : (
        <span className="size-5" />
      )}
    </>
  )
  return (
    <li className="border-b border-border last:border-b-0">
      {more ? (
        <details key={c.status} open={open} className="group">
          <summary
            className={clsx(
              line,
              'cursor-pointer list-none -outline-offset-2 hover:bg-surface-2/60',
              '[&::-webkit-details-marker]:hidden',
            )}
          >
            {head}
          </summary>
          <div className="flex flex-col gap-4 px-4 pb-5 text-sm sm:pr-13 sm:pl-13">
            {c.fix && <FixButton fix={c.fix} name="" onFix={onFix} />}
            {c.id === 'ports' ? <Ports check={c} /> : c.items.length > 0 && <Items items={c.items} onFix={onFix} />}
            {hasExtra(c, gate) && <Extra check={c} />}
          </div>
        </details>
      ) : (
        <div className={line}>{head}</div>
      )}
    </li>
  )
}

/** Whether a check has a switch of its own. Without the helper, the fence's would do nothing. */
function hasExtra(c: SafetyCheck, gate?: Gate): boolean {
  if (c.id === 'panel') return !!gate?.panelLocal
  return c.id === 'fence' && !!gate && c.code !== 'missing_helper'
}

function FixButton({
  fix,
  name,
  onFix,
}: {
  fix: SafetyFix
  name: string
  onFix: (f: SafetyFix, name: string) => void
}) {
  return (
    <div>
      <Button variant="secondary" onClick={() => onFix(fix, name)}>
        {t(`safety:fix_${fix.kind}`)}
      </Button>
    </div>
  )
}

function Items({ items, onFix }: { items: SafetyItem[]; onFix: (f: SafetyFix, name: string) => void }) {
  return (
    <ul className="flex flex-col gap-4">
      {items.map((i, n) => {
        const m = marks[i.status]
        return (
          <li key={`${i.code}-${i.instanceId ?? n}`} className="flex gap-3">
            <m.Icon
              className={clsx('mt-0.5 size-4 shrink-0', m.cls)}
              role="img"
              aria-label={t(`safety:status_${i.status}`)}
            />
            <div className="flex min-w-0 max-w-prose flex-1 flex-col gap-2">
              <ItemText item={i} />
              <ItemHelp item={i} />
              {i.fix && <FixButton fix={i.fix} name={String(i.values?.server ?? '')} onFix={onFix} />}
            </div>
          </li>
        )
      })}
    </ul>
  )
}

function ItemText({ item: i }: { item: SafetyItem }) {
  const { data: perms } = useQuery({ ...permissionsQuery, enabled: i.code === 'access_unneeded' })
  const values = { ...i.values }
  if (Array.isArray(values.names)) {
    const more = Number(values.count) - values.names.length
    values.names = values.names.join(', ') + (more > 0 ? ` ${t('safety:more', { count: more })}` : '')
  }
  if (Array.isArray(values.permissions))
    values.permissions = values.permissions.map((p) => perms?.find((x) => x.name === p)?.label ?? String(p)).join(', ')
  return <p>{t(`safety:item_${i.code}`, values)}</p>
}

const link = 'inline-flex min-h-11 items-center self-start font-medium text-accent'
const aptList = 'sudo apt update && apt list --upgradable'

/** Where to go, or what to type, for what the page cannot do itself. */
function ItemHelp({ item: i }: { item: SafetyItem }) {
  const { session } = useRouteContext({ from: '/app' })
  switch (i.code) {
    case 'mc_offline':
      return (
        <Link to="/instances/$id/settings" params={{ id: i.instanceId ?? '' }} className={link}>
          {t('safety:openServerSettings')}
        </Link>
      )
    case 'admin_no_2fa':
      return i.values?.name === session.user.username ? (
        <Link to="/account" className={link}>
          {t('safety:openAccount')}
        </Link>
      ) : null
    case 'account_never':
    case 'account_unused':
    case 'access_unneeded':
      return (
        <Link to="/users" className={link}>
          {t('safety:openUsers')}
        </Link>
      )
    case 'panel_waiting':
      return (
        <Link to="/about" className={link}>
          {t('safety:openAbout')}
        </Link>
      )
    case 'machine_security':
      return <CopyLine text="sudo apt update && sudo apt upgrade" label={t('safety:copyCommand')} />
    case 'machine_failed':
    case 'machine_unsupported':
      return <CopyLine text={aptList} label={t('safety:copyCommand')} />
    default:
      return null
  }
}

/** The open ports, each with who opened it and who gets an answer. */
function Ports({ check: c }: { check: SafetyCheck }) {
  const n = (k: string) => Number(c.values?.[k] ?? 0)
  if (c.code !== 'listed') return null
  return (
    <>
      <ul className="flex flex-col divide-y divide-border">
        {c.items.map((i) => {
          const m = marks[i.status]
          const v = i.values ?? {}
          const outside = v.outside === 'open' || v.outside === 'closed' ? v.outside : ''
          const named = !['port_server', 'port_unknown'].includes(i.code) && !!v.who
          return (
            <li
              key={`${String(v.port)}-${String(v.protocol)}-${String(v.who)}`}
              className="grid grid-cols-[auto_1fr] items-start gap-x-3 gap-y-0.5 py-3 sm:grid-cols-[auto_6.5rem_1fr]"
            >
              <m.Icon className={clsx('mt-0.5 size-4', m.cls)} role="img" aria-label={t(`safety:status_${i.status}`)} />
              <span className="font-medium tabular-nums">
                {String(v.port)} <span className="text-muted">{String(v.protocol).toUpperCase()}</span>
              </span>
              <span className="col-start-2 min-w-0 sm:col-start-3">
                <span className="block max-w-prose">{t(`safety:item_${i.code}`, v)}</span>
                <span className="block break-words text-muted">
                  {[
                    t(`safety:network_${String(v.network)}`),
                    outside && t(`safety:outside_${outside}`),
                    named && t('safety:openedBy', { who: v.who }),
                  ]
                    .filter(Boolean)
                    .join('. ')}
                  .
                </span>
              </span>
            </li>
          )
        })}
      </ul>
      <div className="flex max-w-prose flex-col gap-2 text-muted">
        <p>{t('safety:portsNote')}</p>
        {n('private') + n('short') > 0 && (
          <p>
            {[
              n('private') > 0 && t('safety:portsPrivate', { count: n('private') }),
              n('short') > 0 && t('safety:portsShort', { count: n('short') }),
            ]
              .filter(Boolean)
              .join(' ')}
          </p>
        )}
      </div>
    </>
  )
}

/** Switches that belong to a check, whatever its answer. */
function Extra({ check: c }: { check: SafetyCheck }): ReactNode {
  const { data: gate } = useQuery(gateQuery)
  const { fence } = useGate()
  const container = useQuery(statusQuery).data?.container
  if (c.id === 'panel') return <Unlock />
  if (!gate) return null
  return (
    <>
      {c.code === 'missing_failed' && (
        <CopyLine
          text={container ? 'docker compose logs -n 50' : 'sudo journalctl -u hearthkeep-helper -n 50'}
          label={t('safety:copyCommand')}
        />
      )}
      <Toggle
        label={t('safety:fenceToggle')}
        hint={t('safety:fenceToggleHint')}
        checked={gate.fence}
        disabled={fence.isPending}
        onChange={(v) => fence.mutate(v)}
      />
      {fence.error && <Alert tone="critical">{fence.error.message}</Alert>}
    </>
  )
}

function Unlock() {
  const { open } = useGate()
  const [asked, setAsked] = useState(false)
  return (
    <div>
      <Button variant="secondary" onClick={() => setAsked(true)}>
        {t('safety:unlock')}
      </Button>
      <ConfirmDialog
        open={asked}
        onClose={() => setAsked(false)}
        onConfirm={() => open.mutate(undefined, { onSuccess: () => setAsked(false) })}
        title={t('safety:unlockTitle')}
        confirmLabel={t('safety:unlock')}
        pending={open.isPending}
        error={open.error?.message}
      >
        <p>{t('safety:unlockText')}</p>
      </ConfirmDialog>
    </div>
  )
}

/** What was fixed here, each with a way back. */
function DoneList({ report }: { report: SafetyReport }) {
  const { undo } = useSafety()
  if (!report.done.length) return null
  return (
    <section>
      <h2 className="text-lg">{t('safety:doneTitle')}</h2>
      <ul className="mt-1 flex flex-col divide-y divide-border">
        {report.done.map((d) => {
          const what = t(`safety:done_${d.kind}${d.target === 'site' ? 'Site' : ''}`, { name: d.name })
          return (
            <li key={d.id} className="flex flex-wrap items-center justify-between gap-x-4 py-2 text-sm">
              <span>
                {what} <span className="text-muted">{t('safety:doneBy', { by: d.by, when: timeAgo(d.at) })}</span>
              </span>
              <Button
                variant="ghost"
                icon={<Undo2 className="size-4" aria-hidden />}
                aria-label={`${t('safety:undo')}: ${what}`}
                loading={undo.isPending && undo.variables === d.id}
                onClick={() => undo.mutate(d.id)}
              >
                {t('safety:undo')}
              </Button>
            </li>
          )
        })}
      </ul>
      {undo.error && <Alert tone="critical">{undo.error.message}</Alert>}
    </section>
  )
}
