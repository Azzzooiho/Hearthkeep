// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Link, useParams, useRouteContext } from '@tanstack/react-router'
import { Check, Copy } from 'lucide-react'
import { useState } from 'react'
import { useInstanceTemplate } from '../../api/games'
import { instanceQuery, networkQuery } from '../../api/instances'
import { bridgeQuery, joinQuery, useSetBridge, useSetJoinPage, type JoinView } from '../../api/people'
import { serverTunnelQuery } from '../../api/tunnels'
import { CopyLine } from '../../components/CopyLine'
import { ConfirmDialog } from '../../components/Dialog'
import { SelectField, Toggle } from '../../components/forms'
import { JoinAddresses } from '../../components/JoinAddresses'
import { JoinGuides } from '../../components/JoinGuides'
import { JoinRequestsCard } from '../../components/JoinRequestsCard'
import { JoinPack } from '../../components/JoinPack'
import { Alert, Button, Card, CardTitle, Spinner } from '../../components/ui'
import { copyText } from '../../lib/clipboard'
import { guidesAsText } from '../../lib/join'
import { can } from '../../lib/permissions'
import { Trans } from '../../components/Trans'
import { t } from '../../lib/i18n'

const places: Record<JoinView['place'], string> = {
  internet: t('join:friendsOverTheInternet'),
  tunnel: t('join:friendsAnywhere'),
  home: t('join:peopleInMyHome'),
  tailscale: t('join:peopleOnMyTailscaleNetwork'),
}

/** How players connect, the link to share, and letting Bedrock players in. */
export function JoinTab() {
  const { id } = useParams({ from: '/app/instances/$id' })
  const { data: inst } = useQuery(instanceQuery(id))
  const template = useInstanceTemplate(inst)
  const join = useQuery(joinQuery(id))
  if (join.isPending) return <Spinner label={t('join:loadingTheInstructions')} />
  if (join.error) return <Alert tone="critical">{join.error.message}</Alert>
  const editable = can(inst, 'settings')
  return (
    <div className="grid items-start gap-4 lg:grid-cols-2">
      {can(inst, 'friends') && <JoinRequestsCard id={id} />}
      <GuideCard id={id} join={join.data} editable={editable} />
      <div className="flex flex-col gap-4">
        <ShareCard id={id} join={join.data} editable={editable} />
        {template?.features.bridge && <BridgeCard id={id} running={!!inst && !!inst.startedAt} />}
      </div>
    </div>
  )
}

function GuideCard({ id, join, editable }: { id: string; join: JoinView; editable: boolean }) {
  const net = useQuery(networkQuery(id))
  const { data: tunnel } = useQuery(serverTunnelQuery(id))
  const save = useSetJoinPage(id)
  const byTunnel = tunnel?.on || join.place === 'tunnel'
  const order: JoinView['place'][] = [byTunnel ? 'tunnel' : 'internet', 'home', 'tailscale']
  return (
    <Card>
      <CardTitle>{t('join:howToJoin2')}</CardTitle>
      <div className="flex flex-col gap-5">
        <SelectField
          label={t('join:showTheAddressFor')}
          value={join.place}
          disabled={!editable || save.isPending}
          options={order.map((p) => ({ value: p, label: places[p] }))}
          onChange={(e) => save.mutate({ place: e.target.value as JoinView['place'], link: !!join.token })}
        />
        {save.error && <Alert tone="critical">{save.error.message}</Alert>}
        {join.modpack && (
          <JoinPack
            pack={join.modpack}
            file={join.token ? `/api/v1/join/${encodeURIComponent(join.token)}/modpack` : undefined}
          />
        )}
        {join.available ? (
          <JoinGuides guides={join.guides ?? []} />
        ) : (
          <Alert tone="warning" title={t('join:thisAddressIsNotKnown')}>
            {join.place === 'tailscale'
              ? t('join:tailscaleIsNotRunningOn')
              : join.place === 'home'
                ? t('join:thisMachineHasNoAddress')
                : join.place === 'tunnel'
                  ? t('join:tunnelNotReady')
                  : t('join:thePanelCouldNotFind')}
          </Alert>
        )}
        {net.data && (
          <details className="border-t border-border pt-2">
            <summary className="flex min-h-11 cursor-pointer items-center text-sm font-medium">
              {t('join:allAddresses')}
            </summary>
            <div className="pt-2">
              <JoinAddresses net={net.data} />
            </div>
          </details>
        )}
        {editable && (
          <p className="text-sm text-muted">
            <Trans
              i18nKey="join:friendsCannotConnect"
              components={{
                1: <Link to="/instances/$id/network" params={{ id }} className="font-medium text-accent underline" />,
              }}
            />
          </p>
        )}
      </div>
    </Card>
  )
}

function ShareCard({ id, join, editable }: { id: string; join: JoinView; editable: boolean }) {
  const isAdmin = useRouteContext({ from: '/app' }).session.user.isAdmin
  const save = useSetJoinPage(id)
  const [copied, setCopied] = useState(false)
  return (
    <Card>
      <CardTitle>{t('join:shareWithFriends')}</CardTitle>
      <div className="flex flex-col gap-4 text-sm">
        <div className="flex flex-col items-start gap-2">
          <p className="text-muted">{t('join:copyTheInstructionsAndPaste')}</p>
          <Button
            variant="secondary"
            disabled={!join.available}
            icon={copied ? <Check className="size-4 text-ok" /> : <Copy className="size-4" />}
            onClick={() =>
              void copyText(guidesAsText(join.name, join.guides ?? [], join.modpack)).then((ok) => {
                if (!ok) return
                setCopied(true)
                setTimeout(() => setCopied(false), 1500)
              })
            }
          >
            {copied ? t('join:copied') : t('join:copyAsText')}
          </Button>
        </div>
        <hr className="border-border" />
        <Toggle
          label={t('join:aLinkForFriends')}
          hint={t('join:friendsAskThere')}
          checked={!!join.token}
          disabled={!editable || save.isPending}
          onChange={(link) => save.mutate({ place: join.place, link })}
        />
        {save.error && <Alert tone="critical">{save.error.message}</Alert>}
        {join.token && (
          <>
            <CopyLine
              text={`${join.publicUrl ?? window.location.origin}/join/${join.token}`}
              label={t('join:copyTheLink')}
            />
            {join.publicUrl ? (
              <p className="text-muted">{t('join:worksEverywhere')}</p>
            ) : (
              <Alert>
                {t('join:onlyWhereThePanelIs')}
                {isAdmin && (
                  <Link to="/network" className="mt-1 block font-medium text-accent underline">
                    {t('join:setUpThePublicPage')}
                  </Link>
                )}
              </Alert>
            )}
            {join.hasAllowlist && !join.allowlistOn && (
              <Alert tone="warning" title={t('join:theWhitelistIsOff')}>
                {t('join:turnItOnSo')}
              </Alert>
            )}
            <Toggle
              label={t('join:showTheAddressToEveryone')}
              hint={t('join:withoutThis')}
              checked={join.showAddress}
              disabled={!editable || save.isPending}
              onChange={(showAddress) => save.mutate({ place: join.place, link: true, showAddress })}
            />
            <SelectField
              label={t('join:theLinkWorks')}
              hint={
                join.expiresAt
                  ? t('join:until', { date: new Date(join.expiresAt).toLocaleString() })
                  : t('join:untilYouTurnItOff')
              }
              value=""
              disabled={!editable || save.isPending}
              options={[
                { value: '', label: join.expiresAt ? t('join:changeIt') : t('join:always') },
                { value: '1', label: t('join:forDays', { count: 1 }) },
                { value: '7', label: t('join:forDays', { count: 7 }) },
                { value: '30', label: t('join:forDays', { count: 30 }) },
                ...(join.expiresAt ? [{ value: '0', label: t('join:always') }] : []),
              ]}
              onChange={(e) =>
                e.target.value !== '' &&
                save.mutate({ place: join.place, link: true, expiresDays: Number(e.target.value) })
              }
            />
          </>
        )}
      </div>
    </Card>
  )
}

/** "port 19132 (TCP and UDP)", or both when the numbers differ. */
function portsText(ports: { port: number; protocol: string }[]): string {
  const same = ports.every((p) => p.port === ports[0]?.port)
  if (same && ports[0])
    return t('join:port2', { port: ports[0].port, value: ports.map((p) => p.protocol.toUpperCase()).join(' and ') })
  return ports.map((p) => t('join:port2', { port: p.port, value: p.protocol.toUpperCase() })).join(' and ')
}

function BridgeCard({ id, running }: { id: string; running: boolean }) {
  const { data: inst } = useQuery(instanceQuery(id))
  const bridge = useQuery(bridgeQuery(id))
  const save = useSetBridge(id)
  const [confirmOff, setConfirmOff] = useState(false)
  if (!bridge.data) {
    return bridge.error ? <Alert tone="critical">{bridge.error.message}</Alert> : <Spinner label={t('join:loading')} />
  }
  const b = bridge.data
  const allowed = can(inst, 'settings') && can(inst, 'files.write')
  const names = new Intl.ListFormat('en').format(b.addons ?? [])
  return (
    <Card>
      <CardTitle>{t('join:phonesAndConsoles')}</CardTitle>
      <div className="flex flex-col gap-4 text-sm">
        <Toggle
          label={t('join:letBedrockPlayersJoin')}
          hint={b.supported ? t('join:forFriendsWhoPlayMinecraft', { names }) : t('join:forFriendsWhoPlayMinecraft2')}
          checked={b.enabled}
          disabled={!allowed || save.isPending || running || (!b.supported && !b.enabled)}
          onChange={(on) => (on ? save.mutate(true) : setConfirmOff(true))}
        />
        {!b.supported && <p className="text-muted">{t('join:thisServerTypeCannotDo')}</p>}
        {b.supported && running && <p className="text-muted">{t('join:stopTheServerFirstTo')}</p>}
        {save.isPending && <Spinner label={t('join:changingThisCanTakeA', { names })} />}
        {save.error && <Alert tone="critical">{save.error.message}</Alert>}
        {b.enabled && (b.missing ?? []).length > 0 && (
          <Alert tone="warning" title={t('join:isMissingOrTurnedOff', { value: (b.missing ?? []).join(' and ') })}>
            {t('join:bedrockPlayersCannotJoinUntil')}
            {allowed && !running && (
              <div className="mt-2">
                <Button variant="secondary" loading={save.isPending} onClick={() => save.mutate(true)}>
                  {t('join:installAgain')}
                </Button>
              </div>
            )}
          </Alert>
        )}
        {b.enabled && (
          <p className="text-muted">
            <Trans
              i18nKey="join:theyUseForFriendsOutside"
              values={{ ports: portsText(b.ports ?? []) }}
              components={{
                1: <Link to="/instances/$id/network" params={{ id }} className="font-medium text-accent underline" />,
              }}
            />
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
        title={t('join:stopLettingBedrockPlayersJoin')}
        confirmLabel={t('join:stop')}
      >
        {t('join:thisRemovesFriendsOnPhones', { names: names || t('join:theAddOns') })}
      </ConfirmDialog>
    </Card>
  )
}
