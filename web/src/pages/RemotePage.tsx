// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import clsx from 'clsx'
import { useCallback, useState, type ReactNode } from 'react'
import { statusQuery } from '../api/hooks'
import { remoteQuery, useRemoteAction, type RemoteView } from '../api/remote'
import { CopyLine } from '../components/CopyLine'
import { ConfirmDialog } from '../components/Dialog'
import { Alert, Button, Card, CardTitle, Spinner } from '../components/ui'
import { Trans } from '../components/Trans'
import { t } from '../lib/i18n'

const guideURL = 'https://github.com/Azzzooiho/hearthkeep/blob/main/docs/remote-access.md'
const day = 24 * 3600 * 1000

/** Admin page: reaching the machine from anywhere with Tailscale. */
export function RemotePage() {
  const { data, error } = useQuery(remoteQuery)
  return (
    <div className="flex flex-col gap-5">
      <h1 className="text-2xl font-semibold tracking-tight">{t('remote:remoteAccess')}</h1>
      <p className="max-w-prose text-muted">{t('remote:tailscaleIsAFreeApp')}</p>
      {data ? (
        <>
          <TailscaleCard v={data} />
          {data.state === 'connected' && <ShareCard />}
          <OtherWays />
        </>
      ) : error ? (
        <Alert tone="critical">{error.message}</Alert>
      ) : (
        <Spinner />
      )}
    </div>
  )
}

type Light = 'ok' | 'wait' | 'off'

function light(v: RemoteView): [Light, string] {
  switch (v.state) {
    case 'connected':
      return v.online ? ['ok', t('remote:connected')] : ['wait', t('remote:setUpButNotIn')]
    case 'installing':
      return ['wait', t('remote:installing')]
    case 'starting':
      return ['wait', t('remote:starting')]
    case 'approval':
      return ['wait', t('remote:waitingForApproval')]
    case 'signed-out':
      return ['off', v.signInUrl ? t('remote:waitingForYouToSign') : t('remote:notSignedIn')]
    case 'paused':
      return ['off', t('remote:paused')]
    case 'off':
      return ['off', t('remote:installedButNotRunning')]
    default:
      return ['off', t('remote:notInstalled')]
  }
}

const colors: Record<Light, string> = { ok: 'bg-ok', wait: 'bg-warn', off: 'bg-muted' }

const questions = {
  pause: {
    title: t('remote:pauseTailscale'),
    label: t('remote:pause'),
    text: t('remote:nobodyCanReachThisMachine'),
  },
  'sign-out': {
    title: t('remote:signOutOfTailscale'),
    label: t('remote:signOut'),
    text: t('remote:thisMachineLeavesYourTailscale'),
  },
}

function TailscaleCard({ v }: { v: RemoteView }) {
  const act = useRemoteAction()
  const container = useQuery(statusQuery).data?.container
  const [ask, setAsk] = useState<keyof typeof questions | null>(null)
  const close = useCallback(() => setAsk(null), [])
  const [color, text] = light(v)
  const [now] = useState(() => Date.now())
  const expires = v.keyExpiry ? new Date(v.keyExpiry) : null
  const button = (action: Parameters<typeof act.mutate>[0], label: string) => (
    <Button loading={act.isPending} disabled={!v.canChange} onClick={() => act.mutate(action)}>
      {label}
    </Button>
  )
  return (
    <Card>
      <CardTitle>{t('remote:tailscale')}</CardTitle>
      <div className="flex flex-col gap-4">
        <p role="status" className="flex items-center gap-2 font-medium">
          <span className={clsx('size-3 shrink-0 rounded-full', colors[color])} aria-hidden />
          {text}
        </p>
        {!v.canChange && !container && <Alert tone="warning">{t('remote:thePanelsHelperServiceIs')}</Alert>}
        {container && v.state !== 'missing' && <p className="text-sm text-muted">{t('remote:dockerControl')}</p>}
        {v.installError && (
          <Alert tone="critical" title={t('remote:theInstallationDidNotWork')}>
            {v.installError}
          </Alert>
        )}

        {v.state === 'missing' && container && (
          <>
            <p>{t('remote:dockerIntro')}</p>
            <CopyLine text={t('remote:dockerInstall')} />
            <CopyLine text={t('remote:dockerUp')} />
            <p className="text-sm text-muted">{t('remote:dockerAfter')}</p>
          </>
        )}
        {v.state === 'missing' && !container && (
          <>
            <p>{t('remote:thisInstallsTailscaleFromIts')}</p>
            <div>{button('install', t('remote:installTailscale'))}</div>
          </>
        )}
        {(v.state === 'signed-out' || v.state === 'starting') &&
          (v.signInUrl ? (
            <>
              <p>{t('remote:openTailscalesPageAndSign')}</p>
              <div>
                <a
                  href={v.signInUrl}
                  target="_blank"
                  rel="noreferrer"
                  className="inline-flex min-h-11 items-center rounded-lg bg-accent px-4 text-sm font-medium text-accent-fg hover:brightness-110"
                >
                  {t('remote:openTheSignInPage')}
                </a>
              </div>
            </>
          ) : v.state === 'signed-out' ? (
            <>
              <p>{t('remote:nextConnectThisMachineTo')}</p>
              <div>{button('sign-in', t('remote:signIn'))}</div>
            </>
          ) : null)}
        {v.state === 'approval' && (
          <p>
            <Trans i18nKey="remote:yourTailscaleAccountAsksFor" components={{ 1: <strong /> }} />
          </p>
        )}
        {v.state === 'paused' && <div>{button('resume', t('remote:connectAgain'))}</div>}
        {v.state === 'off' && <p>{t('remote:tailscalesServiceIsStoppedRestart')}</p>}

        {v.state === 'connected' && (
          <>
            {v.address && (
              <Part title={t('remote:thisMachinesTailscaleAddress')}>
                <CopyLine text={v.address} />
                <p className="text-sm text-muted">
                  <Trans i18nKey="remote:eachServersHowToJoin" components={{ 1: <strong /> }} />
                </p>
              </Part>
            )}
            {v.panelUrl && (
              <Part title={t('remote:thisPanelFromYourOwn')}>
                <CopyLine text={v.panelUrl} />
                <p className="text-sm text-muted">{t('remote:worksOnEveryDeviceWhere')}</p>
              </Part>
            )}
            {v.account && <p className="text-sm text-muted">{t('remote:account', { account: v.account })}</p>}
            {expires && (
              <Alert tone={expires.getTime() - now < 14 * day ? 'warning' : 'info'} title={t('remote:signInRunsOut')}>
                <Trans
                  i18nKey="remote:onThisMachineHasTo"
                  values={{ value: expires.toLocaleDateString() }}
                  components={{ 1: <strong />, 2: <strong /> }}
                />
              </Alert>
            )}
          </>
        )}
        {(v.problems ?? []).length > 0 && (
          <Alert tone="warning" title={t('remote:tailscaleReports')}>
            <ul className="list-disc pl-4">
              {v.problems?.map((p) => (
                <li key={p}>{p}</li>
              ))}
            </ul>
          </Alert>
        )}
        {act.error && !ask && <Alert tone="critical">{act.error.message}</Alert>}
        {(v.state === 'connected' || v.state === 'paused') && (
          <div className="flex flex-wrap gap-2">
            {v.state === 'connected' && (
              <Button variant="secondary" disabled={!v.canChange} onClick={() => setAsk('pause')}>
                {t('remote:pause')}
              </Button>
            )}
            <Button variant="secondary" disabled={!v.canChange} onClick={() => setAsk('sign-out')}>
              {t('remote:signOut')}
            </Button>
          </div>
        )}
      </div>
      <ConfirmDialog
        open={ask !== null}
        onClose={close}
        title={ask ? questions[ask].title : ''}
        confirmLabel={ask ? questions[ask].label : ''}
        danger
        pending={act.isPending}
        error={act.error?.message}
        onConfirm={() => ask && act.mutate(ask, { onSuccess: close })}
      >
        <p>{ask && questions[ask].text}</p>
        <p>{t('remote:ifYouAreUsingThis')}</p>
      </ConfirmDialog>
    </Card>
  )
}

function Part({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="flex flex-col gap-2">
      <h3 className="text-sm font-medium">{title}</h3>
      {children}
    </section>
  )
}

function Link({ href, children }: { href: string; children: ReactNode }) {
  return (
    <a className="underline" href={href} target="_blank" rel="noreferrer">
      {children}
    </a>
  )
}

function ShareCard() {
  return (
    <Card>
      <CardTitle>{t('remote:letYourFriendsIn')}</CardTitle>
      <div className="flex flex-col gap-4">
        <ol className="flex list-decimal flex-col gap-2 pl-5">
          <li>
            <Trans
              i18nKey="remote:openTailscalesListOfMachines"
              components={{ 1: <Link href="https://login.tailscale.com/admin/machines">{null}</Link> }}
            />
          </li>
          <li>
            <Trans i18nKey="remote:findThisMachineOpenIts" components={{ 1: <strong /> }} />
          </li>
          <li>{t('remote:copyTheInvitationLinkAnd')}</li>
          <li>{t('remote:yourFriendInstallsTailscaleSigns')}</li>
          <li>
            <Trans i18nKey="remote:sendThemTheAddressFrom" components={{ 1: <strong /> }} />
          </li>
        </ol>
        <Alert tone="info">{t('remote:friendsOnlyReachThisMachine')}</Alert>
      </div>
    </Card>
  )
}

function OtherWays() {
  return (
    <Card>
      <CardTitle>{t('remote:otherWays')}</CardTitle>
      <p>
        <Trans i18nKey="remote:ifTailscaleDoesNotSuit" components={{ 1: <Link href={guideURL}>{null}</Link> }} />
      </p>
    </Card>
  )
}
