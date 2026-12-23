// SPDX-License-Identifier: AGPL-3.0-or-later
import { useParams } from '@tanstack/react-router'
import { LagCard } from '../../components/LagCard'
import { MapSettingsCard } from '../../components/MapSettingsCard'
import { PregenCard } from '../../components/PregenCard'

/** Why it lags, making the world in advance, and the live map's switch. */
export function PerformanceTab() {
  const { id } = useParams({ from: '/app/instances/$id' })
  return (
    <div className="flex flex-col gap-4">
      <LagCard id={id} />
      <PregenCard id={id} />
      <MapSettingsCard id={id} />
    </div>
  )
}
