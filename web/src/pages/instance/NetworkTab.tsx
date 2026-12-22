// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { useParams, useRouteContext } from '@tanstack/react-router'
import { useState } from 'react'
import { ApiError } from '../../api/client'
import { instanceQuery, networkQuery, useSetPorts } from '../../api/instances'
import { useForwarding, type NetworkView } from '../../api/network'
import { ConnectionCheck } from '../../components/ConnectionCheck'
import { JoinAddresses } from '../../components/JoinAddresses'
import { Toggle } from '../../components/forms'
import { Alert, Button, Card, CardTitle, Field, Spinner } from '../../components/ui'
import { can } from '../../lib/permissions'

export function NetworkTab() {
  const { id } = useParams({ from: '/app/instances/$id' })
  const { session } = useRouteContext({ from: '/app' })
  const net = useQuery(networkQuery(id))
  const { data: inst } = useQuery(instanceQuery(id))
  if (net.isPending || !inst) return <Spinner label="Loading network details" />
  if (net.error) return <Alert tone="critical">{net.error.message}</Alert>
  const isAdmin = session.user.isAdmin
  const pub = net.data.ports.some((p) => p.public)
  return (
    <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
      <Card>
        <CardTitle>Addresses for players</CardTitle>
        <JoinAddresses net={net.data} />
      </Card>
      <RouterCard net={net.data} id={id} isAdmin={isAdmin} />
      {pub && can(inst, 'settings') && <ConnectionCheck id={id} isAdmin={isAdmin} site={net.data.outsideTest} />}
      {can(inst, 'settings') && <PortsCard key={inst.ports.map((p) => p.port).join(',')} net={net.data} />}
    </div>
  )
}

/** Opening the ports on the home router: by the panel, or by hand. */
function RouterCard({ net, id, isAdmin }: { net: NetworkView; id: string; isAdmin: boolean }) {
  const forward = useForwarding(id)
  const pub = net.ports.filter((p) => p.public)
  const f = net.forwarding
  const done = f.enabled && f.state === 'ok'
  if (!pub.length)
    return (
      <Card>
        <CardTitle>Your router</CardTitle>
        <p className="text-sm text-muted">Nothing to open.</p>
      </Card>
    )
  return (
    <Card>
      <CardTitle>Your router</CardTitle>
      <div className="flex flex-col gap-4 text-sm">
        <p>Friends outside your home can only join when your router lets them through to this machine.</p>
        {isAdmin && (
          <Toggle
            label="Open this port on my router automatically"
            hint="The panel asks your router, keeps the port open, and closes it when you turn this off or delete the server. Only this server's ports, never the panel's own."
            checked={f.enabled}
            disabled={forward.isPending}
            onChange={(v) => forward.mutate(v)}
          />
        )}
        {forward.isPending && <p className="text-muted">Asking your router…</p>}
        {forward.error && <Alert tone="critical">{forward.error.message}</Alert>}
        {done && !forward.isPending && (
          <p role="status" className="text-ok">
            Your router opened the port.
          </p>
        )}
        {f.enabled && f.state === 'working' && !forward.isPending && (
          <p className="text-muted">The panel is asking your router. Come back in a moment.</p>
        )}
        {f.enabled && f.state === 'failed' && !forward.isPending && (
          <Alert tone="warning" title="Your router did not open the port">
            {f.message}
          </Alert>
        )}
        <details key={String(done)} open={!done}>
          <summary className="flex min-h-11 cursor-pointer items-center font-medium">Do it by hand</summary>
          <ol className="flex list-decimal flex-col gap-1 pl-5">
            <li>
              Open your router's page in a browser. The address and password are often on a sticker on the router.
            </li>
            <li>
              Look for "Port forwarding". It can also be called "Virtual server", "NAT" or "Port sharing", often under
              "Advanced".
            </li>
            <li>Add {pub.length === 1 ? 'this rule' : 'these rules'} and save:</li>
          </ol>
          <div className="mt-3 overflow-x-auto">
            <table className="w-full text-left">
              <thead className="text-xs text-muted">
                <tr>
                  <th className="py-1 pr-3 font-medium">Port (outside and inside)</th>
                  <th className="py-1 pr-3 font-medium">Protocol</th>
                  <th className="py-1 font-medium">Send to</th>
                </tr>
              </thead>
              <tbody className="font-mono">
                {pub.map((p) => (
                  <tr key={p.name}>
                    <td className="py-1 pr-3">{p.port}</td>
                    <td className="py-1 pr-3">{p.protocol.toUpperCase()}</td>
                    <td className="py-1 break-all">{net.forwardTo || 'this machine'}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <p className="mt-3 text-muted">
            Also tell the router to always give this machine the same address (often called "static" or "reserved"
            address), or the rule stops working one day.
          </p>
        </details>
      </div>
    </Card>
  )
}

function PortsCard({ net }: { net: NetworkView }) {
  const { id } = useParams({ from: '/app/instances/$id' })
  const { data: inst } = useQuery(instanceQuery(id))
  const setPorts = useSetPorts(id)
  const [values, setValues] = useState<Record<string, string>>(() =>
    Object.fromEntries((inst?.ports ?? []).map((p) => [p.name, String(p.port)])),
  )
  const [saved, setSaved] = useState(false)
  if (!inst) return null
  const stopped = !['running', 'starting', 'stopping', 'installing'].includes(inst.state)
  // Ports tied to another one move with it.
  const own = inst.ports.filter((p) => !p.follows)
  const tied = inst.ports.filter((p) => p.follows)
  const invalid = Object.values(values).some((v) => !/^\d+$/.test(v) || Number(v) < 1024 || Number(v) > 65535)
  const changed = own.some((p) => String(p.port) !== values[p.name])
  const fieldError = (name: string) =>
    setPorts.error instanceof ApiError
      ? setPorts.error.problem.errors?.find((e) => e.location === `body.ports.${name}`)?.message
      : undefined
  const notes = net.ports.filter((p) => p.public && p.port !== p.standard)
  const moved = net.ports.filter((p) => p.public && !p.follows && values[p.name] !== String(p.standard))
  return (
    <Card className="lg:col-span-2">
      <CardTitle>Ports</CardTitle>
      <div className="flex flex-col gap-4">
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3">
          {own.map((p) => (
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
        {tied.map((p) => (
          <p key={p.name} className="text-sm text-muted">
            {p.label} ({p.protocol.toUpperCase()}) is now {p.port}. It always moves together with{' '}
            {inst.ports.find((x) => x.name === p.follows)?.label ?? p.follows}.
          </p>
        ))}
        {notes.map((p) => (
          <p key={p.name} className="text-sm text-muted">
            {p.label} is not on the standard port {p.standard}, so players must type the port too.
            {p.note && ` ${p.note}`}
          </p>
        ))}
        {stopped && moved.length > 0 && (
          <div>
            <Button
              variant="secondary"
              onClick={() => {
                setSaved(false)
                setValues((v) => ({ ...v, ...Object.fromEntries(moved.map((p) => [p.name, String(p.standard)])) }))
              }}
            >
              Use the standard {moved.length === 1 ? 'port' : 'ports'}
            </Button>
          </div>
        )}
        {!stopped && <p className="text-sm text-muted">Stop the server to change its ports.</p>}
        {invalid && <p className="text-sm text-danger">Ports must be between 1024 and 65535.</p>}
        {setPorts.error && <Alert tone="critical">{setPorts.error.message}</Alert>}
        {saved && (
          <p role="status" className="text-sm text-ok">
            Saved. Update your router if you changed a public port.
          </p>
        )}
        <div className="flex justify-end">
          <Button
            disabled={!stopped || invalid || !changed}
            loading={setPorts.isPending}
            onClick={() =>
              setPorts.mutate(Object.fromEntries(own.map((p) => [p.name, Number(values[p.name])])), {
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
