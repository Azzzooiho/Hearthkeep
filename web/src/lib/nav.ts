// SPDX-License-Identifier: AGPL-3.0-or-later
import {
  BookHeart,
  Boxes,
  CircleUser,
  Gamepad2,
  Globe,
  HardDrive,
  Info,
  KeyRound,
  LayoutDashboard,
  MessageSquare,
  Network,
  Puzzle,
  Server,
  ShieldCheck,
  Users,
} from 'lucide-react'
import type { Instance, Template } from '../api/instances'
import { can, type Perm } from './permissions'
import { t } from './i18n'

/** The panel's pages, for the menu and the quick search. */
export const pages = [
  { to: '/', label: t('nav:dashboard'), icon: LayoutDashboard, adminOnly: false },
  { to: '/instances', label: t('nav:gameServers'), icon: Boxes, adminOnly: false },
  { to: '/memories', label: t('nav:memories'), icon: BookHeart, adminOnly: false },
  { to: '/users', label: t('nav:users'), icon: Users, adminOnly: true },
  { to: '/steam-accounts', label: t('nav:steamAccounts'), icon: KeyRound, adminOnly: true },
  { to: '/backup-disk', label: t('nav:backupDisk'), icon: HardDrive, adminOnly: true },
  { to: '/messages', label: t('nav:messages'), icon: MessageSquare, adminOnly: true },
  { to: '/network', label: t('nav:network'), icon: Network, adminOnly: true },
  { to: '/remote', label: t('nav:remoteAccess'), icon: Globe, adminOnly: true },
  { to: '/games', label: t('nav:moreGames'), icon: Gamepad2, adminOnly: true },
  { to: '/mod-sites', label: t('nav:modSites'), icon: Puzzle, adminOnly: true },
  { to: '/security', label: t('nav:security'), icon: ShieldCheck, adminOnly: true },
  { to: '/host', label: t('nav:host'), icon: Server, adminOnly: true },
  { to: '/about', label: t('nav:about'), icon: Info, adminOnly: true },
  { to: '/account', label: t('nav:yourAccount'), icon: CircleUser, adminOnly: false },
] as const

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

const tabs: {
  to: string
  label: string
  exact?: boolean
  perm?: Perm
  admin?: boolean
  feature?: Feature
  map?: boolean
}[] = [
  { to: '/instances/$id', label: t('nav:overview'), exact: true },
  { to: '/instances/$id/join', label: t('nav:howToJoin') },
  { to: '/instances/$id/console', label: t('nav:console'), perm: 'console.read' },
  { to: '/instances/$id/files', label: t('nav:files'), perm: 'files.read' },
  { to: '/instances/$id/settings', label: t('nav:settings'), perm: 'settings' },
  { to: '/instances/$id/players', label: t('nav:players'), feature: 'players' },
  { to: '/instances/$id/leaderboards', label: t('nav:leaderboards'), feature: 'stats' },
  { to: '/instances/$id/memories', label: t('nav:memories') },
  { to: '/instances/$id/seasons', label: t('nav:seasons'), feature: 'seasons' },
  { to: '/instances/$id/map', label: t('nav:map'), map: true },
  { to: '/instances/$id/worlds', label: t('nav:worlds'), perm: 'files.read', feature: 'worlds' },
  { to: '/instances/$id/gamerules', label: t('nav:gameRules'), perm: 'gamerules', feature: 'gamerules' },
  { to: '/instances/$id/packs', label: t('nav:packs'), perm: 'files.read', feature: 'packs' },
  { to: '/instances/$id/mods', label: t('nav:mods'), perm: 'files.read', feature: 'mods' },
  { to: '/instances/$id/racing', label: t('nav:raceWeekend'), feature: 'weekend' },
  { to: '/instances/$id/results', label: t('nav:results'), feature: 'racing' },
  { to: '/instances/$id/championships', label: t('nav:championships'), feature: 'racing' },
  { to: '/instances/$id/backups', label: t('nav:backups'), perm: 'backups' },
  { to: '/instances/$id/schedule', label: t('nav:schedule'), perm: 'schedule' },
  { to: '/instances/$id/metrics', label: t('nav:metrics') },
  { to: '/instances/$id/performance', label: t('nav:performance'), perm: 'performance', feature: 'performance' },
  { to: '/instances/$id/network', label: t('nav:network') },
  { to: '/instances/$id/access', label: t('nav:access'), admin: true },
]

/** The pages of one server that its game has and the user may open. */
export function serverTabs(
  inst: Pick<Instance, 'permissions' | 'map'>,
  template: Template | undefined,
  isAdmin: boolean,
) {
  const f = template?.features
  // The weekend page also holds the uploaded cars and tracks.
  const has = (x?: Feature) => !x || (x === 'weekend' ? !!f?.content || (!!f?.racing && can(inst, 'racing')) : !!f?.[x])
  return tabs.filter(
    (item) =>
      has(item.feature) && (!item.map || inst.map) && (item.admin ? isAdmin : !item.perm || can(inst, item.perm)),
  )
}
