// SPDX-License-Identifier: AGPL-3.0-or-later
import {
  BookHeart,
  Boxes,
  CircleUser,
  Gamepad2,
  Globe,
  HardDrive,
  House,
  Info,
  KeyRound,
  LayoutDashboard,
  LibraryBig,
  MemoryStick,
  MessageSquare,
  Network,
  Puzzle,
  Server,
  ShieldCheck,
  SlidersHorizontal,
  Users,
  type LucideIcon,
} from 'lucide-react'
import type { Instance, Template } from '../api/instances'
import { can, type Perm } from './permissions'
import { t } from './i18n'

/** The menu. */
export const menu = [
  { to: '/', label: t('nav:dashboard'), icon: LayoutDashboard, adminOnly: false },
  { to: '/instances', label: t('nav:gameServers'), icon: Boxes, adminOnly: false },
  { to: '/memories', label: t('nav:memories'), icon: BookHeart, adminOnly: false },
  { to: '/users', label: t('nav:users'), icon: Users, adminOnly: true },
  { to: '/settings', label: t('nav:panelSettings'), icon: SlidersHorizontal, adminOnly: true },
  { to: '/account', label: t('nav:yourAccount'), icon: CircleUser, adminOnly: false },
] as const

/** The pages under "Panel settings": things to set up once. */
export const settingsPages: {
  title: string
  pages: { to: string; label: string; hint: string; icon: LucideIcon }[]
}[] = [
  {
    title: t('nav:keepSafe'),
    pages: [
      { to: '/safety', label: t('nav:safetyCheck'), hint: t('nav:safetyCheckHint'), icon: House },
      { to: '/backup-disk', label: t('nav:backupDisk'), hint: t('nav:backupDiskHint'), icon: HardDrive },
      { to: '/security', label: t('nav:security'), hint: t('nav:securityHint'), icon: ShieldCheck },
    ],
  },
  {
    title: t('nav:friendsAndConnection'),
    pages: [
      { to: '/network', label: t('nav:network'), hint: t('nav:networkHint'), icon: Network },
      { to: '/remote', label: t('nav:remoteAccess'), hint: t('nav:remoteAccessHint'), icon: Globe },
      { to: '/messages', label: t('nav:messages'), hint: t('nav:messagesHint'), icon: MessageSquare },
    ],
  },
  {
    title: t('nav:gamesAndMods'),
    pages: [
      { to: '/games', label: t('nav:moreGames'), hint: t('nav:moreGamesHint'), icon: Gamepad2 },
      { to: '/mod-sites', label: t('nav:modSites'), hint: t('nav:modSitesHint'), icon: Puzzle },
      { to: '/steam-accounts', label: t('nav:steamAccounts'), hint: t('nav:steamAccountsHint'), icon: KeyRound },
    ],
  },
  {
    title: t('nav:thisMachine'),
    pages: [
      { to: '/host', label: t('nav:host'), hint: t('nav:hostHint'), icon: Server },
      { to: '/shelf', label: t('nav:whatFits'), hint: t('nav:whatFitsHint'), icon: LibraryBig },
      { to: '/memory', label: t('nav:compressedMemory'), hint: t('nav:compressedMemoryHint'), icon: MemoryStick },
      { to: '/about', label: t('nav:about'), hint: t('nav:aboutHint'), icon: Info },
    ],
  },
]

const underSettings = settingsPages.flatMap((g) => g.pages)

/** Whether a page is reached through "Panel settings". */
export const isSettingsPage = (path: string) => underSettings.some((p) => p.to === path)

/** Every page of the panel, for the quick search. */
export const pages = [...menu, ...underSettings.map((p) => ({ ...p, adminOnly: true }))]

type Feature =
  | 'seasons'
  | 'worlds'
  | 'players'
  | 'packs'
  | 'mods'
  | 'racing'
  | 'weekend'
  | 'gamerules'
  | 'stats'
  | 'performance'

interface Tab {
  to: string
  label: string
  exact?: boolean
  perm?: Perm
  admin?: boolean
  feature?: Feature
  map?: boolean
}

const groups: { key: string; label: string; tabs: Tab[] }[] = [
  {
    key: 'overview',
    label: t('nav:overview'),
    tabs: [{ to: '/instances/$id', label: t('nav:overview'), exact: true }],
  },
  {
    key: 'players',
    label: t('nav:players'),
    tabs: [
      { to: '/instances/$id/join', label: t('nav:howToJoin') },
      { to: '/instances/$id/players', label: t('nav:whoPlays'), feature: 'players' },
      { to: '/instances/$id/leaderboards', label: t('nav:leaderboards'), feature: 'stats' },
      { to: '/instances/$id/memories', label: t('nav:memories') },
      { to: '/instances/$id/access', label: t('nav:access'), admin: true },
    ],
  },
  {
    key: 'racing',
    label: t('nav:racing'),
    tabs: [
      { to: '/instances/$id/racing', label: t('nav:raceWeekend'), feature: 'weekend' },
      { to: '/instances/$id/results', label: t('nav:results'), feature: 'racing' },
      { to: '/instances/$id/championships', label: t('nav:championships'), feature: 'racing' },
    ],
  },
  {
    key: 'world',
    label: t('nav:world'),
    tabs: [
      { to: '/instances/$id/map', label: t('nav:map'), map: true },
      { to: '/instances/$id/gamerules', label: t('nav:gameRules'), perm: 'gamerules', feature: 'gamerules' },
      { to: '/instances/$id/worlds', label: t('nav:worlds'), perm: 'files.read', feature: 'worlds' },
      { to: '/instances/$id/seasons', label: t('nav:seasons'), feature: 'seasons' },
    ],
  },
  {
    key: 'settings',
    label: t('nav:settings'),
    tabs: [
      { to: '/instances/$id/settings', label: t('nav:gameSettings'), perm: 'settings' },
      { to: '/instances/$id/mods', label: t('nav:mods'), perm: 'files.read', feature: 'mods' },
      { to: '/instances/$id/packs', label: t('nav:packs'), perm: 'files.read', feature: 'packs' },
      { to: '/instances/$id/network', label: t('nav:network') },
    ],
  },
  {
    key: 'safety',
    label: t('nav:safety'),
    tabs: [
      { to: '/instances/$id/backups', label: t('nav:backups'), perm: 'backups' },
      { to: '/instances/$id/schedule', label: t('nav:schedule'), perm: 'schedule' },
    ],
  },
  {
    key: 'tools',
    label: t('nav:tools'),
    tabs: [
      { to: '/instances/$id/console', label: t('nav:console'), perm: 'console.read' },
      { to: '/instances/$id/files', label: t('nav:files'), perm: 'files.read' },
      { to: '/instances/$id/performance', label: t('nav:performance'), perm: 'performance', feature: 'performance' },
      { to: '/instances/$id/metrics', label: t('nav:metrics') },
    ],
  },
]

/** The pages of one server that its game has and the user may open, in groups. */
export function serverGroups(
  inst: Pick<Instance, 'permissions' | 'map'>,
  template: Template | undefined,
  isAdmin: boolean,
) {
  const f = template?.features
  // The weekend page also holds the uploaded cars and tracks.
  const has = (x?: Feature) => !x || (x === 'weekend' ? !!f?.content || (!!f?.racing && can(inst, 'racing')) : !!f?.[x])
  const open = (item: Tab) =>
    has(item.feature) && (!item.map || inst.map) && (item.admin ? isAdmin : !item.perm || can(inst, item.perm))
  return (
    groups
      .map((g) => ({ ...g, tabs: g.tabs.filter(open) }))
      .filter((g) => g.tabs.length > 0)
      // A group of one is named after its page.
      .map((g) => (g.tabs.length === 1 ? { ...g, label: g.tabs[0]!.label } : g))
  )
}

/** The same pages in one list, for the quick search. */
export const serverTabs = (...of: Parameters<typeof serverGroups>) => serverGroups(...of).flatMap((g) => g.tabs)

/** Whether a page of a server, or one below it, is open. */
export function tabOpen(item: Pick<Tab, 'to' | 'exact'>, id: string, path: string) {
  const at = item.to.replace('$id', id)
  const here = path.replace(/\/+$/, '')
  return here === at || (!item.exact && here.startsWith(`${at}/`))
}
