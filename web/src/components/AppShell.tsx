// SPDX-License-Identifier: AGPL-3.0-or-later
import { Link, Outlet, useLocation, useNavigate, useRouteContext } from '@tanstack/react-router'
import clsx from 'clsx'
import { ArrowLeft, LogOut, Menu, Search, X } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { useLogout } from '../api/hooks'
import { isSettingsPage, menu } from '../lib/nav'
import { GatesBanner } from './Gates'
import { MaintenanceBanner } from './Maintenance'
import { QuickSearch } from './QuickSearch'
import { SoundWatcher } from './SoundWatcher'
import { ThemeSwitch } from './ThemeSwitch'
import { TourBar } from './TourCard'
import { Button, Logo } from './ui'
import { UpdateBadge, UpdateOverlay } from './UpdateBanner'
import { Trans } from './Trans'
import { t } from '../lib/i18n'

/** The open page in the menu: its icon glows. */
const lit = '!bg-surface-2 !text-fg [&>svg]:text-accent'

export function AppShell() {
  const { session } = useRouteContext({ from: '/app' })
  const [open, setOpen] = useState(false)
  const [searching, setSearching] = useState(false)
  const closeSearch = useCallback(() => setSearching(false), [])
  const logout = useLogout()
  const navigate = useNavigate()
  const inSettings = useLocation({ select: (l) => isSettingsPage(l.pathname) })
  const items = menu.filter((n) => !n.adminOnly || session.user.isAdmin)

  useEffect(() => {
    if (!open) return
    const onKey = (e: KeyboardEvent) => e.key === 'Escape' && setOpen(false)
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [open])

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key.toLowerCase() !== 'k' || !(e.ctrlKey || e.metaKey) || e.altKey || e.shiftKey) return
      e.preventDefault()
      setSearching((on) => !on)
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])

  const onLogout = () => logout.mutate(undefined, { onSettled: () => void navigate({ to: '/login', search: {} }) })

  const navList = (
    <nav aria-label={t('appShell:main')} className="flex flex-col gap-1">
      {items.map(({ to, label, icon: Icon }) => (
        <Link
          key={to}
          to={to}
          onClick={() => setOpen(false)}
          activeOptions={{ exact: to === '/' }}
          className={clsx(
            'flex min-h-11 items-center gap-3 rounded-lg px-3 font-medium text-muted hover:bg-surface-2 hover:text-fg',
            to === '/settings' && inSettings && lit,
          )}
          activeProps={{ className: lit }}
        >
          <Icon className="size-[1.125rem]" aria-hidden />
          {label}
        </Link>
      ))}
    </nav>
  )

  const userBox = (
    <div className="border-t border-border pt-3">
      <div className="flex items-center gap-2 pl-3">
        <div className="min-w-0 flex-1">
          <p className="truncate font-medium">{session.user.username}</p>
          <p className="text-xs text-muted">
            {session.user.isAdmin ? t('appShell:administrator') : t('appShell:user')}
          </p>
        </div>
        <Button
          variant="ghost"
          className="px-3 text-muted"
          aria-label={t('appShell:signOut')}
          title={t('appShell:signOut')}
          icon={<LogOut className="size-4" />}
          onClick={onLogout}
          loading={logout.isPending}
        />
      </div>
      <div className="mt-2">
        <ThemeSwitch />
      </div>
      <p className="mt-2 px-3 text-xs text-muted">
        {/^\d/.test(session.version) ? `v${session.version}` : session.version}
      </p>
    </div>
  )

  return (
    <div className="flex min-h-full">
      {/* Desktop sidebar */}
      <div className="timber hidden w-60 shrink-0 md:block">
        <aside className="sticky top-0 flex h-screen flex-col gap-6 p-4">
          <Link to="/" className="flex items-center gap-2.5 px-2">
            <Logo className="size-8" />
            <span className="font-display text-xl">{t('appShell:hearthkeep')}</span>
          </Link>
          {session.user.isAdmin && (
            <div className="-my-2 empty:hidden">
              <UpdateBadge />
            </div>
          )}
          <button
            type="button"
            aria-label={t('appShell:quickSearch')}
            onClick={() => setSearching(true)}
            className="-my-2 flex min-h-11 items-center gap-3 rounded-lg border border-border px-3 text-sm text-muted hover:text-fg"
          >
            <Search className="size-4" aria-hidden />
            <Trans i18nKey="appShell:searchCtrlK" components={{ 1: <kbd className="ml-auto text-xs" /> }} />
          </button>
          <div className="min-h-0 flex-1 overflow-y-auto">{navList}</div>
          {userBox}
        </aside>
      </div>

      <div className="flex min-w-0 flex-1 flex-col">
        {/* Mobile top bar */}
        <header className="timber sticky top-0 z-20 flex items-center justify-between px-3 py-2 md:hidden">
          <Link to="/" className="flex items-center gap-2">
            <Logo className="size-7" />
            <span className="font-display text-lg">{t('appShell:hearthkeep')}</span>
          </Link>
          <div className="ml-auto">{session.user.isAdmin && <UpdateBadge />}</div>
          <Button
            variant="ghost"
            aria-label={t('appShell:quickSearch')}
            onClick={() => setSearching(true)}
            className="px-3"
          >
            <Search className="size-5" />
          </Button>
          <Button
            variant="ghost"
            aria-label={t('appShell:openMenu')}
            aria-expanded={open}
            onClick={() => setOpen(true)}
            className="px-3"
          >
            <Menu className="size-5" />
          </Button>
        </header>

        {/* Mobile drawer */}
        <div
          className={clsx('fixed inset-0 z-30 md:hidden', open ? 'pointer-events-auto' : 'pointer-events-none')}
          aria-hidden={!open}
        >
          <div
            className={clsx('absolute inset-0 bg-black/50 transition-opacity', open ? 'opacity-100' : 'opacity-0')}
            onClick={() => setOpen(false)}
          />
          <div
            role="dialog"
            aria-modal="true"
            aria-label={t('appShell:menu')}
            className={clsx(
              'timber absolute inset-y-0 right-0 flex w-72 max-w-[85vw] flex-col gap-6 p-4 shadow-xl transition-transform',
              open ? 'translate-x-0' : 'translate-x-full',
            )}
          >
            <div className="flex justify-end">
              <Button
                variant="ghost"
                aria-label={t('appShell:closeMenu')}
                onClick={() => setOpen(false)}
                className="px-3"
              >
                <X className="size-5" />
              </Button>
            </div>
            <div className="min-h-0 flex-1 overflow-y-auto">{navList}</div>
            {userBox}
          </div>
        </div>

        {session.user.isAdmin && <GatesBanner />}
        <MaintenanceBanner />
        <TourBar />
        <main className="mx-auto w-full max-w-6xl flex-1 px-3 py-5 pb-[max(1.25rem,env(safe-area-inset-bottom))] sm:px-6 sm:py-8">
          {inSettings && (
            <Link
              to="/settings"
              className="-mt-3 mb-1 inline-flex min-h-11 items-center gap-1 text-sm text-muted hover:text-fg"
            >
              <ArrowLeft className="size-4" aria-hidden /> {t('nav:panelSettings')}
            </Link>
          )}
          <Outlet />
        </main>
      </div>
      <SoundWatcher />
      {searching && <QuickSearch onClose={closeSearch} />}
      {session.user.isAdmin && <UpdateOverlay />}
    </div>
  )
}
