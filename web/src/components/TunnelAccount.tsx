// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { ExternalLink } from 'lucide-react'
import { useState } from 'react'
import { tunnelAccountQuery, useTunnelAccount, type TunnelAccount } from '../api/tunnels'
import { t } from '../lib/i18n'
import { ConfirmDialog } from './Dialog'
import { Alert, Button, Card, CardTitle, Spinner } from './ui'

/** Connecting the owner's playit.gg account, once for all servers. */
export function TunnelAccountCard() {
  const { data, error } = useQuery(tunnelAccountQuery)
  const [left, setLeft] = useState(false)
  return (
    <Card>
      <CardTitle>{t('tunnel:accountTitle')}</CardTitle>
      {error ? (
        <Alert tone="critical">{error.message}</Alert>
      ) : !data ? (
        <Spinner />
      ) : data.connected ? (
        <Connected account={data} onLeft={setLeft} />
      ) : (
        <div className="flex flex-col gap-4 text-sm">
          <p className="max-w-prose">{t('tunnel:accountIntro')}</p>
          {left && <Alert tone="warning">{t('tunnel:disconnectLeft')}</Alert>}
          <TunnelConnect />
        </div>
      )}
    </Card>
  )
}

/** The steps to connect an account. It never asks for a password. */
export function TunnelConnect() {
  const { data } = useQuery(tunnelAccountQuery)
  const { connect, cancel } = useTunnelAccount()
  const ended = data?.linkState === 'rejected' || data?.linkState === 'expired'
  if (data?.linkUrl && !ended)
    return (
      <div className="flex flex-col gap-4 text-sm">
        <ol className="flex list-decimal flex-col gap-2 pl-5">
          <li>{t('tunnel:stepOpen')}</li>
          <li>{t('tunnel:stepSignIn')}</li>
          <li>{t('tunnel:stepApprove')}</li>
        </ol>
        <div className="flex flex-wrap items-center gap-2">
          <a
            href={data.linkUrl}
            target="_blank"
            rel="noreferrer"
            className="inline-flex min-h-11 items-center gap-2 rounded-lg bg-accent px-4 font-medium text-accent-fg hover:brightness-110"
          >
            {t('tunnel:openPlayit')} <ExternalLink className="size-4" aria-hidden />
          </a>
          <Button variant="ghost" loading={cancel.isPending} onClick={() => cancel.mutate()}>
            {t('tunnel:stopConnecting')}
          </Button>
        </div>
        <Spinner label={t(data.linkState === 'opened' ? 'tunnel:waitingApprove' : 'tunnel:waitingOpen')} />
        {data.linkError && <Alert tone="warning">{t('tunnel:linkTrouble', { message: data.linkError })}</Alert>}
      </div>
    )
  return (
    <div className="flex flex-col items-start gap-3 text-sm">
      {data?.linkState === 'rejected' && <Alert tone="warning">{t('tunnel:linkRejected')}</Alert>}
      {data?.linkState === 'expired' && <Alert tone="warning">{t('tunnel:linkExpired')}</Alert>}
      <Button loading={connect.isPending} onClick={() => connect.mutate()}>
        {t('tunnel:connect')}
      </Button>
      <p className="max-w-prose text-muted">{t('tunnel:connectHint')}</p>
      {connect.error && <Alert tone="critical">{connect.error.message}</Alert>}
    </div>
  )
}

function Connected({ account: a, onLeft }: { account: TunnelAccount; onLeft: (v: boolean) => void }) {
  const { disconnect } = useTunnelAccount()
  const [asked, setAsked] = useState(false)
  return (
    <div className="flex flex-col gap-4 text-sm">
      <p role="status">
        {t('tunnel:connected')}{' '}
        {a.servers.length ? t('tunnel:usedBy', { count: a.servers.length }) : t('tunnel:usedByNone')}
      </p>
      {a.problem ? (
        <Alert tone={a.problem === 'offline' || a.problem === 'not_ready' ? 'warning' : 'critical'}>{a.message}</Alert>
      ) : (
        a.known && (
          <>
            {a.guest && <Alert tone="warning">{t('tunnel:guest')}</Alert>}
            {!a.guest && !a.verified && <Alert tone="warning">{t('tunnel:unverified')}</Alert>}
            <p className="text-muted">{a.paid ? t('tunnel:planPaid') : t('tunnel:planFree')}</p>
          </>
        )
      )}
      {a.notices.map((n) => (
        <Alert key={n.text} tone={n.urgent ? 'warning' : 'info'} title={t('tunnel:playitSays')}>
          {n.text}{' '}
          {n.link && (
            <a href={n.link} target="_blank" rel="noreferrer" className="text-accent underline">
              {t('tunnel:openPlayit')}
            </a>
          )}
        </Alert>
      ))}
      {disconnect.error && <Alert tone="critical">{disconnect.error.message}</Alert>}
      <Button variant="secondary" className="self-start" onClick={() => setAsked(true)}>
        {t('tunnel:disconnect')}
      </Button>
      <ConfirmDialog
        open={asked}
        danger
        title={t('tunnel:disconnectTitle')}
        confirmLabel={t('tunnel:disconnect')}
        pending={disconnect.isPending}
        onClose={() => setAsked(false)}
        onConfirm={() =>
          disconnect.mutate(undefined, { onSuccess: (r) => onLeft(r.left), onSettled: () => setAsked(false) })
        }
      >
        <p>{a.servers.length ? t('tunnel:disconnectUsed') : t('tunnel:disconnectUnused')}</p>
        <p className="text-muted">{t('tunnel:disconnectThere')}</p>
      </ConfirmDialog>
    </div>
  )
}
