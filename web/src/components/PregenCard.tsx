// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { instanceQuery } from '../api/instances'
import { pregenQuery, useControlPregen, useMeasurePregen, type Area, type PregenJob } from '../api/performance'
import { formatBytes } from '../lib/format'
import { formatDuration } from '../lib/instances'
import { dimensionName } from '../lib/performance'
import { t } from '../lib/i18n'
import { SelectField } from './forms'
import { ToolGate } from './ToolGate'
import { Alert, Button, Card, CardTitle, Field, Meter, Spinner } from './ui'

const sizes = { small: 1000, medium: 2500, large: 5000 } as const
type Size = keyof typeof sizes | 'custom'

/** Making the world in advance. */
export function PregenCard({ id }: { id: string }) {
  const q = useQuery(pregenQuery(id))
  const job = q.data?.job
  const active = !!job && !['done', 'cancelled'].includes(job.state)
  return (
    <Card>
      <CardTitle>{t('performance:pregen')}</CardTitle>
      {q.isPending ? (
        <Spinner />
      ) : q.error ? (
        <Alert tone="critical">{q.error.message}</Alert>
      ) : (
        <div className="flex flex-col gap-4">
          <p className="text-sm text-muted">{t('performance:pregenBody')}</p>
          <ToolGate id={id} tool={q.data.tool} why={t('performance:whyChunky')} />
          {job?.state === 'done' && (
            <Alert tone="info" title={t('performance:done')}>
              {t('performance:doneBody', { count: job.radius, dimension: dimensionName(job.dimension) })}
            </Alert>
          )}
          {active && <Job id={id} job={job} free={q.data.freeBytes} ready={q.data.tool.installed} />}
          {!active && q.data.tool.installed && !q.data.tool.restart && <Choose id={id} free={q.data.freeBytes} />}
        </div>
      )}
    </Card>
  )
}

function Choose({ id, free }: { id: string; free: number }) {
  const { data: inst } = useQuery(instanceQuery(id))
  const measure = useMeasurePregen(id)
  const [size, setSize] = useState<Size>('small')
  const [dimension, setDimension] = useState<Area['dimension']>('overworld')
  const [shape, setShape] = useState<Area['shape']>('square')
  const [own, setOwn] = useState({ radius: '1500', x: '0', z: '0' })
  const custom = size === 'custom'
  const running = inst?.state === 'running'
  const area: Area = {
    dimension,
    shape: custom ? shape : 'square',
    radius: custom ? Number(own.radius) : sizes[size],
    x: custom ? Number(own.x) : 0,
    z: custom ? Number(own.z) : 0,
  }
  const radiusOk = Number.isInteger(area.radius) && area.radius >= 100 && area.radius <= 50_000
  const ok = radiusOk && Number.isInteger(area.x) && Number.isInteger(area.z)
  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault()
        if (ok) measure.mutate(area)
      }}
    >
      <fieldset className="grid gap-2 sm:grid-cols-4">
        <legend className="mb-2 text-sm font-medium">{t('performance:howBig')}</legend>
        {(['small', 'medium', 'large', 'custom'] as const).map((s) => (
          <label
            key={s}
            className="flex min-h-11 cursor-pointer items-start gap-2 rounded-lg border border-border p-3 text-sm has-checked:border-accent has-checked:bg-surface-2"
          >
            <input type="radio" name="size" className="mt-1" checked={size === s} onChange={() => setSize(s)} />
            <span>
              <span className="font-medium">{t(`performance:size_${s}`)}</span>
              <span className="block text-muted">
                {s === 'custom' ? t('performance:customHint') : t('performance:sizeHint', { count: sizes[s] })}
              </span>
            </span>
          </label>
        ))}
      </fieldset>
      <div className="grid gap-4 sm:grid-cols-2">
        <SelectField
          label={t('performance:dimension')}
          value={dimension}
          onChange={(e) => setDimension(e.target.value as Area['dimension'])}
          options={['overworld', 'the_nether', 'the_end'].map((d) => ({ value: d, label: dimensionName(d) }))}
        />
        {custom && (
          <>
            <SelectField
              label={t('performance:shape')}
              value={shape}
              onChange={(e) => setShape(e.target.value as Area['shape'])}
              options={[
                { value: 'square', label: t('performance:square') },
                { value: 'circle', label: t('performance:circle') },
              ]}
            />
            <Field
              label={t('performance:radius')}
              inputMode="numeric"
              value={own.radius}
              error={radiusOk ? undefined : t('performance:radiusError')}
              onChange={(e) => setOwn({ ...own, radius: e.target.value })}
            />
            <div className="grid grid-cols-2 gap-4">
              <Field
                label={t('performance:centerX')}
                value={own.x}
                onChange={(e) => setOwn({ ...own, x: e.target.value })}
              />
              <Field
                label={t('performance:centerZ')}
                value={own.z}
                onChange={(e) => setOwn({ ...own, z: e.target.value })}
              />
            </div>
          </>
        )}
      </div>
      <div className="flex flex-col items-start gap-2">
        <Button type="submit" disabled={!running || !ok} loading={measure.isPending}>
          {t('performance:measure')}
        </Button>
        <p className="text-sm text-muted">
          {running ? t('performance:measureHint', { free: formatBytes(free) }) : t('performance:pregenOnlyWhileItRuns')}
        </p>
        {measure.error && <Alert tone="critical">{measure.error.message}</Alert>}
      </div>
    </form>
  )
}

function Job({ id, job, free, ready }: { id: string; job: PregenJob; free: number; ready: boolean }) {
  const control = useControlPregen(id)
  const percent = job.total ? Math.min(100, (job.chunks / job.total) * 100) : 0
  const time = job.seconds > 60 ? formatDuration(job.seconds * 1000) : t('performance:lessThanAMinute')
  const full = job.needBytes > free
  const state = job.waiting ? 'waiting' : job.state
  return (
    <div className="flex flex-col gap-3">
      <p className="font-medium" role="status">
        {t(`performance:job_${state}`)}
      </p>
      <p className="text-sm">
        {t('performance:area', {
          dimension: dimensionName(job.dimension),
          count: job.radius,
          x: String(job.x),
          z: String(job.z),
        })}
      </p>
      {job.state !== 'measuring' && (
        <dl className="grid grid-cols-2 gap-3 text-sm sm:max-w-md">
          <div>
            <dt className="text-muted">{t('performance:stillTakes')}</dt>
            <dd className="tabular-nums">{t('performance:about', { value: time })}</dd>
          </div>
          <div>
            <dt className="text-muted">{t('performance:stillNeeds')}</dt>
            <dd className="tabular-nums">
              {t('performance:aboutOf', { value: formatBytes(job.needBytes), free: formatBytes(free) })}
            </dd>
          </div>
        </dl>
      )}
      {job.state !== 'measuring' && !job.measured && (
        <p className="text-sm text-muted">{t('performance:notMeasured')}</p>
      )}
      {job.state !== 'measured' && (
        <Meter
          label={t('performance:progress')}
          value={percent}
          detail={t('performance:chunksOf', { done: job.chunks.toLocaleString(), all: job.total.toLocaleString() })}
        />
      )}
      {full && job.state !== 'measuring' && (
        <Alert tone="warning" title={t('performance:diskTooSmall')}>
          {t('performance:diskTooSmallBody')}
        </Alert>
      )}
      {job.problem === 'disk' && !full && (
        <Alert tone="warning" title={t('performance:diskWasFull')}>
          {t('performance:diskWasFullBody')}
        </Alert>
      )}
      <div className="flex flex-wrap gap-2">
        {(job.state === 'measured' || job.state === 'paused') && (
          <Button disabled={full || !ready} loading={control.isPending} onClick={() => control.mutate('start')}>
            {job.state === 'measured' ? t('performance:startJob') : t('performance:goOn')}
          </Button>
        )}
        {job.state === 'running' && (
          <Button variant="secondary" loading={control.isPending} onClick={() => control.mutate('pause')}>
            {t('performance:pause')}
          </Button>
        )}
        <Button variant="secondary" disabled={control.isPending} onClick={() => control.mutate('cancel')}>
          {t('performance:cancelJob')}
        </Button>
      </div>
      <p className="text-sm text-muted">{t('performance:keepsWhatIsMade')}</p>
      {control.error && <Alert tone="critical">{control.error.message}</Alert>}
    </div>
  )
}
