// SPDX-License-Identifier: AGPL-3.0-or-later
import type { JoinGuide } from '../api/people'
import { t } from './i18n'

/** The same instructions as plain text, to paste into a chat. */
export function guidesAsText(name: string, guides: JoinGuide[]): string {
  const block = (g: JoinGuide) =>
    [
      g.title,
      ...(g.address ? [t('join:address', { address: g.address })] : []),
      ...(g.host ? [t('join:address2', { host: g.host }), t('join:port', { port: g.port })] : []),
      ...(g.steps ?? []).map((s, i) => `${i + 1}. ${s}`),
    ].join('\n')
  return [t('join:howToJoin', { name }), ...guides.map(block)].join('\n\n')
}
