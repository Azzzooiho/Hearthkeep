// SPDX-License-Identifier: AGPL-3.0-or-later
import type { QueryClient } from '@tanstack/react-query'
import {
  createRootRouteWithContext,
  createRoute,
  createRouter,
  lazyRouteComponent,
  Outlet,
  redirect,
  type RouterHistory,
} from '@tanstack/react-router'
import { sessionQuery, statusQuery } from './api/hooks'
import { AppShell } from './components/AppShell'
import { DashboardPage } from './pages/DashboardPage'
import { HostPage } from './pages/HostPage'
import { InstancesPage } from './pages/InstancesPage'
import { ConsoleTab } from './pages/instance/ConsoleTab'
import { FilesTab } from './pages/instance/FilesTab'
import { InstanceLayout } from './pages/instance/InstanceLayout'
import { NetworkTab } from './pages/instance/NetworkTab'
import { OverviewTab } from './pages/instance/OverviewTab'
import { SeasonsTab } from './pages/instance/SeasonsTab'
import { SettingsTab } from './pages/instance/SettingsTab'
import { LoginPage } from './pages/LoginPage'
import { NewInstancePage } from './pages/NewInstancePage'
import { NotFoundPage } from './pages/NotFoundPage'
import { SetupPage } from './pages/SetupPage'
import { AccessTab } from './pages/instance/AccessTab'
import { BackupsTab } from './pages/instance/BackupsTab'
import { ScheduleTab } from './pages/instance/ScheduleTab'
import { PlayersTab } from './pages/instance/PlayersTab'
import { MapTab } from './pages/instance/MapTab'
import { PerformanceTab } from './pages/instance/PerformanceTab'
import { LeaderboardsTab, PlayerPage } from './pages/instance/LeaderboardsTab'
import { JoinTab } from './pages/instance/JoinTab'
import { JoinRoute } from './pages/JoinRoute'
import { ModsTab } from './pages/instance/ModsTab'
import { GamerulesTab } from './pages/instance/GamerulesTab'
import { WorldsTab } from './pages/instance/WorldsTab'
import { PacksTab } from './pages/instance/PacksTab'
import { ChampionshipPage, ChampionshipsTab } from './pages/instance/ChampionshipsTab'
import { RacePage } from './pages/instance/RacePage'
import { RacingTab } from './pages/instance/RacingTab'
import { ResultsTab } from './pages/instance/ResultsTab'
import { AboutPage } from './pages/AboutPage'
import { AccountPage } from './pages/AccountPage'
import { InvitePage } from './pages/InvitePage'
import { BackupDiskPage } from './pages/BackupDiskPage'
import { ShelfPage } from './pages/ShelfPage'
import { MachineMemoryPage } from './pages/MachineMemoryPage'
import { MessagesPage } from './pages/MessagesPage'
import { GamesPage } from './pages/GamesPage'
import { MemoriesPage, MemoriesTab, RecapPage } from './pages/MemoriesPage'
import { ModSitesPage } from './pages/ModSitesPage'
import { NetworkPage } from './pages/NetworkPage'
import { RemotePage } from './pages/RemotePage'
import { SafetyPage } from './pages/SafetyPage'
import { SecurityPage } from './pages/SecurityPage'
import { SteamAccountsPage } from './pages/SteamAccountsPage'
import { PanelSettingsPage } from './pages/PanelSettingsPage'
import { UsersPage } from './pages/UsersPage'
import { WelcomePage } from './pages/WelcomePage'

export interface RouterContext {
  queryClient: QueryClient
}

const rootRoute = createRootRouteWithContext<RouterContext>()({
  component: Outlet,
  notFoundComponent: NotFoundPage,
})

const setupRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/setup',
  beforeLoad: async ({ context }) => {
    const status = await context.queryClient.fetchQuery(statusQuery)
    if (!status.setupRequired) throw redirect({ to: '/' })
  },
  component: SetupPage,
})

/** Only allow same-site relative redirects after login. */
export function safeRedirect(target: unknown): string {
  return typeof target === 'string' && target.startsWith('/') && !target.startsWith('//') ? target : '/'
}

const loginRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/login',
  validateSearch: (search: Record<string, unknown>): { redirect?: string } =>
    typeof search.redirect === 'string' ? { redirect: search.redirect } : {},
  beforeLoad: async ({ context, search }) => {
    const status = await context.queryClient.fetchQuery(statusQuery)
    if (status.setupRequired) throw redirect({ to: '/setup' })
    const session = await context.queryClient.ensureQueryData(sessionQuery)
    if (session) throw redirect({ to: safeRedirect(search.redirect) })
  },
  component: LoginPage,
})

const inviteRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/invite/$token',
  component: InvitePage,
})

const joinRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/join/$token',
  component: JoinRoute,
})

const appRoute = createRoute({
  getParentRoute: () => rootRoute,
  id: 'app',
  beforeLoad: async ({ context, location }) => {
    const status = await context.queryClient.fetchQuery(statusQuery)
    if (status.setupRequired) throw redirect({ to: '/setup' })
    const session = await context.queryClient.ensureQueryData(sessionQuery)
    if (!session) {
      throw redirect({ to: '/login', search: location.href !== '/' ? { redirect: location.href } : {} })
    }
    // Until required two-step login is on, only the account page works.
    if (session.twoFactorSetupRequired && location.pathname !== '/account') throw redirect({ to: '/account' })
    return { session }
  },
  component: AppShell,
})

const dashboardRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/',
  component: DashboardPage,
})

const hostRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/host',
  component: HostPage,
})

const panelSettingsRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/settings',
  beforeLoad: ({ context }) => {
    if (!context.session.user.isAdmin) throw redirect({ to: '/' })
  },
  component: PanelSettingsPage,
})

const usersRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/users',
  beforeLoad: ({ context }) => {
    if (!context.session.user.isAdmin) throw redirect({ to: '/' })
  },
  component: UsersPage,
})

const steamRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/steam-accounts',
  beforeLoad: ({ context }) => {
    if (!context.session.user.isAdmin) throw redirect({ to: '/' })
  },
  component: SteamAccountsPage,
})

const networkRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/network',
  beforeLoad: ({ context }) => {
    if (!context.session.user.isAdmin) throw redirect({ to: '/' })
  },
  component: NetworkPage,
})

const modSitesRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/mod-sites',
  beforeLoad: ({ context }) => {
    if (!context.session.user.isAdmin) throw redirect({ to: '/' })
  },
  component: ModSitesPage,
})

const remoteRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/remote',
  beforeLoad: ({ context }) => {
    if (!context.session.user.isAdmin) throw redirect({ to: '/' })
  },
  component: RemotePage,
})

const backupDiskRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/backup-disk',
  beforeLoad: ({ context }) => {
    if (!context.session.user.isAdmin) throw redirect({ to: '/' })
  },
  component: BackupDiskPage,
})

const safetyRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/safety',
  beforeLoad: ({ context }) => {
    if (!context.session.user.isAdmin) throw redirect({ to: '/' })
  },
  component: SafetyPage,
})

const machineMemoryRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/memory',
  beforeLoad: ({ context }) => {
    if (!context.session.user.isAdmin) throw redirect({ to: '/' })
  },
  component: MachineMemoryPage,
})

const shelfRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/shelf',
  beforeLoad: ({ context }) => {
    if (!context.session.user.isAdmin) throw redirect({ to: '/' })
  },
  component: ShelfPage,
})

const messagesRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/messages',
  beforeLoad: ({ context }) => {
    if (!context.session.user.isAdmin) throw redirect({ to: '/' })
  },
  component: MessagesPage,
})

const gamesRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/games',
  beforeLoad: ({ context }) => {
    if (!context.session.user.isAdmin) throw redirect({ to: '/' })
  },
  component: GamesPage,
})

const securityRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/security',
  beforeLoad: ({ context }) => {
    if (!context.session.user.isAdmin) throw redirect({ to: '/' })
  },
  component: SecurityPage,
})

const aboutRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/about',
  beforeLoad: ({ context }) => {
    if (!context.session.user.isAdmin) throw redirect({ to: '/' })
  },
  component: AboutPage,
})

const accountRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/account',
  component: AccountPage,
})

const welcomeRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/welcome',
  component: WelcomePage,
})

const instancesRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/instances',
  component: InstancesPage,
})

const newInstanceRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/instances/new',
  component: NewInstancePage,
})

const instanceRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/instances/$id',
  component: InstanceLayout,
})

export interface FilesSearch {
  path?: string
  edit?: string
}

const filesRoute = createRoute({
  getParentRoute: () => instanceRoute,
  path: '/files',
  validateSearch: (s: Record<string, unknown>): FilesSearch => ({
    ...(typeof s.path === 'string' && s.path ? { path: s.path } : {}),
    ...(typeof s.edit === 'string' && s.edit ? { edit: s.edit } : {}),
  }),
  component: FilesTab,
})

const settingsRoute = createRoute({
  getParentRoute: () => instanceRoute,
  path: '/settings',
  // find: the setting to show, from the quick search.
  validateSearch: (s: Record<string, unknown>): { find?: string } =>
    typeof s.find === 'string' && s.find ? { find: s.find } : {},
  component: SettingsTab,
})

// season: an earlier one; missing for the current one.
const seasonSearch = (s: Record<string, unknown>): { season?: number } =>
  Number(s.season) > 0 ? { season: Number(s.season) } : {}

const leaderboardsRoute = createRoute({
  getParentRoute: () => instanceRoute,
  path: '/leaderboards',
  validateSearch: seasonSearch,
  component: LeaderboardsTab,
})

const memoriesTabRoute = createRoute({
  getParentRoute: () => instanceRoute,
  path: '/memories',
  validateSearch: seasonSearch,
  component: MemoriesTab,
})

const memoriesRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/memories',
  validateSearch: (s: Record<string, unknown>): { instance?: string } =>
    typeof s.instance === 'string' && s.instance ? { instance: s.instance } : {},
  component: MemoriesPage,
})

const recapRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/memories/recap',
  validateSearch: (s: Record<string, unknown>): { year?: number } =>
    Number(s.year) > 0 ? { year: Number(s.year) } : {},
  component: RecapPage,
})

const performanceRoute = createRoute({
  getParentRoute: () => instanceRoute,
  path: '/performance',
  component: PerformanceTab,
})

const mapRoute = createRoute({ getParentRoute: () => instanceRoute, path: '/map', component: MapTab })

const playerRoute = createRoute({
  getParentRoute: () => instanceRoute,
  path: '/leaderboards/$account',
  validateSearch: seasonSearch,
  component: PlayerPage,
})

const raceRoute = createRoute({ getParentRoute: () => instanceRoute, path: '/results/$race', component: RacePage })

const championshipRoute = createRoute({
  getParentRoute: () => instanceRoute,
  path: '/championships/$championship',
  component: ChampionshipPage,
})

const routeTree = rootRoute.addChildren([
  setupRoute,
  loginRoute,
  inviteRoute,
  joinRoute,
  appRoute.addChildren([
    dashboardRoute,
    hostRoute,
    panelSettingsRoute,
    usersRoute,
    steamRoute,
    networkRoute,
    modSitesRoute,
    remoteRoute,
    backupDiskRoute,
    safetyRoute,
    machineMemoryRoute,
    shelfRoute,
    messagesRoute,
    gamesRoute,
    securityRoute,
    aboutRoute,
    accountRoute,
    welcomeRoute,
    instancesRoute,
    newInstanceRoute,
    memoriesRoute,
    recapRoute,
    instanceRoute.addChildren([
      createRoute({ getParentRoute: () => instanceRoute, path: '/', component: OverviewTab }),
      createRoute({ getParentRoute: () => instanceRoute, path: '/console', component: ConsoleTab }),
      filesRoute,
      settingsRoute,
      // uPlot is only loaded when someone opens the graphs.
      createRoute({
        getParentRoute: () => instanceRoute,
        path: '/metrics',
        component: lazyRouteComponent(() => import('./pages/instance/MetricsTab')),
      }),
      createRoute({ getParentRoute: () => instanceRoute, path: '/backups', component: BackupsTab }),
      createRoute({ getParentRoute: () => instanceRoute, path: '/schedule', component: ScheduleTab }),
      createRoute({ getParentRoute: () => instanceRoute, path: '/network', component: NetworkTab }),
      createRoute({ getParentRoute: () => instanceRoute, path: '/access', component: AccessTab }),
      createRoute({ getParentRoute: () => instanceRoute, path: '/players', component: PlayersTab }),
      createRoute({ getParentRoute: () => instanceRoute, path: '/join', component: JoinTab }),
      leaderboardsRoute,
      memoriesTabRoute,
      createRoute({ getParentRoute: () => instanceRoute, path: '/seasons', component: SeasonsTab }),
      performanceRoute,
      mapRoute,
      playerRoute,
      createRoute({ getParentRoute: () => instanceRoute, path: '/gamerules', component: GamerulesTab }),
      createRoute({ getParentRoute: () => instanceRoute, path: '/worlds', component: WorldsTab }),
      createRoute({ getParentRoute: () => instanceRoute, path: '/packs', component: PacksTab }),
      createRoute({ getParentRoute: () => instanceRoute, path: '/mods', component: ModsTab }),
      createRoute({ getParentRoute: () => instanceRoute, path: '/racing', component: RacingTab }),
      createRoute({ getParentRoute: () => instanceRoute, path: '/results', component: ResultsTab }),
      raceRoute,
      createRoute({ getParentRoute: () => instanceRoute, path: '/championships', component: ChampionshipsTab }),
      championshipRoute,
    ]),
  ]),
])

export function makeRouter(queryClient: QueryClient, history?: RouterHistory) {
  return createRouter({
    routeTree,
    history,
    context: { queryClient },
    defaultPreload: 'intent',
    defaultPendingComponent: () => null,
  })
}

declare module '@tanstack/react-router' {
  interface Register {
    router: ReturnType<typeof makeRouter>
  }
}
