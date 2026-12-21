// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { networkSettingsQuery, useNetworkSettings, type NetworkSettings } from '../api/network'
import { ConfirmDialog } from '../components/Dialog'
import { Toggle } from '../components/forms'
import { Alert, Button, Card, CardTitle, Field, Spinner } from '../components/ui'

/** Admin page for the home connection's address and DuckDNS. */
export function NetworkPage() {
  const { data, isPending, error } = useQuery(networkSettingsQuery)
  const { lookup } = useNetworkSettings()
  return (
    <div className="flex flex-col gap-5">
      <h1 className="text-2xl font-semibold tracking-tight">Network</h1>
      {isPending ? (
        <Spinner label="Loading the network settings" />
      ) : error ? (
        <Alert tone="critical">{error.message}</Alert>
      ) : (
        <>
          <Card>
            <CardTitle>Your internet address</CardTitle>
            <div className="flex flex-col gap-4 text-sm">
              {data.publicLookup && (
                <p>
                  {data.publicIp ? (
                    <>
                      The internet sees your home as <code className="font-mono">{data.publicIp}</code>. Most providers
                      change it from time to time.
                    </>
                  ) : (
                    'Your public address could not be looked up right now.'
                  )}
                </p>
              )}
              <Toggle
                label="Show my internet address"
                hint="The panel asks api.ipify.org (or icanhazip.com) which address your home has. Nothing else is sent."
                checked={data.publicLookup}
                disabled={lookup.isPending}
                onChange={(v) => lookup.mutate(v)}
              />
              {lookup.error && <Alert tone="critical">{lookup.error.message}</Alert>}
            </div>
          </Card>
          <DuckCard duck={data.duckdns} />
        </>
      )}
    </div>
  )
}

const when = (t?: string) => (t ? new Date(t).toLocaleString() : '')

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
      <CardTitle>DuckDNS: a name that keeps working</CardTitle>
      <div className="flex flex-col gap-4 text-sm">
        <p>
          Your internet address can change, and then friends can't find you. DuckDNS is a free service that gives you a
          name like <code className="font-mono">myhome.duckdns.org</code>. The panel keeps it pointing to your home.
        </p>
        {!on && (
          <ol className="list-decimal pl-5">
            <li>
              Open{' '}
              <a href="https://www.duckdns.org" target="_blank" rel="noreferrer" className="text-accent underline">
                duckdns.org
              </a>{' '}
              and sign in.
            </li>
            <li>Type a name you like and press "add domain".</li>
            <li>Copy the name and the token from that page into the boxes below.</li>
          </ol>
        )}
        {on &&
          (d.error ? (
            <Alert tone="critical" title="The last update failed">
              {d.error}. {d.updatedAt && `It last worked on ${when(d.updatedAt)}.`}
            </Alert>
          ) : (
            <p role="status">
              <strong>{d.name}.duckdns.org</strong> points to {d.ip || 'your home'}
              {d.updatedAt && `, updated on ${when(d.updatedAt)}`}. The panel checks every 5 minutes.
            </p>
          ))}
        <form onSubmit={submit} className="flex flex-col gap-4">
          <Field
            label="Name"
            hint="The part before .duckdns.org"
            placeholder="myhome"
            autoComplete="off"
            autoCapitalize="none"
            value={name}
            onChange={(e) => setName(e.target.value)}
          />
          <Field
            label="Token"
            type="password"
            autoComplete="off"
            hint={
              d.hasToken
                ? 'A token is saved. Leave this empty to keep it.'
                : 'Keep it private. It is stored encrypted and never shown again.'
            }
            value={token}
            onChange={(e) => setToken(e.target.value)}
          />
          <div className="flex flex-wrap gap-2">
            <Button type="submit" loading={duck.isPending} disabled={!name.trim() || (!token.trim() && !d.hasToken)}>
              Save and try it
            </Button>
            {on && (
              <>
                <Button type="button" variant="secondary" loading={update.isPending} onClick={() => update.mutate()}>
                  Update now
                </Button>
                <Button type="button" variant="danger" onClick={() => setRemoving(true)}>
                  Turn off
                </Button>
              </>
            )}
          </div>
        </form>
        {(duck.error || update.error) && <Alert tone="critical">{(duck.error ?? update.error)?.message}</Alert>}
      </div>
      <ConfirmDialog
        open={removing}
        title="Turn off DuckDNS?"
        confirmLabel="Turn off"
        danger
        onClose={() => setRemoving(false)}
        onConfirm={() => {
          duck.mutate({ name: '' }, { onSuccess: () => setName('') })
          setRemoving(false)
        }}
      >
        The panel forgets the token and stops updating {d.name}.duckdns.org. Friends who use the name can't join any
        more once your address changes. The name itself stays yours on duckdns.org.
      </ConfirmDialog>
    </Card>
  )
}
