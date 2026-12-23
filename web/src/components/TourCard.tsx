// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Link, useLocation, useRouteContext } from '@tanstack/react-router'
import { ArrowRight, Compass } from 'lucide-react'
import { tourProgress, tourQuery, useSetTour } from '../api/tour'
import { t } from '../lib/i18n'
import { Button, Card } from './ui'

const go =
  'inline-flex min-h-11 items-center gap-2 rounded-lg bg-accent px-4 text-sm font-medium text-accent-fg hover:brightness-110'

/** On the home page, while the tour is under way. */
export function TourCard() {
  const { data: tour } = useQuery(tourQuery)
  const { isAdmin } = useRouteContext({ from: '/app' }).session.user
  const set = useSetTour()
  if (!tour?.open) return null
  const { done, all, next } = tourProgress(tour)
  return (
    <Card>
      <div className="flex flex-wrap items-center gap-x-4 gap-y-3">
        <Compass className="size-6 shrink-0 text-accent" aria-hidden />
        <div className="min-w-0 flex-1 basis-56">
          <h2 className="font-semibold">{isAdmin ? t('tour:firstSteps') : t('tour:newHere')}</h2>
          <p className="text-sm text-muted">
            {!isAdmin
              ? t('tour:shortLook')
              : next
                ? t('tour:nextIs', { done, all, step: t(`tour:step_${next}`) })
                : t('tour:allSet')}
          </p>
        </div>
        <div className="flex gap-2">
          <Link to="/welcome" className={go}>
            {isAdmin ? t('tour:continue') : t('tour:lookAround')} <ArrowRight className="size-4" aria-hidden />
          </Link>
          <Button variant="ghost" loading={set.isPending} onClick={() => set.mutate({ open: false })}>
            {t('tour:hide')}
          </Button>
        </div>
      </div>
    </Card>
  )
}

/** The way back to the tour from the pages it sends people to. */
export function TourBar() {
  const { data: tour } = useQuery(tourQuery)
  const path = useLocation({ select: (l) => l.pathname })
  const { isAdmin } = useRouteContext({ from: '/app' }).session.user
  if (!tour?.open || !isAdmin || path === '/' || path === '/welcome') return null
  const { done, all } = tourProgress(tour)
  return (
    <Link
      to="/welcome"
      className="flex min-h-11 items-center justify-center gap-2 border-b border-border bg-surface-2 px-4 py-2 text-sm font-medium"
    >
      <Compass className="size-4 shrink-0 text-accent" aria-hidden /> {t('tour:backToTour', { done, all })}
    </Link>
  )
}
