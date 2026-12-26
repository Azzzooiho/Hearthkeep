// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { machineMemoryQuery, useSetMachineMemory } from '../api/machineMemory'
import { CompressedGuide, SqueezedNow } from '../components/Running'
import { Toggle } from '../components/forms'
import { Alert, Card, CardTitle, Spinner } from '../components/ui'
import { t } from '../lib/i18n'

const reasons = {
  docker: t('machineMemory:docker'),
  lxc: t('machineMemory:lxc'),
  other: t('machineMemory:other'),
  helper: t('machineMemory:helper'),
}

/** Admin page: lets the machine compress memory. */
export function MachineMemoryPage() {
  const { data, error } = useQuery(machineMemoryQuery)
  const set = useSetMachineMemory()
  const busy = !!data?.on && data.running.length > 0
  return (
    <div className="flex flex-col gap-5">
      <div>
        <h1 className="text-2xl font-semibold tracking-tight">{t('nav:compressedMemory')}</h1>
        <p className="mt-1 max-w-prose text-muted">{t('machineMemory:intro')}</p>
      </div>
      {data ? (
        <>
          <Card>
            <div className="flex flex-col gap-4">
              <Toggle
                label={t('machineMemory:toggle')}
                hint={t('machineMemory:toggleHint')}
                checked={data.on}
                onChange={(v) => set.mutate(v)}
                disabled={!data.canChange || busy || set.isPending}
              />
              {set.isPending && <p className="text-sm text-muted">{t('machineMemory:working')}</p>}
              {data.reason && <Alert tone={data.reason === 'other' ? 'info' : 'warning'}>{reasons[data.reason]}</Alert>}
              {data.canChange && busy && (
                <p className="text-sm text-muted">
                  {t('machineMemory:stopFirst', { servers: data.running.join(', ') })}
                </p>
              )}
              <SqueezedNow memory={data.compressed} />
              {set.error && <Alert tone="critical">{set.error.message}</Alert>}
            </div>
          </Card>
          <Card>
            <CardTitle>{t('machineMemory:nextTitle')}</CardTitle>
            <p className="mb-3 max-w-prose text-sm text-muted">{t('machineMemory:next')}</p>
            <CompressedGuide />
          </Card>
        </>
      ) : error ? (
        <Alert tone="critical">{error.message}</Alert>
      ) : (
        <Spinner />
      )}
    </div>
  )
}
