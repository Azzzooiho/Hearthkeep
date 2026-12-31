// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { networkSettingsQuery, useNetworkSettings, type NetworkSettings } from '../api/network'
import { ConfirmDialog } from '../components/Dialog'
import { JoinSiteCard } from '../components/JoinSiteCard'
import { Toggle } from '../components/forms'
import { TunnelAccountCard } from '../components/TunnelAccount'
import { Alert, Button, Card, CardTitle, Field, Spinner } from '../components/ui'
import { Trans } from '../components/Trans'
import { t } from '../lib/i18n'

/** Admin page for the home connection's address and DuckDNS. */
export function NetworkPage() {
  const { data, isPending, error } = useQuery(networkSettingsQuery)
  const { lookup } = useNetworkSettings()
  return (
    <div className="flex flex-col gap-5">
      <h1 className="text-3xl leading-tight">{t('network:network')}</h1>
      {isPending ? (
        <Spinner label={t('network:loadingTheNetworkSettings')} />
      ) : error ? (
        <Alert tone="critical">{error.message}</Alert>
      ) : (
        <>
          <Card>
            <CardTitle>{t('network:yourInternetAddress')}</CardTitle>
            <div className="flex flex-col gap-4 text-sm">
              {data.publicLookup && (
                <p>
                  {data.publicIp ? (
                    <>
                      <Trans
                        i18nKey="network:theInternetSeesYourHome"
                        values={{ publicIp: data.publicIp }}
                        components={{ 1: <code className="font-mono" /> }}
                      />
                    </>
                  ) : (
                    t('network:yourPublicAddressCouldNot')
                  )}
                </p>
              )}
              <Toggle
                label={t('network:showMyInternetAddress')}
                hint={t('network:thePanelAsksApiIpify')}
                checked={data.publicLookup}
                disabled={lookup.isPending}
                onChange={(v) => lookup.mutate(v)}
              />
              {lookup.error && <Alert tone="critical">{lookup.error.message}</Alert>}
            </div>
          </Card>
          <TunnelAccountCard />
          <DuckCard duck={data.duckdns} />
          <JoinSiteCard />
        </>
      )}
    </div>
  )
}

const when = (item?: string) => (item ? new Date(item).toLocaleString() : '')

function DuckCard({ duck: d }: { duck: NetworkSettings['duckdns'] }) {
  const { duck, update } = useNetworkSettings()
  const [name, setName] = useState(d.name)
  const [token, setToken] = useState('')
  const [removing, setRemoving] = useState(false)
  const on = d.name !== '' && d.hasToken
  const submit = (e: FormEvent) => {
    e.preventDefault()
    duck.mutate({ name: name.trim(), token: token.trim() || undefined }, { onSuccess: () => setToken('') })
  }
  return (
    <Card>
      <CardTitle>{t('network:duckdnsANameThatKeeps')}</CardTitle>
      <div className="flex flex-col gap-4 text-sm">
        <p>
          <Trans i18nKey="network:yourInternetAddressCanChange" components={{ 1: <code className="font-mono" /> }} />
        </p>
        {!on && (
          <ol className="list-decimal pl-5">
            <li>
              <Trans
                i18nKey="network:openDuckdnsOrgAndSign"
                components={{
                  1: (
                    <a
                      href="https://www.duckdns.org"
                      target="_blank"
                      rel="noreferrer"
                      className="text-accent underline"
                    />
                  ),
                }}
              />
            </li>
            <li>{t('network:typeANameYouLike')}</li>
            <li>{t('network:copyTheNameAndThe')}</li>
          </ol>
        )}
        {on &&
          (d.error ? (
            <Alert tone="critical" title={t('network:theLastUpdateFailed')}>
              {d.error}. {d.updatedAt && t('network:itLastWorkedOn', { updatedAt: when(d.updatedAt) })}
            </Alert>
          ) : (
            <p role="status">
              <Trans
                i18nKey="network:duckdnsOrgPointsToThe"
                values={{
                  name: d.name,
                  ip: d.ip || t('network:yourHome'),
                  updatedAt: d.updatedAt && t('network:updatedOn', { updatedAt: when(d.updatedAt) }),
                }}
                components={{ 1: <strong /> }}
              />
            </p>
          ))}
        <form onSubmit={submit} className="flex flex-col gap-4">
          <Field
            label={t('network:name')}
            hint={t('network:thePartBeforeDuckdnsOrg')}
            placeholder={t('network:exampleName')}
            autoComplete="off"
            autoCapitalize="none"
            value={name}
            onChange={(e) => setName(e.target.value)}
          />
          <Field
            label={t('network:token')}
            type="password"
            autoComplete="off"
            hint={d.hasToken ? t('network:aTokenIsSavedLeave') : t('network:keepItPrivateItIs')}
            value={token}
            onChange={(e) => setToken(e.target.value)}
          />
          <div className="flex flex-wrap gap-2">
            <Button type="submit" loading={duck.isPending} disabled={!name.trim() || (!token.trim() && !d.hasToken)}>
              {t('network:saveAndTryIt')}
            </Button>
            {on && (
              <>
                <Button type="button" variant="secondary" loading={update.isPending} onClick={() => update.mutate()}>
                  {t('network:updateNow')}
                </Button>
                <Button type="button" variant="danger" onClick={() => setRemoving(true)}>
                  {t('network:turnOff')}
                </Button>
              </>
            )}
          </div>
        </form>
        {(duck.error || update.error) && <Alert tone="critical">{(duck.error ?? update.error)?.message}</Alert>}
      </div>
      <ConfirmDialog
        open={removing}
        title={t('network:turnOffDuckdns')}
        confirmLabel={t('network:turnOff')}
        danger
        onClose={() => setRemoving(false)}
        onConfirm={() => {
          duck.mutate({ name: '' }, { onSuccess: () => setName('') })
          setRemoving(false)
        }}
      >
        {t('network:thePanelForgetsTheToken', { name: d.name })}
      </ConfirmDialog>
    </Card>
  )
}
