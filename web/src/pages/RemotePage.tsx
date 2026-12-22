// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import clsx from 'clsx'
import { useCallback, useState, type ReactNode } from 'react'
import { remoteQuery, useRemoteAction, type RemoteView } from '../api/remote'
import { CopyLine } from '../components/CopyLine'
import { ConfirmDialog } from '../components/Dialog'
import { Alert, Button, Card, CardTitle, Spinner } from '../components/ui'

const guideURL = 'https://github.com/Azzzooiho/hearthkeep/blob/main/docs/remote-access.md'
const day = 24 * 3600 * 1000

/** Admin page: reaching the machine from anywhere with Tailscale. */
export function RemotePage() {
  const { data, error } = useQuery(remoteQuery)
  return (
    <div className="flex flex-col gap-5">
      <h1 className="text-2xl font-semibold tracking-tight">Remote access</h1>
      <p className="max-w-prose text-muted">
        Tailscale is a free app that connects your devices privately over the internet. With it, you and your friends
        can reach this machine from anywhere, without changing anything on your router.
      </p>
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
      return v.online ? ['ok', 'Connected'] : ['wait', 'Set up, but not in touch with Tailscale right now']
    case 'installing':
      return ['wait', 'Installing…']
    case 'starting':
      return ['wait', 'Starting…']
    case 'approval':
      return ['wait', 'Waiting for approval']
    case 'signed-out':
      return ['off', v.signInUrl ? 'Waiting for you to sign in' : 'Not signed in']
    case 'paused':
      return ['off', 'Paused']
    case 'off':
      return ['off', 'Installed, but not running']
    default:
      return ['off', 'Not installed']
  }
}

const colors: Record<Light, string> = { ok: 'bg-ok', wait: 'bg-warn', off: 'bg-muted' }

const questions = {
  pause: {
    title: 'Pause Tailscale?',
    label: 'Pause',
    text: 'Nobody can reach this machine over Tailscale until you connect it again.',
  },
  'sign-out': {
    title: 'Sign out of Tailscale?',
    label: 'Sign out',
    text: 'This machine leaves your Tailscale account. To use it again you have to sign in again, and share it with your friends again.',
  },
}

function TailscaleCard({ v }: { v: RemoteView }) {
  const act = useRemoteAction()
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
      <CardTitle>Tailscale</CardTitle>
      <div className="flex flex-col gap-4">
        <p role="status" className="flex items-center gap-2 font-medium">
          <span className={clsx('size-3 shrink-0 rounded-full', colors[color])} aria-hidden />
          {text}
        </p>
        {!v.canChange && (
          <Alert tone="warning">
            The panel&apos;s helper service is not running on this machine, so these buttons do not work. Installing
            Hearthkeep again with the install command usually repairs this.
          </Alert>
        )}
        {v.installError && (
          <Alert tone="critical" title="The installation did not work">
            {v.installError}
          </Alert>
        )}

        {v.state === 'missing' && (
          <>
            <p>This installs Tailscale from its own official source. It takes about a minute.</p>
            <div>{button('install', 'Install Tailscale')}</div>
          </>
        )}
        {(v.state === 'signed-out' || v.state === 'starting') &&
          (v.signInUrl ? (
            <>
              <p>
                Open Tailscale&apos;s page and sign in, for example with Google. If you have no account yet, one is made
                for you. Then come back here: this page notices it by itself.
              </p>
              <div>
                <a
                  href={v.signInUrl}
                  target="_blank"
                  rel="noreferrer"
                  className="inline-flex min-h-11 items-center rounded-lg bg-accent px-4 text-sm font-medium text-accent-fg hover:brightness-110"
                >
                  Open the sign-in page
                </a>
              </div>
            </>
          ) : v.state === 'signed-out' ? (
            <>
              <p>Next, connect this machine to your Tailscale account.</p>
              <div>{button('sign-in', 'Sign in')}</div>
            </>
          ) : null)}
        {v.state === 'approval' && (
          <p>
            Your Tailscale account asks for new machines to be approved. Open Tailscale&apos;s admin page, find this
            machine under <strong>Machines</strong> and approve it.
          </p>
        )}
        {v.state === 'paused' && <div>{button('resume', 'Connect again')}</div>}
        {v.state === 'off' && (
          <p>
            Tailscale&apos;s service is stopped. Restart the machine; if that does not help, install Tailscale again.
          </p>
        )}

        {v.state === 'connected' && (
          <>
            {v.address && (
              <Part title="This machine's Tailscale address">
                <CopyLine text={v.address} />
                <p className="text-sm text-muted">
                  Each server&apos;s <strong>How to join</strong> page shows the full address for players.
                </p>
              </Part>
            )}
            {v.panelUrl && (
              <Part title="This panel, from your own devices">
                <CopyLine text={v.panelUrl} />
                <p className="text-sm text-muted">
                  Works on every device where you are signed in to Tailscale with the same account.
                </p>
              </Part>
            )}
            {v.account && <p className="text-sm text-muted">Account: {v.account}</p>}
            {expires && (
              <Alert tone={expires.getTime() - now < 14 * day ? 'warning' : 'info'} title="Sign-in runs out">
                On {expires.toLocaleDateString()} this machine has to sign in again. To avoid that, open
                Tailscale&apos;s admin page, find this machine under <strong>Machines</strong>, and choose{' '}
                <strong>Disable key expiry</strong> in its menu.
              </Alert>
            )}
          </>
        )}
        {(v.problems ?? []).length > 0 && (
          <Alert tone="warning" title="Tailscale reports">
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
                Pause
              </Button>
            )}
            <Button variant="secondary" disabled={!v.canChange} onClick={() => setAsk('sign-out')}>
              Sign out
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
        <p>
          If you are using this panel over Tailscale right now, you lose this page too, and have to come back from your
          home network.
        </p>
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
      <CardTitle>Let your friends in</CardTitle>
      <div className="flex flex-col gap-4">
        <ol className="flex list-decimal flex-col gap-2 pl-5">
          <li>
            Open <Link href="https://login.tailscale.com/admin/machines">Tailscale&apos;s list of machines</Link>.
          </li>
          <li>
            Find this machine, open its menu (the three dots) and choose <strong>Share</strong>.
          </li>
          <li>Copy the invitation link and send it to your friend.</li>
          <li>Your friend installs Tailscale, signs in with their own account and opens the link.</li>
          <li>
            Send them the address from the server&apos;s <strong>How to join</strong> page.
          </li>
        </ol>
        <Alert tone="info">
          Friends only reach this machine, not your other devices. They can also open this panel&apos;s login page, so
          use a strong password and turn on two-step login. You can take the access back in the same menu at any time.
        </Alert>
      </div>
    </Card>
  )
}

function OtherWays() {
  return (
    <Card>
      <CardTitle>Other ways</CardTitle>
      <p>
        If Tailscale does not suit you, ZeroTier does something similar and you can run all of it yourself. The panel
        does not install it, but <Link href={guideURL}>the guide explains how to set it up</Link>.
      </p>
    </Card>
  )
}
