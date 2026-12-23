// SPDX-License-Identifier: AGPL-3.0-or-later
import { t } from './i18n'

/** Filters for the audit log, by action prefix. */
export const auditGroups = [
  { value: '', label: t('audit:everything') },
  { value: 'auth.', label: t('audit:signInsAndTwoStep') },
  { value: 'instance.', label: t('audit:gameServers') },
  { value: 'player.', label: t('audit:players') },
  { value: 'file.', label: t('audit:files') },
  { value: 'mod.', label: t('audit:mods') },
  { value: 'world.', label: t('audit:worlds') },
  { value: 'preset.', label: t('audit:presets') },
  { value: 'backup.', label: t('audit:backups') },
  { value: 'schedule.', label: t('audit:scheduledTasks') },
  { value: 'network.', label: t('audit:network') },
  { value: 'user.', label: t('audit:userAccounts') },
  { value: 'grant.', label: t('audit:access') },
  { value: 'invite.', label: t('audit:invitations') },
  { value: 'security.', label: t('audit:securitySettings') },
  { value: 'system.', label: t('audit:panelUpdatesAndMaintenance') },
]

const labels: Record<string, string> = {
  'auth.login': t('audit:signedIn'),
  'auth.login_failed': t('audit:failedSignIn'),
  'auth.login_throttled': t('audit:signInBlockedAfterToo'),
  'auth.logout': t('audit:signedOut'),
  'auth.sftp_login': t('audit:signedInOverSftp'),
  'auth.sftp_login_failed': t('audit:failedSftpSignIn'),
  'auth.sftp_login_throttled': t('audit:sftpSignInBlockedAfter'),
  'auth.password_changed': t('audit:changedTheirPassword'),
  'auth.two_factor_enabled': t('audit:turnedOnTwoStepLogin'),
  'auth.two_factor_disabled': t('audit:turnedOffTwoStepLogin'),
  'auth.recovery_code_used': t('audit:usedARecoveryCode'),
  'auth.recovery_codes_replaced': t('audit:madeNewRecoveryCodes'),
  'user.two_factor_reset': t('audit:turnedOffSomeonesTwoStep'),
  'user.two_factor_reset_cli': t('audit:twoStepLoginTurnedOff'),
  'user.password_reset': t('audit:setSomeonesPassword'),
  'user.password_reset_cli': t('audit:passwordResetFromTheServer'),
  'security.update': t('audit:changedSecuritySettings'),
  'system.update_started': t('audit:startedAPanelUpdate'),
  'system.update_done': t('audit:panelUpdated'),
  'system.update_rolled_back': t('audit:panelUpdateUndone'),
  'system.update_failed': t('audit:panelUpdateFailed'),
  'system.maintenance': t('audit:switchedMaintenanceModeForThe'),
  'instance.maintenance': t('audit:switchedMaintenanceMode'),
  'system.update_preferences': t('audit:changedTheUpdateSettings'),
  'setup.completed': t('audit:setUpThePanel'),
  'setup.token_rejected': t('audit:wrongSetupToken'),
  'instance.create': t('audit:createdAServer'),
  'instance.delete': t('audit:deletedAServer'),
  'instance.version': t('audit:changedTheVersion'),
  'instance.start': t('audit:startedAServer'),
  'instance.empty_stop': t('audit:stoppedBecauseNobodyWasPlaying'),
  'instance.wake': t('audit:wokenUpByAPlayer'),
  'instance.countdown': t('audit:startedARestartCountdown'),
  'instance.countdown_cancel': t('audit:cancelledARestartCountdown'),
  'instance.countdown_restart': t('audit:restartedAfterACountdown'),
  'instance.forwarding': t('audit:changedAutomaticPortOpeningOn'),
  'instance.firewall': t('audit:openedAServersPortsIn'),
  'network.router_opened': t('audit:portOpenedOnTheRouter'),
  'network.router_closed': t('audit:portClosedOnTheRouter'),
  'network.firewall_closed': t('audit:portClosedInTheFirewall'),
  'network.settings': t('audit:changedTheNetworkSettings'),
  'system.tailscale': t('audit:changedTailscale'),
  'template.install': t('audit:installedAGameTemplate'),
  'template.remove': t('audit:removedAGameTemplate'),
  'network.duckdns': t('audit:changedDuckdns'),
  'file.restore': t('audit:wentBackToAnEarlier'),
  'world.import': t('audit:importedAWorld'),
  'world.download': t('audit:downloadedAWorld'),
  'preset.save': t('audit:savedAPreset'),
  'preset.delete': t('audit:deletedAPreset'),
  'instance.command': t('audit:ranAConsoleCommand'),
  'instance.bridge': t('audit:changedWhetherBedrockPlayersCan'),
  'instance.join_page': t('audit:changedTheHowToJoin'),
  'player.kick': t('audit:kickedAPlayer'),
  'player.ban': t('audit:bannedAPlayer'),
  'player.unban': t('audit:liftedABan'),
  'player.op': t('audit:madeAPlayerAnOperator'),
  'player.deop': t('audit:removedAnOperator'),
  'player.allow': t('audit:addedAPlayerToThe'),
  'player.disallow': t('audit:removedAPlayerFromThe'),
  'player.approve': t('audit:letAFriendIn'),
  'player.decline': t('audit:declinedARequest'),
  'player.hide': t('audit:changedWhoIsOnTheBoards'),
  'network.join_site': t('audit:changedThePublicJoinPage'),
  'network.join_site_firewall': t('audit:openedTheJoinPagesPort'),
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
