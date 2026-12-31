// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate, useRouteContext } from '@tanstack/react-router'
import clsx from 'clsx'
import { ChevronDown, Circle, CircleCheck, CircleMinus, PartyPopper } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { hostQuery } from '../api/hooks'
import { instanceQuery, instancesQuery, networkQuery } from '../api/instances'
import { joinQuery, useSetJoinPage } from '../api/people'
import { remoteQuery } from '../api/remote'
import { tourProgress, tourQuery, useSetTour, type Tour, type TourStep } from '../api/tour'
import { ConnectionCheck } from '../components/ConnectionCheck'
import { CopyLine } from '../components/CopyLine'
import { SelectField } from '../components/forms'
import { HostWarnings } from '../components/HostWarnings'
import { CrashAlert, PowerControls, StateBadge } from '../components/InstanceBits'
import { Alert, Button, Card, CardTitle, Spinner } from '../components/ui'
import { formatBytes } from '../lib/format'
import { t } from '../lib/i18n'
import { can, type Perm } from '../lib/permissions'

const buttonLink =
  'inline-flex min-h-11 items-center self-start rounded-lg bg-accent px-4 text-sm font-medium text-accent-fg hover:brightness-110'
const textLink = 'inline-flex min-h-11 items-center self-start font-medium text-accent underline'

/** The first-run tour: six checked steps for the owner, a short look around for friends. */
export function WelcomePage() {
  const { isAdmin } = useRouteContext({ from: '/app' }).session.user
  const tour = useQuery({ ...tourQuery, refetchInterval: 4000 })
  const set = useSetTour()
  if (tour.isPending) return <Spinner label={t('tour:loading')} />
  if (tour.error) return <Alert tone="critical">{tour.error.message}</Alert>
  if (!tour.data.open)
    return (
      <Card className="max-w-2xl">
        <h1 className="text-xl font-semibold">{t('tour:closed')}</h1>
        <p className="mt-1 text-sm text-muted">{t('tour:closedText')}</p>
        <div className="mt-4 flex flex-wrap gap-2">
          <Button loading={set.isPending} onClick={() => set.mutate({ open: true })}>
            {t('tour:goOn')}
          </Button>
          <Button variant="secondary" disabled={set.isPending} onClick={() => set.mutate({ replay: true })}>
            {t('tour:startAgain')}
          </Button>
        </div>
        {set.error && <Alert tone="critical">{set.error.message}</Alert>}
      </Card>
    )
  return isAdmin ? <OwnerTour tour={tour.data} /> : <FriendTour />
}

const marks = {
  done: { Icon: CircleCheck, cls: 'text-ok', text: t('tour:done') },
  todo: { Icon: Circle, cls: 'text-muted', text: t('tour:todo') },
  skipped: { Icon: CircleMinus, cls: 'text-muted', text: t('tour:skipped') },
} as const

function OwnerTour({ tour }: { tour: Tour }) {
  const set = useSetTour()
  const navigate = useNavigate()
  const steps = tour.steps ?? []
  const { done, all, next } = tourProgress(tour)
  // Follows the next step until someone opens another one.
  const [picked, setPicked] = useState<{ id: TourStep['id'] | null; next?: TourStep['id'] } | null>(null)
  const open = picked && picked.next === next ? picked.id : (next ?? null)
  const skipped = steps.filter((s) => s.state === 'skipped').map((s) => s.id)
  const leave = () => set.mutate({ open: false }, { onSuccess: () => void navigate({ to: '/' }) })
  return (
    <div className="flex max-w-3xl flex-col gap-5">
      <header className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h1 className="text-3xl leading-tight">{t('tour:title')}</h1>
          <p className="text-sm text-muted">{t('tour:intro')}</p>
        </div>
        {next && (
          <Button variant="ghost" loading={set.isPending} onClick={leave}>
            {t('tour:leave')}
          </Button>
        )}
      </header>
      {/* The words say it too; the bar is only a picture of them. */}
      <div>
        <p className="text-sm font-medium" role="status">
          {t('tour:progress', { done, all })}
        </p>
        <div className="mt-2 h-2 overflow-hidden rounded-full bg-surface-2" aria-hidden>
          <div
            className="h-full rounded-full bg-accent transition-[width]"
            style={{ width: `${(done / all) * 100}%` }}
          />
        </div>
      </div>
      {set.error && <Alert tone="critical">{set.error.message}</Alert>}
      {!next && (
        <Card>
          <div className="flex flex-col items-start gap-3">
            <PartyPopper className="size-8 text-accent" aria-hidden />
            <h2 className="text-xl font-semibold">{t('tour:finished')}</h2>
            <p className="text-sm text-muted">{skipped.length ? t('tour:finishedSkipped') : t('tour:finishedAll')}</p>
            <Button loading={set.isPending} onClick={leave}>
              {t('tour:toTheFire')}
            </Button>
          </div>
        </Card>
      )}
      <ol className="flex flex-col gap-3">
        {steps.map((s, i) => {
          const m = marks[s.state]
          const on = open === s.id
          return (
            <li key={s.id} className="rounded-xl border border-border bg-surface">
              <h2>
                <button
                  type="button"
                  aria-expanded={on}
                  aria-controls={`tour-${s.id}`}
                  onClick={() => setPicked({ id: on ? null : s.id, next })}
                  className="flex min-h-14 w-full items-center gap-3 px-4 py-2 text-left sm:px-5"
                >
                  <m.Icon className={clsx('size-6 shrink-0', m.cls)} aria-hidden />
                  <span className="min-w-0 flex-1 font-medium">
                    {t('tour:numbered', { n: i + 1, step: t(`tour:step_${s.id}`) })}
                  </span>
                  <span className="font-sans text-xs text-muted">{m.text}</span>
                  <ChevronDown
                    className={clsx('size-4 shrink-0 text-muted transition-transform', on && 'rotate-180')}
                    aria-hidden
                  />
                </button>
              </h2>
              {on && (
                <div id={`tour-${s.id}`} className="flex flex-col gap-4 px-4 pt-2 pb-4 text-sm sm:px-5 sm:pb-5">
                  <p>{t(`tour:text_${s.id}`)}</p>
                  <StepBody step={s} server={tour.server} />
                  {s.state === 'todo' && (
                    <Button
                      variant="ghost"
                      className="self-start"
                      disabled={set.isPending}
                      onClick={() => set.mutate({ skipped: [...skipped, s.id] })}
                    >
                      {t('tour:skip')}
                    </Button>
                  )}
                  {s.state === 'skipped' && (
                    <Button
                      variant="ghost"
                      className="self-start"
                      disabled={set.isPending}
                      onClick={() => set.mutate({ skipped: skipped.filter((x) => x !== s.id) })}
                    >
                      {t('tour:unskip')}
                    </Button>
                  )}
                </div>
              )}
            </li>
          )
        })}
      </ol>
    </div>
  )
}

function StepBody({ step, server }: { step: TourStep; server?: string }): ReactNode {
  switch (step.id) {
    case 'account':
      return (
        <Link to="/account" className={textLink}>
          {t('tour:twoStep')}
        </Link>
      )
    case 'machine':
      return <Machine />
    case 'server':
      return <FirstServer server={server} />
  }
  if (!server) return <Alert>{t('tour:serverFirst')}</Alert>
  if (step.id === 'play') return <Play id={server} done={step.state === 'done'} />
  if (step.id === 'connect') return <Connect id={server} step={step} />
  return <Invite id={server} step={step} />
}

function Machine() {
  const { data, isFetching, error, refetch } = useQuery(hostQuery)
  if (error) return <Alert tone="critical">{error.message}</Alert>
  if (!data) return <Spinner label={t('tour:looking')} />
  const { host, docker, warnings } = data
  const rows = [
    [t('tour:docker'), docker.reachable ? t('tour:works', { version: docker.serverVersion }) : t('tour:doesNotAnswer')],
    [t('tour:memory'), formatBytes(host.memoryTotalBytes)],
    [t('tour:freeDisk'), formatBytes(host.dataDiskFreeBytes)],
  ]
  return (
    <>
      <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-2">
        {rows.map(([name, value]) => (
          <div key={name} className="contents">
            <dt className="text-muted">{name}</dt>
            <dd className="font-medium">{value}</dd>
          </div>
        ))}
      </dl>
      {warnings.length ? <HostWarnings warnings={warnings} /> : <p>{t('tour:machineReady')}</p>}
      <Button variant="secondary" className="self-start" loading={isFetching} onClick={() => void refetch()}>
        {t('tour:lookAgain')}
      </Button>
    </>
  )
}

function FirstServer({ server }: { server?: string }) {
  const { data = [] } = useQuery(instancesQuery)
  const set = useSetTour()
  const inst = data.find((s) => s.id === server)
  if (!inst)
    return (
      <Link to="/instances/new" className={buttonLink}>
        {t('tour:makeServer')}
      </Link>
    )
  return (
    <>
      {data.length > 1 && (
        <SelectField
          label={t('tour:whichServer')}
          value={inst.id}
          disabled={set.isPending}
          options={data.map((s) => ({ value: s.id, label: s.name }))}
          onChange={(e) => set.mutate({ server: e.target.value })}
        />
      )}
      <p className="flex flex-wrap items-center gap-2">
        <span className="font-medium">{inst.name}</span> <StateBadge inst={inst} />
      </p>
      <Link to="/instances/$id" params={{ id: inst.id }} className={textLink}>
        {t('tour:openServer')}
      </Link>
    </>
  )
}

function Play({ id, done }: { id: string; done: boolean }) {
  const { data: inst } = useQuery(instanceQuery(id))
  const net = useQuery(networkQuery(id))
  if (!inst) return <Spinner />
  const home = net.data?.addresses.find((a) => a.place === 'home')
  return (
    <>
      <div className="flex flex-wrap items-center gap-3">
        <span className="font-medium">{inst.name}</span> <StateBadge inst={inst} />
        <PowerControls inst={inst} />
      </div>
      {inst.state === 'crashed' && <CrashAlert inst={inst} />}
      {home && (
        <div className="flex flex-col gap-1">
          <p>{t('tour:typeThis')}</p>
          <CopyLine text={home.address} />
        </div>
      )}
      <Link to="/instances/$id/join" params={{ id }} className={textLink}>
        {t('tour:howToJoin')}
      </Link>
      {done ? (
        <p role="status">{t('tour:someoneJoined')}</p>
      ) : (
        inst.state === 'running' && <Spinner label={t('tour:waitingForYou')} />
      )}
    </>
  )
}

function Connect({ id, step }: { id: string; step: TourStep }) {
  const net = useQuery(networkQuery(id))
  const remote = useQuery(remoteQuery)
  const join = useQuery(joinQuery(id))
  const save = useSetJoinPage(id)
  const place = join.data?.place
  const byTailscale = place === 'tailscale'
  const choose = (to: 'internet' | 'tailscale') => save.mutate({ place: to, link: !!join.data?.token })
  return (
    <>
      {step.problem === 'untested' && <Alert>{t('tour:untested')}</Alert>}
      {byTailscale ? (
        <>
          <p className="font-medium">{t('tour:tailscaleChosen')}</p>
          <Button
            variant="secondary"
            className="self-start"
            loading={save.isPending}
            onClick={() => choose('internet')}
          >
            {t('tour:useTheRouter')}
          </Button>
        </>
      ) : (
        <>
          {net.data && <ConnectionCheck id={id} isAdmin site={net.data.outsideTest} tunnel={place === 'tunnel'} />}
          {place !== 'tunnel' && (
            <Card>
              <CardTitle>{t('tour:playit')}</CardTitle>
              <p>{t('tour:playitText')}</p>
              <Link to="/instances/$id/network" params={{ id }} className={textLink}>
                {t('tour:setUpPlayit')}
              </Link>
            </Card>
          )}
          <Card>
            <CardTitle>{t('tour:tailscale')}</CardTitle>
            <p>{t('tour:tailscaleText')}</p>
            {remote.data?.state === 'connected' ? (
              <Button
                variant="secondary"
                className="mt-3"
                disabled={!join.data}
                loading={save.isPending}
                onClick={() => choose('tailscale')}
              >
                {t('tour:useTailscale')}
              </Button>
            ) : (
              <Link to="/remote" className={textLink}>
                {t('tour:setUpTailscale')}
              </Link>
            )}
          </Card>
        </>
      )}
      {save.error && <Alert tone="critical">{save.error.message}</Alert>}
    </>
  )
}

function Invite({ id, step }: { id: string; step: TourStep }) {
  const { data: join, error } = useQuery(joinQuery(id))
  const save = useSetJoinPage(id)
  if (error) return <Alert tone="critical">{error.message}</Alert>
  if (!join) return <Spinner />
  return (
    <>
      {join.token ? (
        <CopyLine
          text={`${join.publicUrl ?? window.location.origin}/join/${join.token}`}
          label={t('join:copyTheLink')}
        />
      ) : (
        <Button
          className="self-start"
          loading={save.isPending}
          onClick={() => save.mutate({ place: join.place, link: true })}
        >
          {t('tour:makeLink')}
        </Button>
      )}
      {save.error && <Alert tone="critical">{save.error.message}</Alert>}
      {step.problem === 'site' && (
        <Alert tone="warning" title={t('tour:onlyAtHome')}>
          {t('tour:onlyAtHomeText')}
          <Link to="/network" className="mt-1 block font-medium text-accent underline">
            {t('join:setUpThePublicPage')}
          </Link>
        </Alert>
      )}
      {join.token && join.hasAllowlist && !join.allowlistOn && (
        <Alert tone="warning" title={t('join:theWhitelistIsOff')}>
          {t('join:turnItOnSo')}
        </Alert>
      )}
      <Link to="/instances/$id/join" params={{ id }} className={textLink}>
        {t('tour:moreWays')}
      </Link>
    </>
  )
}

const abilities: Perm[] = [
  'power',
  'friends',
  'settings',
  'console.write',
  'files.write',
  'backups',
  'racing',
  'seasons',
  'memories',
]

/** What a friend with an account can do here. Only what they really may. */
function FriendTour() {
  const { data: servers, error } = useQuery(instancesQuery)
  const set = useSetTour()
  const navigate = useNavigate()
  if (error) return <Alert tone="critical">{error.message}</Alert>
  if (!servers) return <Spinner label={t('tour:loading')} />
  const mine = abilities.filter((p) => servers.some((s) => can(s, p)))
  return (
    <div className="flex max-w-3xl flex-col gap-5">
      <header>
        <h1 className="text-3xl leading-tight">{t('tour:friendTitle')}</h1>
        <p className="text-sm text-muted">{t('tour:friendIntro')}</p>
      </header>
      <Card>
        <CardTitle>{t('tour:friendServers')}</CardTitle>
        <div className="flex flex-col gap-3 text-sm">
          {servers.length === 0 ? (
            <p>{t('tour:friendNoServers')}</p>
          ) : (
            <>
              <p>{t('tour:friendHowTo')}</p>
              <ul className="flex flex-col gap-1">
                {servers.map((s) => (
                  <li key={s.id} className="flex flex-wrap items-center gap-x-3">
                    <span className="font-medium">{s.name}</span> <StateBadge inst={s} />
                    <Link to="/instances/$id/join" params={{ id: s.id }} className={textLink}>
                      {t('tour:howToJoin')}
                    </Link>
                  </li>
                ))}
              </ul>
            </>
          )}
        </div>
      </Card>
      {servers.length > 0 && (
        <Card>
          <CardTitle>{t('tour:friendCan')}</CardTitle>
          <ul className="flex list-disc flex-col gap-1.5 pl-5 text-sm">
            <li>{t('tour:canWatch')}</li>
            {mine.map((p) => (
              <li key={p}>{t(`tour:can_${p.replace('.', '_')}`)}</li>
            ))}
          </ul>
        </Card>
      )}
      <Card>
        <CardTitle>{t('tour:friendYours')}</CardTitle>
        <p className="text-sm">{t('tour:friendYoursText')}</p>
        <Link to="/account" className={clsx(textLink, 'text-sm')}>
          {t('tour:yourAccount')}
        </Link>
      </Card>
      {set.error && <Alert tone="critical">{set.error.message}</Alert>}
      <Button
        className="self-start"
        loading={set.isPending}
        onClick={() => set.mutate({ open: false }, { onSuccess: () => void navigate({ to: '/' }) })}
      >
        {t('tour:toTheFire')}
      </Button>
    </div>
  )
}
