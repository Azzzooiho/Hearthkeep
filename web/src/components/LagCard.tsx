// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import clsx from 'clsx'
import { Download, Stethoscope } from 'lucide-react'
import { serverWords } from '../api/client'
import { instanceQuery, settingsQuery, useSaveSettings } from '../api/instances'
import { lagProfileUrl, lagQuery, useCheckLag, useControlPregen, type Cause, type LagReport } from '../api/performance'
import { formatBytes, timeAgo } from '../lib/format'
import { areaKinds, causeWords, lowerDistance, verdictTone, verdictWords } from '../lib/performance'
import { can } from '../lib/permissions'
import { useNow } from '../lib/useNow'
import { t } from '../lib/i18n'
import { ToolGate } from './ToolGate'
import { Alert, Button, Card, CardTitle, Spinner } from './ui'

/** "Why is it lagging?" */
export function LagCard({ id }: { id: string }) {
  const lag = useQuery(lagQuery(id))
  const { data: inst } = useQuery(instanceQuery(id))
  const check = useCheckLag(id)
  return (
    <Card>
      <CardTitle>{t('performance:why')}</CardTitle>
      {lag.isPending ? (
        <Spinner />
      ) : lag.error ? (
        <Alert tone="critical">{lag.error.message}</Alert>
      ) : (
        <div className="flex flex-col gap-4">
          <p className="text-sm text-muted">{t('performance:whyBody')}</p>
          <ToolGate id={id} tool={lag.data.tool} why={t('performance:whySpark')} />
          {lag.data.tool.installed && !lag.data.tool.restart && (
            <div className="flex flex-col items-start gap-2">
              <Button
                disabled={inst?.state !== 'running'}
                loading={check.isPending || !!lag.data.until}
                onClick={() => check.mutate()}
              >
                <Stethoscope className="size-4" />
                {t('performance:whyButton')}
              </Button>
              {inst?.state !== 'running' && <p className="text-sm text-muted">{t('performance:onlyWhileItRuns')}</p>}
              {lag.data.until && <Watching until={lag.data.until} />}
            </div>
          )}
          {check.error && <Alert tone="critical">{check.error.message}</Alert>}
          {!lag.data.until && lag.data.error && (
            <Alert tone="critical" title={t('performance:checkFailed')}>
              {serverWords(lag.data.error) ?? lag.data.error.detail}
            </Alert>
          )}
          {lag.data.report && <Answer id={id} report={lag.data.report} at={lag.data.at} />}
        </div>
      )}
    </Card>
  )
}

function Watching({ until }: { until: string }) {
  const left = Math.ceil((new Date(until).getTime() - useNow(1000)) / 1000)
  return (
    <p role="status" className="text-sm text-muted">
      {left > 0 ? t('performance:watching', { count: left }) : t('performance:reading')}
    </p>
  )
}

function Answer({ id, report: r, at }: { id: string; report: LagReport; at?: string }) {
  const v = verdictWords(r)
  const major = r.causes.filter((c) => c.major)
  const minor = r.causes.filter((c) => !c.major)
  const numbers: [string, string][] = [
    [t('performance:speed'), t('performance:speedValue', { tps: r.tps.toFixed(1) })],
    [t('performance:work'), t('performance:workValue', { ms: r.mspt.Median.toFixed(1), worst: r.mspt.P95.toFixed(1) })],
    [t('performance:memory'), t('performance:of', { used: formatBytes(r.heapUsed), all: formatBytes(r.heapMax) })],
    [t('performance:tidying'), t('performance:percent', { n: (r.gcShare * 100).toFixed(1) })],
    [t('performance:machine'), t('performance:percent', { n: Math.round(r.cpuMachine * 100) })],
    [t('performance:creatures'), r.entities.toLocaleString()],
    [t('performance:chunks'), r.chunks.toLocaleString()],
    [
      t('performance:ping'),
      r.players ? t('performance:ms', { ms: Math.round(r.ping.Median) }) : t('performance:nobody'),
    ],
  ]
  return (
    <div className="flex flex-col gap-4 border-t border-border pt-4">
      <div>
        <p className={clsx('text-lg font-semibold', verdictTone[r.verdict as keyof typeof verdictTone])}>{v.title}</p>
        <p className="text-sm">{v.body}</p>
        {at && <p className="text-sm text-muted">{t('performance:checked', { ago: timeAgo(at) })}</p>}
      </div>
      {major.length > 0 && (
        <ol className="flex flex-col gap-3" aria-label={t('performance:causes')}>
          {major.map((c, i) => (
            <CauseItem key={i} id={id} cause={c} />
          ))}
        </ol>
      )}
      {minor.length > 0 && (
        <details>
          <summary className="min-h-11 cursor-pointer py-2 text-sm font-medium">
            {t('performance:alsoTakesTime', { count: minor.length })}
          </summary>
          <ul className="flex flex-col gap-3">
            {minor.map((c, i) => (
              <CauseItem key={i} id={id} cause={c} />
            ))}
          </ul>
        </details>
      )}
      {!r.parts && <p className="text-sm text-muted">{t('performance:noParts')}</p>}
      <details>
        <summary className="min-h-11 cursor-pointer py-2 text-sm font-medium">{t('performance:numbers')}</summary>
        <dl className="grid grid-cols-2 gap-3 text-sm sm:grid-cols-4">
          {numbers.map(([k, x]) => (
            <div key={k}>
              <dt className="text-muted">{k}</dt>
              <dd className="tabular-nums">{x}</dd>
            </div>
          ))}
        </dl>
        <p className="mt-4 text-sm text-muted">{t('performance:rawBody')}</p>
        <a
          href={lagProfileUrl(id)}
          download
          className="mt-2 inline-flex min-h-11 items-center gap-2 text-sm font-medium text-accent underline"
        >
          <Download className="size-4" aria-hidden />
          {t('performance:raw')}
        </a>
      </details>
    </div>
  )
}

function CauseItem({ id, cause }: { id: string; cause: Cause }) {
  const w = causeWords(cause)
  return (
    <li className="rounded-lg border border-border bg-surface-2 p-3">
      <p className="font-medium">{w.title}</p>
      {cause.share > 0 && (
        <p className="text-sm text-muted">{t('performance:share', { n: Math.round(cause.share * 100) })}</p>
      )}
      <p className="mt-1 text-sm">{w.fix}</p>
      <Fix id={id} cause={cause} />
    </li>
  )
}

/** A button for what is safe and can be undone; everything else is only advice. */
function Fix({ id, cause }: { id: string; cause: Cause }) {
  const { data: inst } = useQuery(instanceQuery(id))
  const maySet = can(inst, 'settings')
  const area = areaKinds.includes(cause.kind)
  const settings = useQuery({ ...settingsQuery(id), enabled: maySet && area })
  const save = useSaveSettings(id)
  const control = useControlPregen(id)
  const now = settings.data?.values.simulation_distance
  const lower = lowerDistance(now)
  if (cause.kind === 'pregen')
    return (
      <div className="mt-2 text-sm">
        <Button variant="secondary" loading={control.isPending} onClick={() => control.mutate('pause')}>
          {t('performance:pausePregen')}
        </Button>
        {control.isSuccess && <p role="status">{t('performance:paused')}</p>}
        {control.error && <p className="text-danger">{control.error.message}</p>}
      </div>
    )
  if (cause.kind === 'memory' && maySet)
    return (
      <Link
        to="/instances/$id/settings"
        params={{ id }}
        search={{ find: 'memory' }}
        className="mt-2 inline-flex min-h-11 items-center text-sm font-medium text-accent underline"
      >
        {t('performance:openMemory')}
      </Link>
    )
  if (!area || !maySet || (lower === undefined && !save.isSuccess)) return null
  return (
    <div className="mt-2 text-sm">
      {save.isSuccess ? (
        <p role="status">{t('performance:distanceSaved')}</p>
      ) : (
        <>
          <Button
            variant="secondary"
            loading={save.isPending}
            onClick={() => save.mutate({ simulation_distance: lower })}
          >
            {t('performance:lowerDistance', { from: String(now), to: lower })}
          </Button>
          <p className="mt-1 text-muted">{t('performance:lowerDistanceHint')}</p>
        </>
      )}
      {save.error && <p className="text-danger">{save.error.message}</p>}
    </div>
  )
}
