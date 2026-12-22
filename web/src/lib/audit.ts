// SPDX-License-Identifier: AGPL-3.0-or-later

/** Filters for the audit log, by action prefix. */
export const auditGroups = [
  { value: '', label: 'Everything' },
  { value: 'auth.', label: 'Sign-ins and two-step login' },
  { value: 'instance.', label: 'Game servers' },
  { value: 'player.', label: 'Players' },
  { value: 'file.', label: 'Files' },
  { value: 'mod.', label: 'Mods' },
  { value: 'world.', label: 'Worlds' },
  { value: 'preset.', label: 'Presets' },
  { value: 'backup.', label: 'Backups' },
  { value: 'schedule.', label: 'Scheduled tasks' },
  { value: 'network.', label: 'Network' },
  { value: 'user.', label: 'User accounts' },
  { value: 'grant.', label: 'Access' },
  { value: 'invite.', label: 'Invitations' },
  { value: 'security.', label: 'Security settings' },
  { value: 'system.', label: 'Panel updates and maintenance' },
]

const labels: Record<string, string> = {
  'auth.login': 'Signed in',
  'auth.login_failed': 'Failed sign-in',
  'auth.login_throttled': 'Sign-in blocked after too many tries',
  'auth.logout': 'Signed out',
  'auth.sftp_login': 'Signed in over SFTP',
  'auth.sftp_login_failed': 'Failed SFTP sign-in',
  'auth.sftp_login_throttled': 'SFTP sign-in blocked after too many tries',
  'auth.password_changed': 'Changed their password',
  'auth.two_factor_enabled': 'Turned on two-step login',
  'auth.two_factor_disabled': 'Turned off two-step login',
  'auth.recovery_code_used': 'Used a recovery code',
  'auth.recovery_codes_replaced': 'Made new recovery codes',
  'user.two_factor_reset': "Turned off someone's two-step login",
  'user.two_factor_reset_cli': 'Two-step login turned off from the server',
  'user.password_reset': "Set someone's password",
  'user.password_reset_cli': 'Password reset from the server',
  'security.update': 'Changed security settings',
  'system.update_started': 'Started a panel update',
  'system.update_done': 'Panel updated',
  'system.update_rolled_back': 'Panel update undone',
  'system.update_failed': 'Panel update failed',
  'system.maintenance': 'Switched maintenance mode for the panel',
  'instance.maintenance': 'Switched maintenance mode',
  'system.update_preferences': 'Changed the update settings',
  'setup.completed': 'Set up the panel',
  'setup.token_rejected': 'Wrong setup token',
  'instance.create': 'Created a server',
  'instance.delete': 'Deleted a server',
  'instance.version': 'Changed the version',
  'instance.start': 'Started a server',
  'instance.empty_stop': 'Stopped because nobody was playing',
  'instance.wake': 'Woken up by a player',
  'instance.countdown': 'Started a restart countdown',
  'instance.countdown_cancel': 'Cancelled a restart countdown',
  'instance.countdown_restart': 'Restarted after a countdown',
  'instance.forwarding': 'Changed automatic port opening on the router',
  'instance.firewall': "Opened a server's ports in the firewall",
  'network.router_opened': 'Port opened on the router',
  'network.router_closed': 'Port closed on the router',
  'network.firewall_closed': 'Port closed in the firewall',
  'network.settings': 'Changed the network settings',
  'system.tailscale': 'Changed Tailscale',
  'template.install': 'Installed a game template',
  'template.remove': 'Removed a game template',
  'network.duckdns': 'Changed DuckDNS',
  'file.restore': 'Went back to an earlier version of a file',
  'world.import': 'Imported a world',
  'world.download': 'Downloaded a world',
  'preset.save': 'Saved a preset',
  'preset.delete': 'Deleted a preset',
  'instance.command': 'Ran a console command',
  'instance.bridge': 'Changed whether Bedrock players can join',
  'instance.join_page': 'Changed the How to join page',
  'player.kick': 'Kicked a player',
  'player.ban': 'Banned a player',
  'player.unban': 'Lifted a ban',
  'player.op': 'Made a player an operator',
  'player.deop': 'Removed an operator',
  'player.allow': 'Added a player to the whitelist',
  'player.disallow': 'Removed a player from the whitelist',
}

/** A short description of an action, falling back to the action itself. */
export function describeAction(action: string): string {
  return labels[action] ?? action
}

/** Actions worth a second look: failures and security changes. */
export function isNotable(action: string): boolean {
  return /failed|throttled|rejected|two_factor_(disabled|reset)|recovery_code_used|security\.update|update_rolled_back/.test(
    action,
  )
}
