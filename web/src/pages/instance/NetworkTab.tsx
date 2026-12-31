// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { useParams, useRouteContext } from '@tanstack/react-router'
import { useState } from 'react'
import { ApiError } from '../../api/client'
import { instanceQuery, networkQuery, usePatchInstance, useSetPorts, type Instance } from '../../api/instances'
import { useForwarding, type NetworkView } from '../../api/network'
import { serverTunnelQuery } from '../../api/tunnels'
import { ConnectionCheck } from '../../components/ConnectionCheck'
import { Toggle } from '../../components/forms'
import { MoveCard } from '../../components/MoveCard'
import { TunnelCard } from '../../components/TunnelCard'
import { Alert, Button, Card, CardTitle, Field, Spinner } from '../../components/ui'
import { can } from '../../lib/permissions'
import { t } from '../../lib/i18n'

export function NetworkTab() {
  const { id } = useParams({ from: '/app/instances/$id' })
  const { session } = useRouteContext({ from: '/app' })
  const net = useQuery(networkQuery(id))
  const { data: inst } = useQuery(instanceQuery(id))
  const { data: tunnel } = useQuery(serverTunnelQuery(id))
  if (net.isPending || !inst) return <Spinner label={t('network:loadingNetworkDetails')} />
  if (net.error) return <Alert tone="critical">{net.error.message}</Alert>
  const isAdmin = session.user.isAdmin
  const pub = net.data.ports.some((p) => p.public)
  return (
    <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
      {pub && <TunnelCard inst={inst} isAdmin={isAdmin} />}
      {tunnel?.on ? (
        isAdmin && <MoveCard id={id} net={net.data} ready={tunnel.ready} />
      ) : (
        <RouterCard net={net.data} id={id} isAdmin={isAdmin} />
      )}
      {pub && can(inst, 'settings') && (
        <ConnectionCheck id={id} isAdmin={isAdmin} site={net.data.outsideTest} tunnel={tunnel?.on} />
      )}
      {isAdmin && <FenceCard inst={inst} />}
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
        <CardTitle>{t('network:yourRouter')}</CardTitle>
        <p className="text-sm text-muted">{t('network:nothingToOpen')}</p>
      </Card>
    )
  return (
    <Card className="lg:col-span-2">
      <CardTitle>{t('network:yourRouter')}</CardTitle>
      <div className="flex flex-col gap-4 text-sm">
        <p>{t('network:friendsOutsideYourHomeCan')}</p>
        {isAdmin && (
          <Toggle
            label={t('network:openThisPortOnMy')}
            hint={t('network:thePanelAsksYourRouter')}
            checked={f.enabled}
            disabled={forward.isPending}
            onChange={(v) => forward.mutate(v)}
          />
        )}
        {forward.isPending && <p className="text-muted">{t('network:askingYourRouter')}</p>}
        {forward.error && <Alert tone="critical">{forward.error.message}</Alert>}
        {done && !forward.isPending && (
          <p role="status" className="text-ok">
            {t('network:yourRouterOpenedThePort')}
          </p>
        )}
        {f.enabled && f.state === 'working' && !forward.isPending && (
          <p className="text-muted">{t('network:thePanelIsAskingYour')}</p>
        )}
        {f.enabled && f.state === 'failed' && !forward.isPending && (
          <Alert tone="warning" title={t('network:yourRouterDidNotOpen')}>
            {f.message}
          </Alert>
        )}
        <details key={String(done)} open={!done}>
          <summary className="flex min-h-11 cursor-pointer items-center font-medium">{t('network:doItByHand')}</summary>
          <ol className="flex list-decimal flex-col gap-1 pl-5">
            <li>{t('network:openYourRoutersPageIn')}</li>
            <li>{t('network:lookForPortForwardingIt')}</li>
            <li>{t('network:addTheseRulesAndSave', { count: pub.length })}</li>
          </ol>
          <div className="mt-3 overflow-x-auto">
            <table className="w-full text-left">
              <thead className="text-xs text-muted">
                <tr>
                  <th className="py-1 pr-3 font-medium">{t('network:portOutsideAndInside')}</th>
                  <th className="py-1 pr-3 font-medium">{t('network:protocol')}</th>
                  <th className="py-1 font-medium">{t('network:sendTo')}</th>
                </tr>
              </thead>
              <tbody className="font-mono">
                {pub.map((p) => (
                  <tr key={p.name}>
                    <td className="py-1 pr-3">{p.port}</td>
                    <td className="py-1 pr-3">{p.protocol.toUpperCase()}</td>
                    <td className="py-1 break-all">{net.forwardTo || t('network:thisMachine')}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <p className="mt-3 text-muted">{t('network:alsoTellTheRouterTo')}</p>
        </details>
      </div>
    </Card>
  )
}

/** Whether this one server may go past the fence, into the home network. */
function FenceCard({ inst }: { inst: Instance }) {
  const patch = usePatchInstance(inst.id)
  return (
    <Card className="lg:col-span-2">
      <CardTitle>{t('safety:homeAccessTitle')}</CardTitle>
      {inst.hostNetwork ? (
        <p className="text-sm text-muted">{t('safety:homeAccessBeside')}</p>
      ) : (
        <Toggle
          label={t('safety:homeAccess')}
          hint={t('safety:homeAccessHint')}
          checked={inst.homeAccess}
          disabled={patch.isPending}
          onChange={(v) => patch.mutate({ homeAccess: v })}
        />
      )}
      {patch.error && <Alert tone="critical">{patch.error.message}</Alert>}
    </Card>
  )
}

function PortsCard({ net }: { net: NetworkView }) {
  const { id } = useParams({ from: '/app/instances/$id' })
  const { data: inst } = useQuery(instanceQuery(id))
  const setPorts = useSetPorts(id)
  const [values, setValues] = useState<Record<string, string>>(() =>
    Object.fromEntries((inst?.ports ?? []).filter((p) => !p.follows).map((p) => [p.name, String(p.port)])),
  )
  const [saved, setSaved] = useState(false)
  if (!inst) return null
  const stopped = !['running', 'starting', 'stopping', 'installing'].includes(inst.state)
  const invalid = Object.values(values).some((v) => !/^\d+$/.test(v) || Number(v) < 1024 || Number(v) > 65535)
  const own = inst.ports.filter((p) => !p.follows)
  const changed = own.some((p) => String(p.port) !== values[p.name])
  const fieldError = (name: string) =>
    setPorts.error instanceof ApiError
      ? setPorts.error.problem.errors?.find((e) => e.location === `body.ports.${name}`)?.message
      : undefined
  const notes = net.ports.filter((p) => p.public && !p.follows && p.port !== p.standard)
  const moved = net.ports.filter((p) => p.public && !p.follows && values[p.name] !== String(p.standard))
  return (
    <Card className="lg:col-span-2">
      <CardTitle>{t('network:ports')}</CardTitle>
      <div className="flex flex-col gap-4">
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3">
          {own.map((p) => (
            <Field
              key={p.name}
              label={`${p.label} (${p.protocol.toUpperCase()})`}
              hint={p.public ? t('network:publishedForPlayers') : t('network:privateOnlyThePanelReaches')}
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
        {inst.ports
          .filter((p) => p.follows)
          .map((p) => (
            <p key={p.name} className="text-sm text-muted">
              {t('network:alwaysTheNextPort', {
                label: p.label,
                port: Number(values[p.follows ?? '']) + 1,
                protocol: p.protocol.toUpperCase(),
                other: own.find((o) => o.name === p.follows)?.label,
              })}
            </p>
          ))}
        {notes.map((p) => (
          <p key={p.name} className="text-sm text-muted">
            {t('network:isNotOnTheStandard', { label: p.label, standard: p.standard, note: p.note && ` ${p.note}` })}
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
              {t('network:useTheStandardPorts', { count: moved.length })}
            </Button>
          </div>
        )}
        {!stopped && <p className="text-sm text-muted">{t('network:stopTheServerToChange')}</p>}
        {invalid && <p className="text-sm text-danger">{t('network:portsMustBeBetween1024')}</p>}
        {setPorts.error && <Alert tone="critical">{setPorts.error.message}</Alert>}
        {saved && (
          <p role="status" className="text-sm text-ok">
            {t('network:savedUpdateYourRouterIf')}
          </p>
        )}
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
            {t('network:savePorts')}
          </Button>
        </div>
      </div>
    </Card>
  )
}
