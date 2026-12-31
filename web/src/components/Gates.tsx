// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { CircleAlert, CircleCheck, CircleMinus } from 'lucide-react'
import { useState } from 'react'
import { gatesQuery, useGates, type Gates } from '../api/tunnels'
import { timeAgo } from '../lib/format'
import { t } from '../lib/i18n'
import { ConfirmDialog } from './Dialog'
import { Alert, Button } from './ui'

/** The emergency button, or what it did. */
export function GatesPanel() {
  const { data: g } = useQuery(gatesQuery)
  const { close, open, retry } = useGates()
  const [asked, setAsked] = useState<'close' | 'open' | null>(null)
  if (!g) return null
  const run = asked === 'open' ? open : close
  return (
    <section
      aria-labelledby="gates"
      className={
        g.closed
          ? 'rounded-xl border-2 border-warn bg-surface p-4 sm:p-5'
          : 'flex flex-wrap items-center justify-between gap-x-6 gap-y-3 rounded-xl border border-border bg-surface p-4 sm:p-5'
      }
    >
      {g.closed ? (
        <div className="flex flex-col gap-4">
          <div role="status">
            <h2 id="gates" className="font-display text-xl">
              {t('gates:closedTitle')}
            </h2>
            <p className="mt-1 max-w-prose text-sm">
              {t('gates:closedText', { when: g.at ? timeAgo(g.at) : '', by: g.by })}
            </p>
          </div>
          <Steps gates={g} />
          <div className="flex flex-wrap gap-2">
            <Button onClick={() => setAsked('open')}>{t('gates:open')}</Button>
            {g.steps.some((s) => s.result === 'failed') && (
              <Button variant="secondary" loading={retry.isPending} onClick={() => retry.mutate()}>
                {t('gates:retry')}
              </Button>
            )}
          </div>
          {retry.error && <Alert tone="critical">{retry.error.message}</Alert>}
        </div>
      ) : (
        <>
          <div className="max-w-prose">
            <h2 id="gates" className="text-lg">
              {t('gates:title')}
            </h2>
            <p className="text-sm text-muted">{t('gates:intro')}</p>
          </div>
          <Button variant="danger" onClick={() => setAsked('close')}>
            {t('gates:close')}
          </Button>
        </>
      )}
      {asked && (
        <ConfirmDialog
          open
          danger={asked === 'close'}
          title={t(`gates:ask_${asked}`)}
          confirmLabel={t(`gates:${asked}`)}
          pending={run.isPending}
          error={run.error?.message}
          onClose={() => setAsked(null)}
          onConfirm={() => run.mutate(undefined, { onSuccess: () => setAsked(null) })}
        >
          <p>{t(`gates:askText_${asked}`)}</p>
          <Ways gates={g} kind={asked} />
          <p className="text-muted">{t(`gates:askAfter_${asked}`)}</p>
        </ConfirmDialog>
      )}
    </section>
  )
}

function Ways({ gates: g, kind }: { gates: Gates; kind: 'close' | 'open' }) {
  // The panel only comes back if it was closed with the gates.
  const kept = g.steps.find((s) => s.id === 'panel')?.result === 'skipped'
  const ways = g.ways.filter((w) => w.kind !== 'panel' || kind === 'close' || !kept)
  if (!ways.length) return <p>{t('gates:nothingPublic')}</p>
  return (
    <ul className="flex list-disc flex-col gap-1 pl-5">
      {ways.map((w) => (
        <li key={`${w.kind}${w.name}${w.port}`}>{t(`gates:way_${w.kind}`, { name: w.name, port: w.port })}</li>
      ))}
    </ul>
  )
}

const marks = {
  done: { Icon: CircleCheck, cls: 'text-ok' },
  nothing: { Icon: CircleMinus, cls: 'text-muted' },
  failed: { Icon: CircleAlert, cls: 'text-danger' },
  skipped: { Icon: CircleAlert, cls: 'text-warn' },
}

function stepText(s: Gates['steps'][number]) {
  // Without a number, the router did not say how many.
  if (s.id === 'router' && !s.count && s.result === 'failed') return t('gates:routerSilent')
  if (s.id === 'router' && !s.count && s.result === 'done') return t('gates:routerClear')
  return t(`gates:step_${s.id}_${s.result}`, { count: s.count ?? 0 })
}

function Steps({ gates: g }: { gates: Gates }) {
  return (
    <ul className="flex flex-col gap-2 text-sm">
      {g.steps.map((s) => {
        const m = marks[s.result]
        return (
          <li key={s.id} className="flex gap-2">
            <m.Icon className={`mt-0.5 size-4 shrink-0 ${m.cls}`} aria-hidden />
            <span>
              {stepText(s)}
              {s.detail && <span className="block text-muted">{s.detail}</span>}
            </span>
          </li>
        )
      })}
    </ul>
  )
}

/** On every page, so nobody forgets that the gates are closed. */
export function GatesBanner() {
  const { data } = useQuery(gatesQuery)
  if (!data?.closed) return null
  return (
    <div role="status" className="border-b border-warn/50 bg-warn/10 px-4 py-2 text-center text-sm">
      {t('gates:banner')}{' '}
      <Link to="/safety" className="font-medium text-accent underline">
        {t('gates:bannerLink')}
      </Link>
    </div>
  )
}
