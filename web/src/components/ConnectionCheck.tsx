// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { CircleCheck, CircleHelp, CircleMinus, CircleX } from 'lucide-react'
import { useState } from 'react'
import { instanceQuery, useInstanceAction } from '../api/instances'
import { useForwarding, useNetworkCheck, useOpenFirewall, type CheckStep } from '../api/network'
import { can } from '../lib/permissions'
import { CopyLine } from './CopyLine'
import { Alert, Button, Card, CardTitle, Spinner } from './ui'

const marks: Record<CheckStep['status'], { Icon: typeof CircleCheck; cls: string; text: string }> = {
  ok: { Icon: CircleCheck, cls: 'text-ok', text: 'Good' },
  fail: { Icon: CircleX, cls: 'text-danger', text: 'Problem' },
  unsure: { Icon: CircleHelp, cls: 'text-warn', text: 'Could not tell' },
  skipped: { Icon: CircleMinus, cls: 'text-muted', text: 'Not checked' },
}

/** The "Check connection" button and its checklist. */
export function ConnectionCheck({ id, isAdmin, site }: { id: string; isAdmin: boolean; site: string }) {
  const { data: inst } = useQuery(instanceQuery(id))
  const check = useNetworkCheck(id)
  // check-host.net publishes every test, so that one has to be chosen.
  const [outside, setOutside] = useState(site === 'mcstatus.io')
  if (!inst) return null
  const failed = check.data?.some((s) => s.status === 'fail')
  const unsure = check.data?.some((s) => s.status === 'unsure' || s.status === 'skipped')
  return (
    <Card className="lg:col-span-2">
      <CardTitle>Friends can't connect?</CardTitle>
      <div className="flex flex-col gap-4 text-sm">
        <p>
          The panel checks everything between your friends and this server, one thing after the other, and tells you
          what to fix. The server must be running.
        </p>
        {site ? (
          <label className="flex min-h-11 items-start gap-3">
            <input
              type="checkbox"
              className="mt-0.5 size-5 shrink-0 accent-accent"
              checked={outside}
              disabled={check.isPending}
              onChange={(e) => setOutside(e.target.checked)}
            />
            <span>
              Also test from the internet
              <span className="block text-muted">
                {site === 'mcstatus.io'
                  ? "This sends your public address and the server's port to mcstatus.io, which tries to connect."
                  : "This sends your public address and the server's port to check-host.net, which tries to connect from a few countries. That site keeps each test, with your address, on a page anyone with the link can open."}
              </span>
            </span>
          </label>
        ) : (
          <p className="text-muted">
            No website can test this game from the internet, so the panel checks everything else. Ask a friend to try.
          </p>
        )}
        <div>
          <Button loading={check.isPending} onClick={() => check.mutate(outside && !!site)}>
            {check.data ? 'Check again' : 'Check connection'}
          </Button>
        </div>
        {check.isPending && <Spinner label="Checking. This can take up to two minutes" />}
        {check.error && <Alert tone="critical">{check.error.message}</Alert>}
        {check.data && !check.isPending && (
          <div role="status" className="flex flex-col gap-4">
            <p className="font-medium">
              {failed
                ? 'Found a problem. Fix it, then check again.'
                : unsure
                  ? 'No problem found, but not everything could be checked.'
                  : 'Everything works. Friends can join.'}
            </p>
            <ol className="flex flex-col gap-3">
              {check.data.map((s) => (
                <StepRow
                  key={s.id}
                  step={s}
                  id={id}
                  isAdmin={isAdmin}
                  canStart={can(inst, 'power')}
                  onFixed={() => check.mutate(outside && !!site)}
                />
              ))}
            </ol>
            <Alert tone="info">
              Testing your own internet address from inside your home often fails, even when it works for everyone else:
              many routers can't do it. To test it yourself, use a phone on mobile data with Wi-Fi off.
            </Alert>
          </div>
        )}
      </div>
    </Card>
  )
}

function StepRow({
  step: s,
  id,
  isAdmin,
  canStart,
  onFixed,
}: {
  step: CheckStep
  id: string
  isAdmin: boolean
  canStart: boolean
  onFixed: () => void
}) {
  const m = marks[s.status]
  return (
    <li className="flex gap-3">
      <m.Icon className={`mt-0.5 size-5 shrink-0 ${m.cls}`} role="img" aria-label={m.text} />
      <div className="flex min-w-0 flex-1 flex-col gap-2">
        <div>
          <p className={s.status === 'skipped' ? 'text-muted' : 'font-medium'}>{s.title}</p>
          {s.detail && <p className="text-muted">{s.detail}</p>}
        </div>
        {(s.fixes ?? []).length > 0 && (
          <ul className="list-disc pl-5">
            {(s.fixes ?? []).map((f) => (
              <li key={f}>{f}</li>
            ))}
          </ul>
        )}
        {s.command && <CopyLine text={s.command} label="Copy the command" />}
        <FixButton action={s.action} id={id} isAdmin={isAdmin} canStart={canStart} onFixed={onFixed} />
      </div>
    </li>
  )
}

function FixButton({
  action,
  id,
  isAdmin,
  canStart,
  onFixed,
}: {
  action: CheckStep['action']
  id: string
  isAdmin: boolean
  canStart: boolean
  onFixed: () => void
}) {
  const power = useInstanceAction(id)
  const firewall = useOpenFirewall(id)
  const forward = useForwarding(id)
  const [started, setStarted] = useState(false)
  if (action === 'start' && canStart)
    return (
      <div className="flex flex-col gap-2">
        {started ? (
          <p className="text-muted">Starting. Check again when the server is running.</p>
        ) : (
          <div>
            <Button
              variant="secondary"
              loading={power.isPending}
              onClick={() => power.mutate({ action: 'start' }, { onSuccess: () => setStarted(true) })}
            >
              Start the server
            </Button>
          </div>
        )}
        {power.error && <Alert tone="critical">{power.error.message}</Alert>}
      </div>
    )
  if (!isAdmin) return null
  if (action === 'firewall')
    return (
      <div className="flex flex-col gap-2">
        <div>
          <Button
            variant="secondary"
            loading={firewall.isPending}
            onClick={() => firewall.mutate(undefined, { onSuccess: onFixed })}
          >
            Open the port in the firewall
          </Button>
        </div>
        {firewall.error && <Alert tone="critical">{firewall.error.message}</Alert>}
      </div>
    )
  if (action === 'forward')
    return (
      <div className="flex flex-col gap-2">
        <div>
          <Button
            variant="secondary"
            loading={forward.isPending}
            onClick={() =>
              forward.mutate(true, {
                onSuccess: (v) => {
                  if (v.forwarding.state === 'ok') onFixed()
                },
              })
            }
          >
            Ask my router to open the port
          </Button>
        </div>
        {forward.data?.forwarding.state === 'failed' && (
          <Alert tone="warning">{forward.data.forwarding.message} The steps are under "Your router".</Alert>
        )}
        {forward.error && <Alert tone="critical">{forward.error.message}</Alert>}
      </div>
    )
  if (action === 'duckdns')
    return (
      <Link to="/network" className="text-accent underline">
        Open the network settings
      </Link>
    )
  return null
}
