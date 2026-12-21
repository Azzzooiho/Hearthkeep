// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Link, useParams } from '@tanstack/react-router'
import { Check, Copy } from 'lucide-react'
import { useState } from 'react'
import { useInstanceTemplate } from '../../api/games'
import { instanceQuery } from '../../api/instances'
import { bridgeQuery, joinQuery, useSetBridge, useSetJoinPage, type JoinView } from '../../api/people'
import { CopyLine } from '../../components/CopyLine'
import { ConfirmDialog } from '../../components/Dialog'
import { SelectField, Toggle } from '../../components/forms'
import { JoinGuides } from '../../components/JoinGuides'
import { Alert, Button, Card, CardTitle, Spinner } from '../../components/ui'
import { copyText } from '../../lib/clipboard'
import { guidesAsText } from '../../lib/join'
import { can } from '../../lib/permissions'

const places: Record<JoinView['place'], string> = {
  internet: 'Friends over the internet',
  home: 'People in my home',
  tailscale: 'People on my Tailscale network',
}

/** How players connect, the link to share, and letting Bedrock players in. */
export function JoinTab() {
  const { id } = useParams({ from: '/app/instances/$id' })
  const { data: inst } = useQuery(instanceQuery(id))
  const template = useInstanceTemplate(inst)
  const join = useQuery(joinQuery(id))
  if (join.isPending) return <Spinner label="Loading the instructions" />
  if (join.error) return <Alert tone="critical">{join.error.message}</Alert>
  const editable = can(inst, 'settings')
  return (
    <div className="grid items-start gap-4 lg:grid-cols-2">
      <GuideCard id={id} join={join.data} editable={editable} />
      <div className="flex flex-col gap-4">
        <ShareCard id={id} join={join.data} editable={editable} />
        {template?.features.bridge && <BridgeCard id={id} running={!!inst && !!inst.startedAt} />}
      </div>
    </div>
  )
}

function GuideCard({ id, join, editable }: { id: string; join: JoinView; editable: boolean }) {
  const save = useSetJoinPage(id)
  return (
    <Card>
      <CardTitle>How to join</CardTitle>
      <div className="flex flex-col gap-5">
        <SelectField
          label="Show the address for"
          value={join.place}
          disabled={!editable || save.isPending}
          options={(Object.keys(places) as JoinView['place'][]).map((p) => ({ value: p, label: places[p] }))}
          onChange={(e) => save.mutate({ place: e.target.value as JoinView['place'], link: !!join.token })}
        />
        {save.error && <Alert tone="critical">{save.error.message}</Alert>}
        {join.available ? (
          <JoinGuides guides={join.guides ?? []} />
        ) : (
          <Alert tone="warning" title="This address is not known">
            {join.place === 'tailscale'
              ? 'Tailscale is not running on this machine.'
              : join.place === 'home'
                ? 'This machine has no address in a home network.'
                : 'The panel could not find out your internet address. An administrator can set it up on the Network page of the panel.'}
          </Alert>
        )}
      </div>
    </Card>
  )
}

function ShareCard({ id, join, editable }: { id: string; join: JoinView; editable: boolean }) {
  const save = useSetJoinPage(id)
  const [copied, setCopied] = useState(false)
  return (
    <Card>
      <CardTitle>Share with friends</CardTitle>
      <div className="flex flex-col gap-4 text-sm">
        <div className="flex flex-col items-start gap-2">
          <p className="text-muted">Copy the instructions and paste them into a chat. This always works.</p>
          <Button
            variant="secondary"
            disabled={!join.available}
            icon={copied ? <Check className="size-4 text-ok" /> : <Copy className="size-4" />}
            onClick={() =>
              void copyText(guidesAsText(join.name, join.guides ?? [])).then((ok) => {
                if (!ok) return
                setCopied(true)
                setTimeout(() => setCopied(false), 1500)
              })
            }
          >
            {copied ? 'Copied' : 'Copy as text'}
          </Button>
        </div>
        <hr className="border-border" />
        <Toggle
          label="Web page with a secret link"
          hint="Anyone with the link sees the server's name, address and steps. Nothing else, and no account is needed. Turning it off stops the link for good."
          checked={!!join.token}
          disabled={!editable || save.isPending}
          onChange={(link) => save.mutate({ place: join.place, link })}
        />
        {save.error && <Alert tone="critical">{save.error.message}</Alert>}
        {join.token && (
          <>
            <CopyLine text={`${window.location.origin}/join/${join.token}`} label="Copy the link" />
            <p className="text-muted">
              The link opens this panel, so it only works for people who can reach the panel. If you use the panel only
              at home, send friends the text instead.
            </p>
          </>
        )}
      </div>
    </Card>
  )
}

/** "port 19132 (TCP and UDP)", or both when the numbers differ. */
function portsText(ports: { port: number; protocol: string }[]): string {
  const same = ports.every((p) => p.port === ports[0]?.port)
  if (same && ports[0]) return `port ${ports[0].port} (${ports.map((p) => p.protocol.toUpperCase()).join(' and ')})`
  return ports.map((p) => `port ${p.port} (${p.protocol.toUpperCase()})`).join(' and ')
}

function BridgeCard({ id, running }: { id: string; running: boolean }) {
  const { data: inst } = useQuery(instanceQuery(id))
  const bridge = useQuery(bridgeQuery(id))
  const save = useSetBridge(id)
  const [confirmOff, setConfirmOff] = useState(false)
  if (!bridge.data) {
    return bridge.error ? <Alert tone="critical">{bridge.error.message}</Alert> : <Spinner label="Loading" />
  }
  const b = bridge.data
  const allowed = can(inst, 'settings') && can(inst, 'files.write')
  const names = new Intl.ListFormat('en').format(b.addons ?? [])
  return (
    <Card>
      <CardTitle>Phones and consoles</CardTitle>
      <div className="flex flex-col gap-4 text-sm">
        <Toggle
          label="Let Bedrock players join"
          hint={
            b.supported
              ? `For friends who play Minecraft on a phone, tablet, console or the Windows app. Installs ${names}.`
              : 'For friends who play Minecraft on a phone, tablet, console or the Windows app.'
          }
          checked={b.enabled}
          disabled={!allowed || save.isPending || running || (!b.supported && !b.enabled)}
          onChange={(on) => (on ? save.mutate(true) : setConfirmOff(true))}
        />
        {!b.supported && (
          <p className="text-muted">
            This server type cannot do it. Paper, Purpur, Fabric and NeoForge can; you can change the type on the
            Settings page.
          </p>
        )}
        {b.supported && running && <p className="text-muted">Stop the server first to change this.</p>}
        {save.isPending && <Spinner label={`Changing ${names}. This can take a minute`} />}
        {save.error && <Alert tone="critical">{save.error.message}</Alert>}
        {b.enabled && (b.missing ?? []).length > 0 && (
          <Alert tone="warning" title={`${(b.missing ?? []).join(' and ')} is missing or turned off`}>
            Bedrock players cannot join until it is back.
            {allowed && !running && (
              <div className="mt-2">
                <Button variant="secondary" loading={save.isPending} onClick={() => save.mutate(true)}>
                  Install again
                </Button>
              </div>
            )}
          </Alert>
        )}
        {b.enabled && (
          <p className="text-muted">
            They use {portsText(b.ports ?? [])}. For friends outside your home, open both TCP and UDP on your router;
            the{' '}
            <Link to="/instances/$id/network" params={{ id }} className="font-medium text-accent underline">
              Network page
            </Link>{' '}
            helps with that. If your internet address changes, restart the server so it tells players the new one.
          </p>
        )}
      </div>
      <ConfirmDialog
        open={confirmOff}
        onClose={() => setConfirmOff(false)}
        onConfirm={() => {
          setConfirmOff(false)
          save.mutate(false)
        }}
        title="Stop letting Bedrock players join?"
        confirmLabel="Stop"
      >
        This removes {names || 'the add-ons'}. Friends on phones and consoles cannot join any more. What they built
        stays.
      </ConfirmDialog>
    </Card>
  )
}
