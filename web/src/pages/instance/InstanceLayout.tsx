// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Link, Outlet, useLocation, useParams, useRouteContext } from '@tanstack/react-router'
import { ArrowLeft, Wrench } from 'lucide-react'
import { useEffect, useRef } from 'react'
import { useInstanceTemplate } from '../../api/games'
import { instanceQuery } from '../../api/instances'
import { modUpdatesQuery, readyUpdates } from '../../api/mods'
import { ApiError } from '../../api/client'
import { CrashAlert, PowerControls, StateBadge } from '../../components/InstanceBits'
import { Notices, ProblemText, StartProgress, WaitingNote } from '../../components/Running'
import { SteamGuardPrompt } from '../../components/SteamGuardPrompt'
import { Alert, Spinner } from '../../components/ui'
import { pictureBase, taglineOf, useAccent } from '../../look/look'
import { Banner, ServerIcon } from '../../look/Pictures'
import { warmthOf } from '../../look/warmth'
import { serverTabs } from '../../lib/nav'
import { can } from '../../lib/permissions'
import { Trans } from '../../components/Trans'
import { t } from '../../lib/i18n'

export function InstanceLayout() {
  const { id } = useParams({ from: '/app/instances/$id' })
  const { session } = useRouteContext({ from: '/app' })
  const { data: inst, isPending, error } = useQuery(instanceQuery(id))
  const template = useInstanceTemplate(inst)
  const updates = useQuery({
    ...modUpdatesQuery(id),
    enabled: !!template?.features.mods && !!inst?.installedAt && can(inst, 'files.read'),
  })
  const waiting = readyUpdates(updates.data?.updates).length
  const accent = useAccent(inst?.look)
  // The open tab stays in sight when there are more than fit.
  const tabs = useRef<HTMLElement>(null)
  const path = useLocation({ select: (l) => l.pathname })
  useEffect(() => {
    const nav = tabs.current
    const open = nav?.querySelector<HTMLElement>('[aria-current="page"]')
    if (nav && open) nav.scrollLeft += open.getBoundingClientRect().right - nav.getBoundingClientRect().right + 48
  }, [path, isPending])
  if (isPending) return <Spinner label={t('instanceLayout:loadingTheServer')} />
  if (error) {
    return (
      <div className="flex flex-col gap-3">
        <BackLink />
        <Alert
          tone="critical"
          title={
            error instanceof ApiError && error.status === 404
              ? t('instanceLayout:serverNotFound')
              : t('instanceLayout:couldNotLoadTheServer')
          }
        >
          {error.message}
        </Alert>
      </div>
    )
  }
  return (
    <div className="flex flex-col gap-4" style={accent}>
      <header className="flex flex-col gap-3">
        <BackLink />
        <div className="warmth rounded-2xl" data-warmth={warmthOf(inst.state)}>
          <div className="warmth-picture rounded-2xl">
            <Banner look={inst.look} base={pictureBase(id)} className="h-24 sm:h-36" />
          </div>
        </div>
        <div className="flex flex-wrap items-center justify-between gap-3">
          <ServerIcon look={inst.look} base={pictureBase(id)} className="size-14 rounded-2xl" />
          <div className="min-w-0 flex-1 basis-52">
            <div className="flex flex-wrap items-center gap-2">
              <h1 className="truncate text-2xl font-semibold tracking-tight">{inst.name}</h1>
              <StateBadge inst={inst} />
              {inst.maintenance && (
                <span className="inline-flex items-center gap-1.5 rounded-full bg-warn/15 px-2.5 py-0.5 text-xs font-medium whitespace-nowrap text-warn">
                  <Wrench className="size-3" aria-hidden /> {t('instanceLayout:maintenance')}
                </span>
              )}
            </div>
            <p className="text-sm">{taglineOf(inst.look)}</p>
            <p className="text-sm text-muted">
              {inst.templateName}
              {inst.installed?.flavor && ` · ${inst.installed.flavor}`}
              {inst.installed?.version && ` ${inst.installed.version}`}
            </p>
          </div>
          <PowerControls inst={inst} />
        </div>
        {inst.state === 'installing' && (
          <Alert
            tone="info"
            title={
              inst.installedAt
                ? t('instanceLayout:updatingTheServerSoftware')
                : t('instanceLayout:installingTheServerSoftware')
            }
          >
            <Trans
              i18nKey="instanceLayout:thisTakesFromAMinute"
              components={{
                1: <Link to="/instances/$id/console" params={{ id }} className="font-medium text-accent underline" />,
              }}
            />
          </Alert>
        )}
        <SteamGuardPrompt inst={inst} />
        <StartProgress inst={inst} />
        <WaitingNote inst={inst} />
        {inst.maintenance && !session.user.isAdmin && (
          <Alert title={t('instanceLayout:maintenanceModeIsOn')}>
            {t('instanceLayout:anAdministratorIsWorkingOn')}
          </Alert>
        )}
        <Notices inst={inst} />
        {inst.state === 'crashed' && <CrashAlert inst={inst} />}
        {inst.state === 'stopped' && (inst.problem || inst.message) && (
          <Alert tone="critical" title={t('instanceLayout:theServerDidNotStart')}>
            {inst.problem ? <ProblemText problem={inst.problem} /> : inst.message}
          </Alert>
        )}
        {inst.message && (inst.state === 'install_failed' || inst.state === 'new') && (
          <Alert tone={inst.state === 'new' ? 'info' : 'critical'}>{inst.message}</Alert>
        )}
      </header>
      <nav
        ref={tabs}
        aria-label={t('instanceLayout:serverSections')}
        className="-mx-3 overflow-x-auto border-b border-border px-3 sm:mx-0 sm:px-0"
      >
        <ul className="flex min-w-max gap-1">
          {serverTabs(inst, template, session.user.isAdmin).map((item) => (
            <li key={item.to}>
              <Link
                to={item.to}
                params={{ id }}
                activeOptions={{ exact: !!item.exact }}
                className="inline-flex min-h-11 items-center border-b-2 border-transparent px-3 text-sm font-medium text-muted hover:text-fg"
                activeProps={{ className: '!border-accent !text-fg' }}
              >
                {item.label}{' '}
                {item.feature === 'mods' && waiting > 0 && (
                  <span className="relative ml-1.5 rounded-full bg-accent/15 px-1.5 text-xs text-accent">
                    {waiting} <span className="sr-only">{t('instanceLayout:updates', { count: waiting })}</span>
                  </span>
                )}
                {item.to === '/instances/$id/join' && !!inst.joinRequests && (
                  <span className="relative ml-1.5 rounded-full bg-accent px-1.5 text-xs text-accent-fg">
                    {inst.joinRequests}{' '}
                    <span className="sr-only">{t('instanceLayout:requests', { count: inst.joinRequests })}</span>
                  </span>
                )}
              </Link>
            </li>
          ))}
        </ul>
      </nav>
      <Outlet />
    </div>
  )
}

function BackLink() {
  return (
    <Link to="/instances" className="inline-flex min-h-11 w-fit items-center gap-1 text-sm text-muted hover:text-fg">
      <ArrowLeft className="size-4" aria-hidden /> {t('instanceLayout:gameServers')}
    </Link>
  )
}
