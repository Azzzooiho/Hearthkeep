// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useState } from 'react'
import { joinSiteQuery, useJoinSite, type JoinSite } from '../api/friends'
import type { CheckStep } from '../api/network'
import { t } from '../lib/i18n'
import { StepList } from './ConnectionCheck'
import { Toggle } from './forms'
import { Trans } from './Trans'
import { Alert, Button, Card, CardTitle, Field, Spinner } from './ui'

/** The public join page: a small website next to the panel. */
export function JoinSiteCard() {
  const { data, error } = useQuery(joinSiteQuery)
  return (
    <Card>
      <CardTitle>{t('joinSite:publicJoinPage')}</CardTitle>
      {error ? (
        <Alert tone="critical">{error.message}</Alert>
      ) : data ? (
        <Site key={data.port} site={data} />
      ) : (
        <Spinner />
      )}
    </Card>
  )
}

function Site({ site: s }: { site: JoinSite }) {
  const { save, check, firewall } = useJoinSite()
  const [port, setPort] = useState(String(s.port))
  const [outside, setOutside] = useState(false)
  const number = Number(port)
  const bad = !/^\d+$/.test(port) || number < 1024 || number > 65535
  // A port that was refused says so next to the port, until another one is typed.
  const portRefused = save.error && save.variables.port !== s.port ? save.error.message : undefined
  const set = (over: Partial<{ enabled: boolean; port: number; forward: boolean }>) =>
    save.mutate({ enabled: s.enabled, port: s.port, forward: s.forwarding.enabled, ...over })
  return (
    <div className="flex flex-col gap-4 text-sm">
      <p>{t('joinSite:friendsOpenYourLinks')}</p>
      <p className="text-muted">{t('joinSite:whatItIsNot')}</p>
      {!s.hasName && !s.enabled && <Alert>{t('joinSite:setUpDuckdnsFirst')}</Alert>}
      <Toggle
        label={t('joinSite:turnOnThePage')}
        hint={t('joinSite:itNeedsOnePort', { port: s.port })}
        checked={s.enabled}
        disabled={save.isPending || (!s.hasName && !s.enabled)}
        onChange={(enabled) => set({ enabled })}
      />
      {save.error && !portRefused && <Alert tone="critical">{save.error.message}</Alert>}
      {s.enabled && (
        <>
          {s.state === 'working' && <Spinner label={t('joinSite:gettingASecureAddress')} />}
          {s.state === 'failed' && (
            <Alert tone="critical" title={t('joinSite:thePageIsNotWorking')}>
              {s.problem}
            </Alert>
          )}
          {s.state === 'closed' && <Alert tone="warning">{t('joinSite:gatesClosed')}</Alert>}
          {s.state === 'on' && (
            <div role="status" className="flex flex-col gap-1">
              <p>
                <Trans
                  i18nKey="joinSite:thePageIsAt"
                  values={{ url: s.url }}
                  components={{ 1: <code className="font-mono break-all" /> }}
                />
              </p>
              <p className="text-muted">
                <Trans
                  i18nKey="joinSite:thisIsOnlyTheStart"
                  components={{
                    1: <Link to="/instances" className="text-accent underline" />,
                    2: <strong />,
                    3: <strong />,
                  }}
                />
              </p>
            </div>
          )}
          <Alert tone="info" title={t('joinSite:goodToKnow')}>
            {t('joinSite:theLinkShowsYourAddress')}
          </Alert>
          <Toggle
            label={t('joinSite:openThePortOnMyRouter')}
            hint={t('joinSite:onlyThisPort')}
            checked={s.forwarding.enabled}
            disabled={save.isPending}
            onChange={(forward) => set({ forward })}
          />
          {s.forwarding.state === 'failed' && (
            <Alert tone="warning" title={t('joinSite:yourRouterDidNotOpen')}>
              {s.forwarding.message} {t('joinSite:addARule', { port: s.port })}
            </Alert>
          )}
          {!s.forwarding.enabled && <p className="text-muted">{t('joinSite:addARule', { port: s.port })}</p>}
          <label className="flex min-h-11 items-start gap-3">
            <input
              type="checkbox"
              className="mt-0.5 size-5 shrink-0 accent-accent"
              checked={outside}
              disabled={check.isPending}
              onChange={(e) => setOutside(e.target.checked)}
            />
            <span>
              {t('joinSite:testFromTheInternet')}
              <span className="block text-muted">{t('joinSite:checkHostPublishes')}</span>
            </span>
          </label>
          <div>
            <Button variant="secondary" loading={check.isPending} onClick={() => check.mutate(outside)}>
              {t('joinSite:checkThePage')}
            </Button>
          </div>
          {check.error && <Alert tone="critical">{check.error.message}</Alert>}
          {check.data && !check.isPending && (
            <StepList
              steps={check.data}
              fix={(step: CheckStep) =>
                step.action === 'firewall' ? (
                  <div>
                    <Button
                      variant="secondary"
                      loading={firewall.isPending}
                      onClick={() => firewall.mutate(undefined, { onSuccess: () => check.mutate(outside) })}
                    >
                      {t('connectionCheck:openThePortInThe')}
                    </Button>
                    {firewall.error && <Alert tone="critical">{firewall.error.message}</Alert>}
                  </div>
                ) : step.action === 'forward' && !s.forwarding.enabled ? (
                  <div>
                    <Button variant="secondary" loading={save.isPending} onClick={() => set({ forward: true })}>
                      {t('connectionCheck:askMyRouterToOpen')}
                    </Button>
                  </div>
                ) : null
              }
            />
          )}
        </>
      )}
      <details>
        <summary className="flex min-h-11 cursor-pointer items-center font-medium">{t('joinSite:advanced')}</summary>
        <div className="flex flex-wrap items-end gap-2">
          <Field
            label={t('joinSite:port')}
            inputMode="numeric"
            value={port}
            error={bad ? t('network:portsMustBeBetween1024') : portRefused}
            onChange={(e) => {
              setPort(e.target.value.replace(/\D/g, ''))
              if (portRefused) save.reset()
            }}
          />
          <Button
            variant="secondary"
            disabled={bad || number === s.port}
            loading={save.isPending}
            onClick={() => set({ port: number })}
          >
            {t('joinSite:savePort')}
          </Button>
        </div>
        <p className="mt-2 text-muted">{t('joinSite:oldLinksStop')}</p>
      </details>
    </div>
  )
}
