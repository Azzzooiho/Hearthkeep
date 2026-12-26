// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import clsx from 'clsx'
import { Link, Outlet, useLocation, useParams, useRouteContext } from '@tanstack/react-router'
import { ArrowLeft, Wrench } from 'lucide-react'
import { Fragment, useEffect, useRef } from 'react'
import { useInstanceTemplate } from '../../api/games'
import { instanceQuery } from '../../api/instances'
import { modUpdatesQuery, readyUpdates } from '../../api/mods'
import { ApiError } from '../../api/client'
import { CrashAlert, PowerControls, StateBadge } from '../../components/InstanceBits'
import { FailureText, Notices, ProblemText, StartProgress, WaitingNote } from '../../components/Running'
import { SteamGuardPrompt } from '../../components/SteamGuardPrompt'
import { Alert, Spinner } from '../../components/ui'
import { pictureBase, taglineOf, useAccent } from '../../look/look'
import { Banner, ServerIcon } from '../../look/Pictures'
import { warmthOf } from '../../look/warmth'
import { serverGroups, tabOpen } from '../../lib/nav'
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
  const path = useLocation({ select: (l) => l.pathname })
  // The open page stays in sight when there are more than fit.
  const rows = useRef<HTMLElement>(null)
  useEffect(() => {
    for (const row of rows.current?.querySelectorAll('ul') ?? []) {
      const open = row.querySelector<HTMLElement>('[data-open]')
      if (open) row.scrollLeft += open.getBoundingClientRect().right - row.getBoundingClientRect().right + 48
    }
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
  const groups = serverGroups(inst, template, session.user.isAdmin)
  const group = groups.find((g) => g.tabs.some((x) => tabOpen(x, id, path)))
  // The picture and the tagline are for the first page; the others start with what they are about.
  const first = tabOpen({ to: '/instances/$id', exact: true }, id, path)
  const badge = (to: string) =>
    to === '/instances/$id/mods' && waiting > 0 ? (
      <span className="relative ml-1.5 rounded-full bg-accent/15 px-1.5 text-xs text-accent">
        {waiting} <span className="sr-only">{t('instanceLayout:updates', { count: waiting })}</span>
      </span>
    ) : to === '/instances/$id/join' && !!inst.joinRequests ? (
      <span className="relative ml-1.5 rounded-full bg-accent px-1.5 text-xs text-accent-fg">
        {inst.joinRequests}{' '}
        <span className="sr-only">{t('instanceLayout:requests', { count: inst.joinRequests })}</span>
      </span>
    ) : null
  return (
    <div className="flex flex-col gap-4" style={accent}>
      <header className="flex flex-col gap-3">
        <BackLink />
        {first && (
          <div className="warmth rounded-2xl" data-warmth={warmthOf(inst.state)}>
            <div className="warmth-picture rounded-2xl">
              <Banner look={inst.look} base={pictureBase(id)} className="h-32 sm:h-48" />
            </div>
          </div>
        )}
        <div className="flex flex-wrap items-center justify-between gap-3">
          <ServerIcon
            look={inst.look}
            base={pictureBase(id)}
            className={
              first ? 'relative -mt-12 mr-2 ml-4 size-20 self-start rounded-2xl ring-4 ring-bg' : 'size-10 rounded-xl'
            }
          />
          <div className="min-w-0 flex-1 basis-52">
            <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
              <h1 className={clsx('truncate leading-tight', first ? 'text-3xl' : 'text-xl')}>{inst.name}</h1>
              <StateBadge inst={inst} />
              {inst.maintenance && (
                <span className="inline-flex items-center gap-1.5 rounded-full bg-warn/15 px-2.5 py-0.5 text-xs font-medium whitespace-nowrap text-warn">
                  <Wrench className="size-3" aria-hidden /> {t('instanceLayout:maintenance')}
                </span>
              )}
            </div>
            {first && (
              <>
                <p className="mt-0.5">{taglineOf(inst.look)}</p>
                <p className="text-sm text-muted">
                  {inst.templateName}
                  {inst.installed?.flavor && `, ${inst.installed.flavor}`}
                  {inst.installed?.version && ` ${inst.installed.version}`}
                </p>
              </>
            )}
          </div>
          <PowerControls inst={inst} forceStop={first} />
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
          <Alert
            tone="critical"
            title={inst.problem ? t('instanceLayout:theServerDidNotStart') : t('instanceLayout:somethingWentWrong')}
          >
            {inst.problem ? <ProblemText problem={inst.problem} /> : <FailureText text={inst.message ?? ''} />}
          </Alert>
        )}
        {inst.message && (inst.state === 'install_failed' || inst.state === 'new') && (
          <Alert
            tone={inst.state === 'new' ? 'info' : 'critical'}
            title={inst.state === 'new' ? undefined : t('instanceLayout:settingUpDidNotWork')}
          >
            <FailureText text={inst.message} />
          </Alert>
        )}
      </header>
      <nav ref={rows} aria-label={t('instanceLayout:serverSections')} className="flex flex-col gap-2">
        <ul className="-mx-3 flex overflow-x-auto border-b border-border px-1 sm:mx-0 sm:gap-1 sm:px-0">
          {groups.map((g) => (
            <li key={g.key} className="shrink-0">
              <Link
                to={g.tabs[0]!.to}
                params={{ id }}
                activeOptions={{ exact: true }}
                data-open={g === group || undefined}
                className={clsx(
                  'inline-flex min-h-11 items-center border-b-2 px-2 text-sm font-medium sm:px-3',
                  g === group ? 'border-accent text-fg' : 'border-transparent text-muted hover:text-fg',
                )}
              >
                {g.label} {g !== group && g.tabs.map((x) => <Fragment key={x.to}>{badge(x.to)}</Fragment>)}
              </Link>
            </li>
          ))}
        </ul>
        {group && group.tabs.length > 1 && (
          <ul aria-label={group.label} className="-mx-3 flex gap-1.5 overflow-x-auto px-3 sm:mx-0 sm:flex-wrap sm:px-0">
            {group.tabs.map((x) => {
              const open = tabOpen(x, id, path)
              return (
                <li key={x.to} className="shrink-0">
                  <Link
                    to={x.to}
                    params={{ id }}
                    data-open={open || undefined}
                    className={clsx(
                      'inline-flex min-h-10 items-center rounded-full border px-3.5 text-sm font-medium',
                      open ? 'border-accent bg-accent/10 text-fg' : 'border-border bg-surface text-muted hover:text-fg',
                    )}
                  >
                    {x.label} {badge(x.to)}
                  </Link>
                </li>
              )
            })}
          </ul>
        )}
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
