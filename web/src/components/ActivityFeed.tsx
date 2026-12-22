// SPDX-License-Identifier: AGPL-3.0-or-later
import { useInfiniteQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import clsx from 'clsx'
import { activityQuery } from '../api/activity'
import { describeActivity, groupActivity, isTrouble } from '../lib/activity'
import { timeAgo } from '../lib/format'
import { useNow } from '../lib/useNow'
import { Alert, Button, Card, CardTitle, Spinner } from './ui'
import { t } from '../lib/i18n'

/** Who did what lately, as far as the user may know. */
export function ActivityFeed({ instance, className }: { instance?: string; className?: string }) {
  const feed = useInfiniteQuery(activityQuery(instance))
  const now = useNow()
  const list = groupActivity(feed.data?.pages.flatMap((p) => p.entries) ?? [])
  return (
    <Card className={className}>
      <CardTitle>{t('activityFeed:activity')}</CardTitle>
      {feed.isPending && <Spinner />}
      {feed.error && <Alert tone="critical">{feed.error.message}</Alert>}
      {feed.data && !list.length && <p className="text-sm text-muted">{t('activityFeed:nothingHasHappenedYet')}</p>}
      <ul className="flex flex-col divide-y divide-border text-sm">
        {list.map(({ entry: a, count }) => {
          const { who, text } = describeActivity(a)
          const line = (
            <>
              {who && <strong className="font-medium">{who}</strong>}
              {who && ' '}
              <span className={clsx(isTrouble(a) && 'text-danger')}>{text}</span>
              {count > 1 && <span className="text-muted">{t('activityFeed:times', { value: count })}</span>}
            </>
          )
          return (
            <li key={a.id} className="flex flex-wrap items-baseline justify-between gap-x-3 py-2.5">
              <p className="min-w-0 flex-1 basis-56 break-words">
                {!instance && a.instanceId ? (
                  <Link to="/instances/$id" params={{ id: a.instanceId }} className="hover:underline">
                    {line}
                  </Link>
                ) : (
                  line
                )}
              </p>
              <time dateTime={a.time} title={new Date(a.time).toLocaleString()} className="text-xs text-muted">
                {timeAgo(a.time, now)}
              </time>
            </li>
          )
        })}
      </ul>
      {feed.hasNextPage && (
        <Button
          variant="ghost"
          className="mt-2"
          onClick={() => void feed.fetchNextPage()}
          loading={feed.isFetchingNextPage}
        >
          {t('activityFeed:showOlder')}
        </Button>
      )}
    </Card>
  )
}
