// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { useParams } from '@tanstack/react-router'
import { Check, Copy } from 'lucide-react'
import { useState } from 'react'
import { ApiError } from '../../api/client'
import { instanceQuery, networkQuery, useSetPorts } from '../../api/instances'
import { Alert, Button, Card, CardTitle, Field, Spinner } from '../../components/ui'
import { joinAddress } from '../../lib/instances'

export function NetworkTab() {
  const { id } = useParams({ from: '/app/instances/$id' })
  const net = useQuery(networkQuery(id))
  const { data: inst } = useQuery(instanceQuery(id))
  if (net.isPending || !inst) return <Spinner label="Loading network details" />
  if (net.error) return <Alert tone="critical">{net.error.message}</Alert>
  const pub = net.data.ports.filter((p) => p.public)
  const game = pub[0]
  return (
    <div className="grid gap-4 lg:grid-cols-2">
      <Card>
        <CardTitle>Connecting</CardTitle>
        <div className="flex flex-col gap-3 text-sm">
          {game ? (
            <>
              <p>Players on your network connect to:</p>
              <CopyLine text={joinAddress(net.data.addresses, game.port)} />
              <p className="text-muted">
                From the internet, players use your public IP address or a domain name pointing at it, with the same port,
                once the port is forwarded on your router.
              </p>
            </>
          ) : (
            <p className="text-muted">This server has no ports for players.</p>
          )}
        </div>
      </Card>

      <Card>
        <CardTitle>Port forwarding</CardTitle>
        {pub.length ? (
          <div className="flex flex-col gap-3 text-sm">
            <p>To let players in from the internet, add these rules on your router:</p>
            <div className="overflow-x-auto">
              <table className="w-full text-left">
                <thead className="text-xs text-muted">
                  <tr>
                    <th className="py-1 pr-3 font-medium">Port</th>
                    <th className="py-1 pr-3 font-medium">Protocol</th>
                    <th className="py-1 font-medium">Forward to</th>
                  </tr>
                </thead>
                <tbody className="font-mono">
                  {pub.map((p) => (
                    <tr key={p.name}>
                      <td className="py-1 pr-3">{p.port}</td>
                      <td className="py-1 pr-3">{p.protocol.toUpperCase()}</td>
                      <td className="py-1 break-all">{net.data.addresses.find((a) => !a.includes(':')) ?? 'this machine'}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            {net.data.notes.map((n) => (
              <p key={n} className="text-muted">
                {n}
              </p>
            ))}
          </div>
        ) : (
          <p className="text-sm text-muted">Nothing to forward.</p>
        )}
      </Card>

      <PortsCard key={inst.ports.map((p) => p.port).join(',')} />
    </div>
  )
}

function PortsCard() {
  const { id } = useParams({ from: '/app/instances/$id' })
  const { data: inst } = useQuery(instanceQuery(id))
  const setPorts = useSetPorts(id)
  const [values, setValues] = useState<Record<string, string>>(() =>
    Object.fromEntries((inst?.ports ?? []).map((p) => [p.name, String(p.port)])),
  )
  const [saved, setSaved] = useState(false)
  if (!inst) return null
  const stopped = !['running', 'starting', 'stopping', 'installing'].includes(inst.state)
  const invalid = Object.values(values).some((v) => !/^\d+$/.test(v) || Number(v) < 1024 || Number(v) > 65535)
  const changed = inst.ports.some((p) => String(p.port) !== values[p.name])
  const fieldError = (name: string) =>
    setPorts.error instanceof ApiError
      ? setPorts.error.problem.errors?.find((e) => e.location === `body.ports.${name}`)?.message
      : undefined
  return (
    <Card className="lg:col-span-2">
      <CardTitle>Ports</CardTitle>
      <div className="flex flex-col gap-4">
        <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
          {inst.ports.map((p) => (
            <Field
              key={p.name}
              label={`${p.label} (${p.protocol.toUpperCase()})`}
              hint={p.public ? 'Published for players.' : 'Private: only the panel reaches it.'}
              inputMode="numeric"
              value={values[p.name] ?? ''}
              disabled={!stopped}
              error={fieldError(p.name)}
              onChange={(e) => {
                setSaved(false)
                setValues((v) => ({ ...v, [p.name]: e.target.value.replace(/\D/g, '') }))
              }}
            />
          ))}
        </div>
        {!stopped && <p className="text-sm text-muted">Stop the server to change its ports.</p>}
        {invalid && <p className="text-sm text-danger">Ports must be between 1024 and 65535.</p>}
        {setPorts.error && <Alert tone="critical">{setPorts.error.message}</Alert>}
        {saved && <p role="status" className="text-sm text-ok">Saved. Update your router if you changed a public port.</p>}
        <div className="flex justify-end">
          <Button
            disabled={!stopped || invalid || !changed}
            loading={setPorts.isPending}
            onClick={() =>
              setPorts.mutate(Object.fromEntries(Object.entries(values).map(([k, v]) => [k, Number(v)])), {
                onSuccess: () => setSaved(true),
              })
            }
          >
            Save ports
          </Button>
        </div>
      </div>
    </Card>
  )
}

function CopyLine({ text }: { text: string }) {
  const [copied, setCopied] = useState(false)
  return (
    <div className="flex items-center gap-2 rounded-lg border border-border bg-surface-2 p-1 pl-3">
      <code className="min-w-0 flex-1 font-mono break-all">{text}</code>
      <Button
        variant="ghost"
        className="px-3"
        aria-label="Copy address"
        onClick={() =>
          void navigator.clipboard?.writeText(text).then(() => {
            setCopied(true)
            setTimeout(() => setCopied(false), 1500)
          })
        }
      >
        {copied ? <Check className="size-4 text-ok" /> : <Copy className="size-4" />}
      </Button>
    </div>
  )
}
