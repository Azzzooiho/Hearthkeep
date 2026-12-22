// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { useRouteContext } from '@tanstack/react-router'
import { Wrench } from 'lucide-react'
import { maintenanceQuery, useSetInstanceMaintenance, useSetMaintenance } from '../api/maintenance'
import type { Instance } from '../api/instances'
import { Toggle } from './forms'
import { Alert, Button, Card, CardTitle } from './ui'
import { t } from '../lib/i18n'

const what = t('maintenance:onlyAdministratorsCanStartServers')

/** Tells everyone that the whole panel is in maintenance mode. */
export function MaintenanceBanner() {
  const { session } = useRouteContext({ from: '/app' })
  const { data } = useQuery(maintenanceQuery)
  const set = useSetMaintenance()
  if (!data?.on) return null
  return (
    <div
      role="status"
      className="flex flex-wrap items-center gap-x-3 gap-y-1 border-b border-warn/50 bg-warn/10 px-3 py-2 text-sm sm:px-6"
    >
      <Wrench className="size-4 shrink-0 text-warn" aria-hidden />
      <p className="min-w-0 flex-1 basis-56">
        <strong className="font-medium">{t('maintenance:maintenanceModeIsOn')}</strong>{' '}
        {session.user.isAdmin
          ? t('maintenance:onlyAdministratorsCanStartServers2')
          : t('maintenance:isWorkingOnTheServers', { by: data.by || t('maintenance:anAdministrator') })}
        {set.error && <span className="block text-danger">{set.error.message}</span>}
      </p>
      {session.user.isAdmin && (
        <Button variant="secondary" onClick={() => set.mutate(false)} loading={set.isPending}>
          {t('maintenance:turnOff')}
        </Button>
      )}
    </div>
  )
}

/** Switches maintenance mode for the whole panel (administrators). */
export function PanelMaintenanceCard() {
  const { data } = useQuery(maintenanceQuery)
  const set = useSetMaintenance()
  return (
    <Card>
      <CardTitle>{t('maintenance:maintenance')}</CardTitle>
      <Toggle
        label={t('maintenance:maintenanceModeForAllServers')}
        hint={t('maintenance:forASingleServerUse', { what })}
        checked={!!data?.on}
        onChange={(v) => set.mutate(v)}
        disabled={!data || set.isPending}
      />
      {set.error && <Alert tone="critical">{set.error.message}</Alert>}
    </Card>
  )
}

/** Switches maintenance mode for one server (administrators). */
export function MaintenanceToggle({ inst }: { inst: Instance }) {
  const set = useSetInstanceMaintenance(inst.id)
  return (
    <>
      <Toggle
        label={t('maintenance:maintenanceMode')}
        hint={t('maintenance:onlyAdministratorsCanStartThis')}
        checked={inst.maintenance}
        onChange={(v) => set.mutate(v)}
        disabled={set.isPending}
      />
      {set.error && <Alert tone="critical">{set.error.message}</Alert>}
    </>
  )
}
