// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { CircleCheck, CircleHelp, CircleMinus, CircleX } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { instanceQuery, useInstanceAction } from '../api/instances'
import { useForwarding, useNetworkCheck, useOpenFirewall, type CheckStep } from '../api/network'
import { can } from '../lib/permissions'
import { CopyLine } from './CopyLine'
import { Alert, Button, Card, CardTitle, Spinner } from './ui'
import { Trans } from './Trans'
import { t } from '../lib/i18n'

const marks: Record<CheckStep['status'], { Icon: typeof CircleCheck; cls: string; text: string }> = {
  ok: { Icon: CircleCheck, cls: 'text-ok', text: t('connectionCheck:good') },
  fail: { Icon: CircleX, cls: 'text-danger', text: t('connectionCheck:problem') },
  unsure: { Icon: CircleHelp, cls: 'text-warn', text: t('connectionCheck:couldNotTell') },
  skipped: { Icon: CircleMinus, cls: 'text-muted', text: t('connectionCheck:notChecked') },
}

/** The "Check connection" button and its checklist. */
export function ConnectionCheck({
  id,
  isAdmin,
  site,
  tunnel,
}: {
  id: string
  isAdmin: boolean
  site: string
  tunnel?: boolean
}) {
  const { data: inst } = useQuery(instanceQuery(id))
  const check = useNetworkCheck(id)
  // check-host.net publishes every test, so that one has to be chosen.
  const [outside, setOutside] = useState(site === 'mcstatus.io')
  if (!inst) return null
  const failed = check.data?.some((s) => s.status === 'fail')
  const unsure = check.data?.some((s) => s.status === 'unsure' || s.status === 'skipped')
  return (
    <Card className="lg:col-span-2">
      <CardTitle>{t('connectionCheck:friendsCantConnect')}</CardTitle>
      <div className="flex flex-col gap-4 text-sm">
        <p>{t('connectionCheck:thePanelChecksEverythingBetween')}</p>
        {tunnel ? (
          <p className="text-muted">{t('connectionCheck:throughTheTunnel')}</p>
        ) : site ? (
          <label className="flex min-h-11 items-start gap-3">
            <input
              type="checkbox"
              className="mt-0.5 size-5 shrink-0 accent-accent"
              checked={outside}
              disabled={check.isPending}
              onChange={(e) => setOutside(e.target.checked)}
            />
            <span>
              <Trans
                i18nKey="connectionCheck:alsoTestFromTheInternet"
                values={{
                  value:
                    site === 'mcstatus.io'
                      ? t('connectionCheck:thisSendsYourPublicAddress')
                      : t('connectionCheck:thisSendsYourPublicAddress2'),
                }}
                components={{ 1: <span className="block text-muted" /> }}
              />
            </span>
          </label>
        ) : (
          <p className="text-muted">{t('connectionCheck:noWebsiteCanTestThis')}</p>
        )}
        <div>
          <Button loading={check.isPending} onClick={() => check.mutate(outside && !!site && !tunnel)}>
            {check.data ? t('connectionCheck:checkAgain') : t('connectionCheck:checkConnection')}
          </Button>
        </div>
        {check.isPending && <Spinner label={t('connectionCheck:checkingThisCanTakeUp')} />}
        {check.error && <Alert tone="critical">{check.error.message}</Alert>}
        {check.data && !check.isPending && (
          <div role="status" className="flex flex-col gap-4">
            <p className="font-medium">
              {failed
                ? t('connectionCheck:foundAProblemFixIt')
                : unsure
                  ? t('connectionCheck:noProblemFoundButNot')
                  : t('connectionCheck:everythingWorksFriendsCanJoin')}
            </p>
            <StepList
              steps={check.data}
              fix={(s) => (
                <FixButton
                  action={s.action}
                  id={id}
                  isAdmin={isAdmin}
                  canStart={can(inst, 'power')}
                  onFixed={() => check.mutate(outside && !!site && !tunnel)}
                />
              )}
            />
            {!tunnel && <Alert tone="info">{t('connectionCheck:testingYourOwnInternetAddress')}</Alert>}
          </div>
        )}
      </div>
    </Card>
  )
}

/** The findings of a check, each with a button that fixes it when there is one. */
export function StepList({ steps, fix }: { steps: CheckStep[]; fix: (s: CheckStep) => ReactNode }) {
  return (
    <ol className="flex flex-col gap-3">
      {steps.map((s) => (
        <StepRow key={s.id} step={s} fix={fix(s)} />
      ))}
    </ol>
  )
}

function StepRow({ step: s, fix }: { step: CheckStep; fix: ReactNode }) {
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
        {s.command && <CopyLine text={s.command} label={t('connectionCheck:copyTheCommand')} />}
        {fix}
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
          <p className="text-muted">{t('connectionCheck:startingCheckAgainWhenThe')}</p>
        ) : (
          <div>
            <Button
              variant="secondary"
              loading={power.isPending}
              onClick={() => power.mutate({ action: 'start' }, { onSuccess: () => setStarted(true) })}
            >
              {t('connectionCheck:startTheServer')}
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
            {t('connectionCheck:openThePortInThe')}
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
            {t('connectionCheck:askMyRouterToOpen')}
          </Button>
        </div>
        {forward.data?.forwarding.state === 'failed' && (
          <Alert tone="warning">
            {t('connectionCheck:theStepsAreUnderYour', { message: forward.data.forwarding.message })}
          </Alert>
        )}
        {forward.error && <Alert tone="critical">{forward.error.message}</Alert>}
      </div>
    )
  if (action === 'duckdns')
    return (
      <Link to="/network" className="text-accent underline">
        {t('connectionCheck:openTheNetworkSettings')}
      </Link>
    )
  return null
}
