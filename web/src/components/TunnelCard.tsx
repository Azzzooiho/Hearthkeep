// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import clsx from 'clsx'
import { CircleCheck, Loader2 } from 'lucide-react'
import { useState } from 'react'
import type { Instance } from '../api/instances'
import { serverTunnelQuery, useServerTunnel, type ServerTunnel, type TunnelPort } from '../api/tunnels'
import { t } from '../lib/i18n'
import { can } from '../lib/permissions'
import { CopyLine } from './CopyLine'
import { ConfirmDialog } from './Dialog'
import { Toggle } from './forms'
import { TunnelConnect } from './TunnelAccount'
import { Alert, Card, CardTitle, Spinner } from './ui'

/** "Let friends join from anywhere": the server's way in through playit.gg. */
export function TunnelCard({ inst, isAdmin }: { inst: Instance; isAdmin: boolean }) {
  const { data: s, error } = useQuery(serverTunnelQuery(inst.id))
  const set = useServerTunnel(inst.id)
  const [off, setOff] = useState(false)
  if (s && !s.possible) return null
  const mayChange = can(inst, 'tunnels')
  const allPaid = !!s?.ports.length && s.ports.every((p) => p.needsPaid)
  const untested = s?.ports.some((p) => p.untested && !p.needsPaid)
  const change = (over: Partial<{ on: boolean; real: boolean; geyser: boolean }>) =>
    s && set.mutate({ on: s.on, real: s.real, geyser: s.geyser, ...over })
  return (
    <Card className="lg:col-span-2">
      <CardTitle>{t('tunnel:title')}</CardTitle>
      {error ? (
        <Alert tone="critical">{error.message}</Alert>
      ) : !s ? (
        <Spinner />
      ) : (
        <div className="flex flex-col gap-4 text-sm">
          <p className="max-w-prose">{t('tunnel:intro')}</p>
          <Way on={s.on && s.ready} />
          {allPaid ? (
            <Alert title={t('tunnel:paidTitle')}>{t('tunnel:paidText')}</Alert>
          ) : !s.connected ? (
            isAdmin ? (
              <TunnelConnect />
            ) : (
              <p className="text-muted">{t('tunnel:askAdmin')}</p>
            )
          ) : (
            <>
              <Toggle
                label={t('tunnel:switch')}
                hint={t('tunnel:switchHint')}
                checked={s.on}
                disabled={!mayChange || set.isPending}
                onChange={(on) => (on ? change({ on }) : setOff(true))}
              />
              {untested && <Alert tone="warning">{t('tunnel:untested')}</Alert>}
              {set.error && <Alert tone="critical">{set.error.message}</Alert>}
              {!s.on && s.restart && <Alert tone="warning">{t('tunnel:restartOff')}</Alert>}
              {s.on && <State tunnel={s} />}
              {s.on && mayChange && (s.canReal || s.canGeyser) && (
                <Choices tunnel={s} pending={set.isPending} change={change} />
              )}
            </>
          )}
        </div>
      )}
      <ConfirmDialog
        open={off}
        title={t('tunnel:offTitle')}
        confirmLabel={t('tunnel:turnOff')}
        pending={set.isPending}
        onClose={() => setOff(false)}
        onConfirm={() => set.mutate({ on: false, real: false, geyser: false }, { onSettled: () => setOff(false) })}
      >
        <p>{t('tunnel:offText')}</p>
        {s?.running && (s.real || s.geyser) && <p>{t('tunnel:offRestart')}</p>}
      </ConfirmDialog>
    </Card>
  )
}

/** From a friend to the server, with the home's address left out. */
function Way({ on }: { on: boolean }) {
  const stops = [t('tunnel:wayFriend'), t('tunnel:wayPlayit'), t('tunnel:wayServer')]
  return (
    <ol aria-label={t('tunnel:way')} className="flex max-w-md items-center">
      {stops.map((s, i) => (
        <li key={s} className={clsx('flex items-center', i > 0 && 'flex-1')}>
          {i > 0 && (
            <span
              aria-hidden
              className={clsx('mx-2 h-0 flex-1 border-t-2', on ? 'border-accent' : 'border-dashed border-border')}
            />
          )}
          <span
            className={clsx(
              'rounded-full border px-3 py-1.5 font-medium',
              on ? 'border-accent' : 'border-border text-muted',
            )}
          >
            {s}
          </span>
        </li>
      ))}
    </ol>
  )
}

function State({ tunnel: s }: { tunnel: ServerTunnel }) {
  if (s.closed)
    return (
      <Alert tone="warning" title={t('gates:closedTitle')}>
        {t('tunnel:gatesClosed')}
      </Alert>
    )
  return (
    <>
      {s.problem && (
        <Alert tone={s.problem === 'offline' || s.problem === 'not_ready' ? 'warning' : 'critical'}>
          <p>{s.message}</p>
          {s.detail && <p className="mt-1 text-muted">{t('tunnel:theirWord', { detail: s.detail })}</p>}
        </Alert>
      )}
      {s.restart && !s.problem && <Alert tone="warning">{t('tunnel:restart')}</Alert>}
      <ul className="flex flex-col gap-4">
        {s.ports.map((p) => (
          <PortState key={p.name} port={p} many={s.ports.length > 1} quiet={!!s.problem} running={s.running} />
        ))}
      </ul>
      {s.joinSite && (
        <Alert>
          {t('tunnel:joinSite')}{' '}
          <Link to="/network" className="text-accent underline">
            {t('tunnel:joinSiteLink')}
          </Link>
        </Alert>
      )}
    </>
  )
}

function PortState({
  port: p,
  many,
  quiet,
  running,
}: {
  port: TunnelPort
  many: boolean
  quiet: boolean
  running: boolean
}) {
  return (
    <li className="flex flex-col gap-2">
      {many && <h3 className="font-medium">{p.label}</h3>}
      {p.address && (
        <div className="max-w-xl">
          <CopyLine
            text={p.joinPort && p.host && p.experimental ? `${p.host}:${p.joinPort}` : p.address}
            label={t('tunnel:copyAddress', { name: p.label })}
          />
        </div>
      )}
      {p.problem ? (
        <Alert tone="warning">
          <p>{p.message}</p>
          {p.detail && <p className="mt-1 text-muted">{t('tunnel:theirWord', { detail: p.detail })}</p>}
        </Alert>
      ) : p.newPort ? (
        <Alert tone="warning">
          {t(running ? 'tunnel:newPortRunning' : 'tunnel:newPort', { port: p.newPort, old: p.port })}
        </Alert>
      ) : (
        !quiet &&
        (p.pending || !p.address ? (
          <p role="status" className="flex items-center gap-2 text-muted">
            <Loader2 className="size-4 animate-spin" aria-hidden /> {t('tunnel:settingUp')}
          </p>
        ) : (
          <p role="status" className="flex items-center gap-2">
            <CircleCheck className="size-4 shrink-0 text-ok" aria-hidden />
            {t(running ? 'tunnel:ready' : 'tunnel:readyResting')}
          </p>
        ))
      )}
      {p.experimental && <p className="text-muted">{t('tunnel:experimental')}</p>}
    </li>
  )
}

/** Choices that change how the game itself works. */
function Choices({
  tunnel: s,
  pending,
  change,
}: {
  tunnel: ServerTunnel
  pending: boolean
  change: (over: Partial<{ real: boolean; geyser: boolean }>) => void
}) {
  return (
    <details open={s.real || s.geyser} className="border-t border-border pt-2">
      <summary className="flex min-h-11 cursor-pointer items-center font-medium">{t('tunnel:more')}</summary>
      <div className="flex flex-col gap-4 pt-2">
        {s.running && <p className="text-muted">{t('tunnel:stopFirst')}</p>}
        {s.canGeyser && (
          <Toggle
            label={t('tunnel:geyser')}
            hint={t('tunnel:geyserHint')}
            checked={s.geyser}
            disabled={pending || s.running}
            onChange={(geyser) => change({ geyser })}
          />
        )}
        {s.canReal && (
          <Toggle
            label={t('tunnel:real')}
            hint={t('tunnel:realHint')}
            checked={s.real}
            disabled={pending || s.running}
            onChange={(real) => change({ real })}
          />
        )}
      </div>
    </details>
  )
}
