// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Link, useParams } from '@tanstack/react-router'
import { Maximize2, Minimize2 } from 'lucide-react'
import { useState } from 'react'
import clsx from 'clsx'
import { instanceQuery } from '../../api/instances'
import { mapQuery } from '../../api/performance'
import { Alert, Button, Card, Spinner } from '../../components/ui'
import { can } from '../../lib/permissions'
import { t } from '../../lib/i18n'

/** The live map, shown as a stranger's page: it cannot reach the panel. */
export function MapTab() {
  const { id } = useParams({ from: '/app/instances/$id' })
  const { data: inst } = useQuery(instanceQuery(id))
  const map = useQuery(mapQuery(id))
  const [large, setLarge] = useState(false)
  if (map.isPending) return <Spinner label={t('performance:openingMap')} />
  if (map.error) return <Alert tone="critical">{map.error.message}</Alert>
  if (!map.data.enabled)
    return (
      <Card>
        <p className="font-medium">{t('performance:mapIsOff')}</p>
        {can(inst, 'performance') && (
          <Link to="/instances/$id/performance" params={{ id }} className="text-sm font-medium text-accent underline">
            {t('performance:turnItOnThere')}
          </Link>
        )}
      </Card>
    )
  if (!map.data.path)
    return (
      <Card>
        <p className="font-medium" role="status">
          {t('performance:notDrawnYet')}
        </p>
        <p className="text-sm text-muted">{t('performance:notDrawnYetBody')}</p>
      </Card>
    )
  return (
    <div className={clsx('flex flex-col gap-2', large && 'fixed inset-0 z-50 bg-bg p-2')}>
      <div className="flex items-center justify-between gap-3">
        <p className="text-sm text-muted">{t('performance:mapHelp')}</p>
        <Button variant="secondary" onClick={() => setLarge(!large)}>
          {large ? <Minimize2 className="size-4" /> : <Maximize2 className="size-4" />}
          {large ? t('performance:smaller') : t('performance:larger')}
        </Button>
      </div>
      <iframe
        title={t('performance:mapOf', { name: inst?.name ?? '' })}
        src={map.data.path}
        sandbox="allow-scripts allow-pointer-lock"
        className={clsx('w-full rounded-xl border border-border bg-surface-2', large ? 'flex-1' : 'h-[70vh]')}
      />
    </div>
  )
}
