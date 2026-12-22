// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { useParams } from '@tanstack/react-router'
import clsx from 'clsx'
import { useMemo, useState } from 'react'
import { metricsQuery, type MetricsRange } from '../../api/instances'
import { Chart, type Series } from '../../components/Chart'
import { Alert, Card, CardTitle, Spinner } from '../../components/ui'
import { formatBytes } from '../../lib/format'
import { t } from '../../lib/i18n'

const ranges: { value: MetricsRange; label: string }[] = [
  { value: '1h', label: '1 h' },
  { value: '6h', label: '6 h' },
  { value: '24h', label: '24 h' },
  { value: '7d', label: '7 d' },
  { value: '30d', label: '30 d' },
]

const pct = (v: number) => `${v.toFixed(0)}%`
const bytes = (v: number) => formatBytes(v, 0)
const count = (v: number) => (Number.isInteger(v) ? String(v) : v.toFixed(1))

export default function MetricsTab() {
  const { id } = useParams({ from: '/app/instances/$id' })
  const [range, setRange] = useState<MetricsRange>('1h')
  const { data, isPending, error, isFetching } = useQuery(metricsQuery(id, range))

  const charts = useMemo(() => {
    if (!data) return null
    // The last hour uses the 5-second samples for the most recent ten
    // minutes, after the per-minute averages.
    const pts = data.points
    const live = range === '1h' ? data.live : []
    const cut = live.length ? Date.parse(live[0]!.at) : Infinity
    const older = pts.filter((p) => Date.parse(p.at) < cut)
    const times = [...older.map((p) => Date.parse(p.at) / 1000), ...live.map((p) => Date.parse(p.at) / 1000)]
    const pad = (n: number) => Array<null>(n).fill(null)
    const cpu: Series[] = [
      {
        label: t('metrics:average'),
        color: 'var(--hk-accent)',
        values: [...older.map((p) => p.cpuAvg), ...live.map((p) => p.cpuPercent)],
      },
      {
        label: t('metrics:peak'),
        color: 'var(--hk-muted)',
        faint: true,
        values: [...older.map((p) => p.cpuMax), ...pad(live.length)],
      },
    ]
    const mem: Series[] = [
      {
        label: t('metrics:average'),
        color: 'var(--hk-info)',
        values: [...older.map((p) => p.memoryAvg), ...live.map((p) => p.memoryBytes)],
      },
      {
        label: t('metrics:peak'),
        color: 'var(--hk-muted)',
        faint: true,
        values: [...older.map((p) => p.memoryMax), ...pad(live.length)],
      },
    ]
    const players: Series[] = [
      {
        label: t('metrics:players'),
        color: 'var(--hk-ok)',
        values: [...older.map((p) => p.playersMax ?? null), ...live.map((p) => p.players ?? null)],
      },
    ]
    return { times, cpu, mem, players, empty: times.length === 0 }
  }, [data, range])

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center gap-3">
        <div
          role="radiogroup"
          aria-label={t('metrics:timeRange')}
          className="inline-flex rounded-lg border border-border bg-surface p-1"
        >
          {ranges.map((r) => (
            <button
              key={r.value}
              type="button"
              role="radio"
              aria-checked={range === r.value}
              onClick={() => setRange(r.value)}
              className={clsx(
                'min-h-9 rounded-md px-3 text-sm font-medium tabular-nums',
                range === r.value ? 'bg-surface-2 text-fg' : 'text-muted hover:text-fg',
              )}
            >
              {r.label}
            </button>
          ))}
        </div>
        <span className="text-xs text-muted" aria-live="polite">
          {isFetching
            ? t('metrics:updating')
            : data
              ? t('metrics:per', {
                  resolution: data.resolution,
                  value: range === '1h' ? t('metrics:liveForTheLast10') : '',
                })
              : ''}
        </span>
      </div>
      {isPending ? (
        <Spinner label={t('metrics:loadingMetrics')} />
      ) : error ? (
        <Alert tone="critical">{error.message}</Alert>
      ) : charts?.empty ? (
        <Card>
          <p className="text-sm text-muted">{t('metrics:noDataForThisPeriod')}</p>
        </Card>
      ) : (
        charts && (
          <div className="grid grid-cols-1 gap-4 xl:grid-cols-2">
            <Card>
              <CardTitle>{t('metrics:cpu100OneCore')}</CardTitle>
              <Chart label={t('metrics:cpuUseOverTime')} times={charts.times} series={charts.cpu} format={pct} />
            </Card>
            <Card>
              <CardTitle>{t('metrics:memory')}</CardTitle>
              <Chart label={t('metrics:memoryUseOverTime')} times={charts.times} series={charts.mem} format={bytes} />
            </Card>
            <Card className="xl:col-span-2">
              <CardTitle>{t('metrics:playersOnline')}</CardTitle>
              <Chart
                label={t('metrics:playersOnlineOverTime')}
                times={charts.times}
                series={charts.players}
                format={count}
                height={140}
              />
            </Card>
          </div>
        )
      )}
    </div>
  )
}
