// SPDX-License-Identifier: AGPL-3.0-or-later
import { Link, Outlet, useNavigate, useRouteContext } from '@tanstack/react-router'
import clsx from 'clsx'
import {
  Boxes,
  CircleUser,
  Info,
  KeyRound,
  LayoutDashboard,
  LogOut,
  Menu,
  Network,
  Puzzle,
  Server,
  ShieldCheck,
  Users,
  X,
} from 'lucide-react'
import { useEffect, useState } from 'react'
import { useLogout } from '../api/hooks'
import { Button, Logo } from './ui'
import { UpdateBadge, UpdateOverlay } from './UpdateBanner'

const nav = [
  { to: '/', label: 'Dashboard', icon: LayoutDashboard, adminOnly: false },
  { to: '/instances', label: 'Game servers', icon: Boxes, adminOnly: false },
  { to: '/users', label: 'Users', icon: Users, adminOnly: true },
  { to: '/steam-accounts', label: 'Steam accounts', icon: KeyRound, adminOnly: true },
  { to: '/network', label: 'Network', icon: Network, adminOnly: true },
  { to: '/mod-sites', label: 'Mod sites', icon: Puzzle, adminOnly: true },
  { to: '/security', label: 'Security', icon: ShieldCheck, adminOnly: true },
  { to: '/host', label: 'Host', icon: Server, adminOnly: true },
  { to: '/about', label: 'About', icon: Info, adminOnly: true },
  { to: '/account', label: 'Your account', icon: CircleUser, adminOnly: false },
] as const

export function AppShell() {
  const { session } = useRouteContext({ from: '/app' })
  const [open, setOpen] = useState(false)
  const logout = useLogout()
  const navigate = useNavigate()
  const items = nav.filter((n) => !n.adminOnly || session.user.isAdmin)

  useEffect(() => {
    if (!open) return
    const onKey = (e: KeyboardEvent) => e.key === 'Escape' && setOpen(false)
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [open])

  const onLogout = () => logout.mutate(undefined, { onSettled: () => void navigate({ to: '/login', search: {} }) })

  const navList = (
    <nav aria-label="Main" className="flex flex-col gap-1">
      {items.map(({ to, label, icon: Icon }) => (
        <Link
          key={to}
          to={to}
          onClick={() => setOpen(false)}
          activeOptions={{ exact: to === '/' }}
          className="flex min-h-11 items-center gap-3 rounded-lg px-3 text-sm font-medium text-muted hover:bg-surface-2 hover:text-fg"
          activeProps={{ className: '!bg-surface-2 !text-fg' }}
        >
          <Icon className="size-4" aria-hidden />
          {label}
        </Link>
      ))}
    </nav>
  )

  const userBox = (
    <div className="border-t border-border pt-3">
      <p className="truncate px-3 text-sm font-medium">{session.user.username}</p>
      <p className="px-3 text-xs text-muted">{session.user.isAdmin ? 'Administrator' : 'User'}</p>
      <Button
        variant="ghost"
        className="mt-2 w-full justify-start"
        icon={<LogOut className="size-4" />}
        onClick={onLogout}
        loading={logout.isPending}
      >
        Sign out
      </Button>
      <p className="mt-2 px-3 text-xs text-muted">
        {/^\d/.test(session.version) ? `v${session.version}` : session.version}
      </p>
    </div>
  )

  return (
    <div className="flex min-h-full">
      {/* Desktop sidebar */}
      <div className="hidden w-60 shrink-0 border-r border-border bg-surface md:block">
        <aside className="sticky top-0 flex h-screen flex-col gap-6 p-4">
          <Link to="/" className="flex items-center gap-2.5 px-2">
            <Logo className="size-8" />
            <span className="text-lg font-semibold tracking-tight">Hearthkeep</span>
          </Link>
          {session.user.isAdmin && (
            <div className="-my-2 empty:hidden">
              <UpdateBadge />
            </div>
          )}
          <div className="flex-1">{navList}</div>
          {userBox}
        </aside>
      </div>

      <div className="flex min-w-0 flex-1 flex-col">
        {/* Mobile top bar */}
        <header className="sticky top-0 z-20 flex items-center justify-between border-b border-border bg-surface/95 px-3 py-2 backdrop-blur md:hidden">
          <Link to="/" className="flex items-center gap-2">
            <Logo className="size-7" />
            <span className="font-semibold">Hearthkeep</span>
          </Link>
          <div className="ml-auto">{session.user.isAdmin && <UpdateBadge />}</div>
          <Button
            variant="ghost"
            aria-label="Open menu"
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
            aria-label="Menu"
            className={clsx(
              'absolute inset-y-0 right-0 flex w-72 max-w-[85vw] flex-col gap-6 bg-surface p-4 shadow-xl transition-transform',
              open ? 'translate-x-0' : 'translate-x-full',
            )}
          >
            <div className="flex justify-end">
              <Button variant="ghost" aria-label="Close menu" onClick={() => setOpen(false)} className="px-3">
                <X className="size-5" />
              </Button>
            </div>
            <div className="flex-1">{navList}</div>
            {userBox}
          </div>
        </div>

        <main className="mx-auto w-full max-w-6xl flex-1 px-3 py-5 pb-[max(1.25rem,env(safe-area-inset-bottom))] sm:px-6 sm:py-8">
          <Outlet />
        </main>
      </div>
      {session.user.isAdmin && <UpdateOverlay />}
    </div>
  )
}
