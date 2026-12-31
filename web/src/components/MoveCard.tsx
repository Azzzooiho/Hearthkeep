// SPDX-License-Identifier: AGPL-3.0-or-later
import clsx from 'clsx'
import { Check } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { useForwarding, type NetworkView } from '../api/network'
import { useOldPorts } from '../api/tunnels'
import { t } from '../lib/i18n'
import { Alert, Button, Card } from './ui'

/** What the owner ticked, kept in this browser only. */
function useTicks(id: string) {
  const key = `hearthkeep.move.${id}`
  const [ticks, setTicks] = useState<string[]>(() => {
    try {
      return JSON.parse(localStorage.getItem(key) ?? '[]') as string[]
    } catch {
      return []
    }
  })
  return {
    has: (v: string) => ticks.includes(v),
    flip: (v: string) => {
      const next = ticks.includes(v) ? ticks.filter((x) => x !== v) : [...ticks, v]
      setTicks(next)
      try {
        localStorage.setItem(key, JSON.stringify(next))
      } catch {
        // Private windows may refuse; the ticks then last until the page closes.
      }
    },
  }
}

/** From an open port on the router to the tunnel, one step at a time. */
export function MoveCard({ id, net, ready }: { id: string; net: NetworkView; ready: boolean }) {
  const ticks = useTicks(id)
  const forward = useForwarding(id)
  const old = useOldPorts(id)
  const pub = net.ports.filter((p) => p.public)
  const auto = net.forwarding.enabled
  const results = old.data ?? []
  const closed = results.length > 0 && results.every((r) => r.result === 'closed')
  // As it was when the page opened, so ticking the last box closes nothing.
  const [finished] = useState(() => !auto && ticks.has('tried') && ticks.has('hand'))
  const address = net.addresses.find((a) => a.place === 'tunnel')?.address
  return (
    <Card className="lg:col-span-2">
      <details open={!finished}>
        <summary className="flex min-h-11 cursor-pointer items-center justify-between gap-3">
          <h2 className="flex-1 text-lg leading-snug">{t('move:title')}</h2>
          {finished && <span className="text-sm text-ok">{t('move:done')}</span>}
        </summary>
        <p className="max-w-prose text-sm text-muted">{t('move:intro')}</p>
        <ol className="mt-4 flex flex-col">
          <Step n={1} title={t('move:tryTitle')} done={ready && ticks.has('tried')}>
            <p>{ready ? t('move:tryText', { address }) : t('move:tryWait')}</p>
            <Tick
              label={t('move:tried')}
              checked={ticks.has('tried')}
              disabled={!ready}
              onChange={() => ticks.flip('tried')}
            />
          </Step>
          <Step n={2} title={t('move:autoTitle')} done={!auto}>
            {auto ? (
              <>
                <p>{t('move:autoText')}</p>
                <Button
                  variant="secondary"
                  className="self-start"
                  loading={forward.isPending}
                  onClick={() => forward.mutate(false)}
                >
                  {t('move:autoButton')}
                </Button>
              </>
            ) : (
              <p className="text-muted">{t('move:autoNone')}</p>
            )}
            {forward.error && <Alert tone="critical">{forward.error.message}</Alert>}
          </Step>
          <Step n={3} title={t('move:handTitle')} done={ticks.has('hand')}>
            <p>{t('move:handText')}</p>
            <ul className="flex flex-col gap-1 rounded-lg border border-border bg-surface-2 p-3 font-mono">
              {pub.map((p) => (
                <li key={p.name} className="break-all">
                  {t('move:rule', {
                    port: p.port,
                    protocol: p.protocol.toUpperCase(),
                    to: net.forwardTo || t('network:thisMachine'),
                  })}
                </li>
              ))}
            </ul>
            <p className="text-muted">{t('move:handHint')}</p>
            <Tick label={t('move:handDone')} checked={ticks.has('hand')} onChange={() => ticks.flip('hand')} />
          </Step>
          <Step n={4} title={t('move:checkTitle')} done={closed}>
            <p>{t('move:checkText')}</p>
            <Button variant="secondary" className="self-start" loading={old.isPending} onClick={() => old.mutate()}>
              {t(old.data ? 'move:checkAgain' : 'move:checkButton')}
            </Button>
            {old.isPending && <p className="text-muted">{t('move:checking')}</p>}
            {old.error && <Alert tone="warning">{old.error.message}</Alert>}
            {!old.isPending && results.length > 0 && (
              <ul role="status" className="flex flex-col gap-2">
                {results.map((r) => (
                  <li key={`${r.port}${r.protocol}`}>
                    <span
                      className={clsx(
                        'font-medium',
                        r.result === 'closed' ? 'text-ok' : r.result === 'open' ? 'text-danger' : '',
                      )}
                    >
                      {t(`move:result_${r.result}`, { port: r.port, protocol: r.protocol.toUpperCase() })}
                    </span>{' '}
                    <span className="text-muted">{t(`move:resultHint_${r.result}`)}</span>
                  </li>
                ))}
              </ul>
            )}
          </Step>
          <Step n={5} title={t('move:knownTitle')} last>
            <p>{t('move:knownText')}</p>
            <p>{t('move:knownNew')}</p>
            <p className="text-muted">{t('move:knownOthers')}</p>
          </Step>
        </ol>
      </details>
    </Card>
  )
}

function Tick(p: { label: string; checked: boolean; disabled?: boolean; onChange: () => void }) {
  return (
    <label className="flex min-h-11 items-center gap-3">
      <input
        type="checkbox"
        className="size-5 shrink-0 accent-accent"
        checked={p.checked}
        disabled={p.disabled}
        onChange={p.onChange}
      />
      {p.label}
    </label>
  )
}

function Step({
  n,
  title,
  done,
  last,
  children,
}: {
  n: number
  title: string
  done?: boolean
  last?: boolean
  children: ReactNode
}) {
  return (
    <li className="grid grid-cols-[2rem_1fr] gap-x-3 text-sm">
      <div className="flex flex-col items-center" aria-hidden>
        <span
          className={clsx(
            'flex size-8 items-center justify-center rounded-full border font-medium',
            done ? 'border-ok text-ok' : 'border-border',
          )}
        >
          {done ? <Check className="size-4" /> : n}
        </span>
        {!last && <span className="w-px flex-1 bg-border" />}
      </div>
      <div className={clsx('flex min-w-0 flex-col gap-2 pt-1', !last && 'pb-6')}>
        <h3 className="text-base font-medium">
          {title} {done && <span className="text-sm text-ok">{t('move:done')}</span>}
        </h3>
        {children}
      </div>
    </li>
  )
}
