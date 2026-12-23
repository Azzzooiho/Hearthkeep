// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { joinRequestsQuery, useAnswer, type JoinRequest } from '../api/friends'
import { timeAgo } from '../lib/format'
import { t } from '../lib/i18n'
import { faceOf } from '../lib/stats'
import { ConfirmDialog } from './Dialog'
import { Face } from './Face'
import { Alert, Button, Card, CardTitle, Spinner } from './ui'

/** People who asked to join, with the answers. */
export function JoinRequestsCard({ id }: { id: string }) {
  const { data, error } = useQuery(joinRequestsQuery(id))
  const answer = useAnswer(id)
  const [sure, setSure] = useState<JoinRequest>()
  const all = data?.requests ?? []
  const waiting = all.filter((r) => r.state === 'waiting')
  const done = all.filter((r) => r.state !== 'waiting').slice(0, 10)
  const open = !!data?.hasAllowlist && !data.allowlistOn
  const approve = (r: JoinRequest) => answer.mutate({ request: r.id, approve: true })
  return (
    <Card className="lg:col-span-2">
      <CardTitle>{t('joinRequests:whoWantsToJoin')}</CardTitle>
      <div className="flex flex-col gap-4 text-sm">
        {error && <Alert tone="critical">{error.message}</Alert>}
        {!data && !error && <Spinner />}
        {data && !waiting.length && <p className="text-muted">{t('joinRequests:nobodyIsWaiting')}</p>}
        {waiting.length > 0 && open && (
          <Alert tone="warning" title={t('joinRequests:theWhitelistIsOff')}>
            {t('joinRequests:anyoneCanJoinAnyway')}
          </Alert>
        )}
        {answer.error && <Alert tone="critical">{answer.error.message}</Alert>}
        {waiting.length > 0 && (
          <ul className="flex flex-col gap-3">
            {waiting.map((r) => (
              <li key={r.id} className="flex flex-wrap items-start gap-3 rounded-xl border border-border p-3">
                <Face src={faceOf(id, r.accountId)} name={r.name} className="size-12" />
                <div className="min-w-0 flex-1 basis-48">
                  <p className="text-base font-medium break-words">{r.name}</p>
                  <p className="text-muted">
                    {[
                      r.edition === 'java' && t('joinRequests:java'),
                      r.edition === 'bedrock' && t('joinRequests:bedrock'),
                      timeAgo(r.createdAt),
                    ]
                      .filter(Boolean)
                      .join(' · ')}
                  </p>
                  {r.message && <p className="mt-1 break-words">“{r.message}”</p>}
                  {!r.checked && <p className="mt-1 text-warn">{t('joinRequests:nameNotConfirmed')}</p>}
                </div>
                <div className="flex gap-2">
                  <Button
                    aria-label={t('joinRequests:approveName', { name: r.name })}
                    loading={answer.isPending && answer.variables.request === r.id && answer.variables.approve}
                    disabled={answer.isPending}
                    onClick={() => (open ? setSure(r) : approve(r))}
                  >
                    {t('joinRequests:approve')}
                  </Button>
                  <Button
                    variant="secondary"
                    aria-label={t('joinRequests:declineName', { name: r.name })}
                    disabled={answer.isPending}
                    onClick={() => answer.mutate({ request: r.id, approve: false })}
                  >
                    {t('joinRequests:decline')}
                  </Button>
                </div>
              </li>
            ))}
          </ul>
        )}
        {done.length > 0 && (
          <details>
            <summary className="flex min-h-11 cursor-pointer items-center font-medium">
              {t('joinRequests:earlierRequests')}
            </summary>
            <ul className="flex flex-col gap-1">
              {done.map((r) => (
                <li key={r.id} className="break-words">
                  {r.state === 'approved'
                    ? t('joinRequests:wasLetIn', { name: r.name, by: r.decidedBy })
                    : t('joinRequests:wasDeclined', { name: r.name, by: r.decidedBy })}
                </li>
              ))}
            </ul>
          </details>
        )}
      </div>
      <ConfirmDialog
        open={!!sure}
        onClose={() => setSure(undefined)}
        onConfirm={() => {
          if (sure) approve(sure)
          setSure(undefined)
        }}
        title={t('joinRequests:approveWhileOpen', { name: sure?.name })}
        confirmLabel={t('joinRequests:approve')}
      >
        {t('joinRequests:whatApprovingDoes', { name: sure?.name })}
      </ConfirmDialog>
    </Card>
  )
}
