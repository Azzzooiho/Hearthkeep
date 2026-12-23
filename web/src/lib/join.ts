// SPDX-License-Identifier: AGPL-3.0-or-later
import type { JoinGuide, JoinPack } from '../api/people'
import { t } from './i18n'

/** How a player gets the modpack a server needs. */
export function packSteps(pack: JoinPack): string[] {
  return [
    t('joinPack:getTheApp'),
    pack.url ? t('joinPack:openThePage') : t('joinPack:openTheFile'),
    t('joinPack:pressPlay', { name: pack.name }),
  ]
}

/** The same instructions as plain text, to paste into a chat. */
export function guidesAsText(name: string, guides: JoinGuide[], pack?: JoinPack): string {
  const block = (g: JoinGuide) =>
    [
      g.title,
      ...(g.address ? [t('join:address', { address: g.address })] : []),
      ...(g.host ? [t('join:address2', { host: g.host }), t('join:port', { port: g.port })] : []),
      ...(g.steps ?? []).map((s, i) => `${i + 1}. ${s}`),
    ].join('\n')
  const mods = pack && [
    t('joinPack:youNeed', { name: pack.name, version: pack.version }),
    ...(pack.url ? [pack.url] : []),
    ...packSteps(pack).map((s, i) => `${i + 1}. ${s}`),
  ]
  return [t('join:howToJoin', { name }), ...(mods ? [mods.join('\n')] : []), ...guides.map(block)].join('\n\n')
}
