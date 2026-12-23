// SPDX-License-Identifier: AGPL-3.0-or-later
import { useNavigate } from '@tanstack/react-router'
import { Compass } from 'lucide-react'
import { useSetTour } from '../api/tour'
import { t } from '../lib/i18n'
import { Alert, Button, Card, CardTitle } from './ui'

/** Starts the tour again, from the account page. */
export function TourReplay() {
  const set = useSetTour()
  const navigate = useNavigate()
  return (
    <Card>
      <CardTitle>{t('tour:tour')}</CardTitle>
      <p className="text-sm">{t('tour:replayText')}</p>
      <Button
        variant="secondary"
        className="mt-3"
        icon={<Compass className="size-4" />}
        loading={set.isPending}
        onClick={() => set.mutate({ replay: true }, { onSuccess: () => void navigate({ to: '/welcome' }) })}
      >
        {t('tour:replay')}
      </Button>
      {set.error && <Alert tone="critical">{set.error.message}</Alert>}
    </Card>
  )
}
