// SPDX-License-Identifier: AGPL-3.0-or-later
import type { Session } from '../api/hooks'

/** Permission names, as the API uses them. */
export type Perm =
  | 'instance.view'
  | 'console.read'
  | 'console.write'
  | 'power'
  | 'files.read'
  | 'files.write'
  | 'backups'
  | 'schedule'
  | 'settings'
  | 'gamerules'
  | 'friends'
  | 'performance'
  | 'racing'
  | 'tunnels'
  | 'memory'
  | 'seasons'
  | 'memories'
  | 'instance.manage'
  | 'instances.create'

/** Whether the signed-in user may do p on a server. The API checks again. */
export function can(inst: { permissions?: string[] } | undefined, p: Perm): boolean {
  return !!inst?.permissions?.includes(p)
}

/** Whether the signed-in user holds p on every server, or panel-wide. */
export function canPanel(session: Pick<Session, 'user' | 'permissions'>, p: Perm): boolean {
  return session.user.isAdmin || session.permissions.includes(p)
}
