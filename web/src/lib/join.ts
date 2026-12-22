// SPDX-License-Identifier: AGPL-3.0-or-later
import type { JoinGuide } from '../api/people'

/** The same instructions as plain text, to paste into a chat. */
export function guidesAsText(name: string, guides: JoinGuide[]): string {
  const block = (g: JoinGuide) =>
    [
      g.title,
      ...(g.address ? [`Address: ${g.address}`] : []),
      ...(g.host ? [`Address: ${g.host}`, `Port: ${g.port}`] : []),
      ...(g.steps ?? []).map((s, i) => `${i + 1}. ${s}`),
    ].join('\n')
  return [`How to join ${name}`, ...guides.map(block)].join('\n\n')
}
