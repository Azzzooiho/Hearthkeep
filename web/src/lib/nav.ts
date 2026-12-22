// SPDX-License-Identifier: AGPL-3.0-or-later
import {
  Boxes,
  CircleUser,
  Gamepad2,
  Globe,
  Info,
  KeyRound,
  LayoutDashboard,
  Network,
  Puzzle,
  Server,
  ShieldCheck,
  Users,
} from 'lucide-react'
import type { Instance, Template } from '../api/instances'
import { can, type Perm } from './permissions'

/** The panel's pages, for the menu and the quick search. */
export const pages = [
  { to: '/', label: 'Dashboard', icon: LayoutDashboard, adminOnly: false },
  { to: '/instances', label: 'Game servers', icon: Boxes, adminOnly: false },
  { to: '/users', label: 'Users', icon: Users, adminOnly: true },
  { to: '/steam-accounts', label: 'Steam accounts', icon: KeyRound, adminOnly: true },
  { to: '/network', label: 'Network', icon: Network, adminOnly: true },
  { to: '/remote', label: 'Remote access', icon: Globe, adminOnly: true },
  { to: '/games', label: 'More games', icon: Gamepad2, adminOnly: true },
  { to: '/mod-sites', label: 'Mod sites', icon: Puzzle, adminOnly: true },
  { to: '/security', label: 'Security', icon: ShieldCheck, adminOnly: true },
  { to: '/host', label: 'Host', icon: Server, adminOnly: true },
  { to: '/about', label: 'About', icon: Info, adminOnly: true },
  { to: '/account', label: 'Your account', icon: CircleUser, adminOnly: false },
] as const

type Feature = 'worlds' | 'players' | 'packs' | 'mods' | 'racing'

const tabs: { to: string; label: string; exact?: boolean; perm?: Perm; admin?: boolean; feature?: Feature }[] = [
  { to: '/instances/$id', label: 'Overview', exact: true },
  { to: '/instances/$id/join', label: 'How to join' },
  { to: '/instances/$id/console', label: 'Console', perm: 'console.read' },
  { to: '/instances/$id/files', label: 'Files', perm: 'files.read' },
  { to: '/instances/$id/settings', label: 'Settings', perm: 'settings' },
  { to: '/instances/$id/players', label: 'Players', feature: 'players' },
  { to: '/instances/$id/worlds', label: 'Worlds', perm: 'files.read', feature: 'worlds' },
  { to: '/instances/$id/packs', label: 'Packs', perm: 'files.read', feature: 'packs' },
  { to: '/instances/$id/mods', label: 'Mods', perm: 'files.read', feature: 'mods' },
  { to: '/instances/$id/racing', label: 'Cars & grid', feature: 'racing' },
  { to: '/instances/$id/backups', label: 'Backups', perm: 'backups' },
  { to: '/instances/$id/schedule', label: 'Schedule', perm: 'schedule' },
  { to: '/instances/$id/metrics', label: 'Metrics' },
  { to: '/instances/$id/network', label: 'Network' },
  { to: '/instances/$id/access', label: 'Access', admin: true },
]

/** The pages of one server that its game has and the user may open. */
export function serverTabs(inst: Pick<Instance, 'permissions'>, template: Template | undefined, isAdmin: boolean) {
  const f = template?.features
  const has = (x?: Feature) => !x || (x === 'racing' ? !!(f?.entryList || f?.content) : !!f?.[x])
  return tabs.filter((t) => has(t.feature) && (t.admin ? isAdmin : !t.perm || can(inst, t.perm)))
}
