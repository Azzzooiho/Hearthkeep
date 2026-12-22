// SPDX-License-Identifier: AGPL-3.0-or-later
import { Fragment, type ReactNode } from 'react'

/** Bold, code and https links; everything else is plain text. */
function inline(text: string): ReactNode[] {
  const re = /\*\*(.+?)\*\*|`([^`]+)`|\[([^\]]+)\]\((https:\/\/[^\s)]+)\)/g
  const out: ReactNode[] = []
  let last = 0
  for (const m of text.matchAll(re)) {
    if (m.index > last) out.push(text.slice(last, m.index))
    if (m[1]) out.push(<strong key={m.index}>{m[1]}</strong>)
    else if (m[2]) out.push(<code key={m.index}>{m[2]}</code>)
    else
      out.push(
        <a key={m.index} href={m[4]} target="_blank" rel="noreferrer noopener" className="text-accent underline">
          {m[3]}
        </a>,
      )
    last = m.index + m[0].length
  }
  if (last < text.length) out.push(text.slice(last))
  return out
}

/**
 * Shows the simple Markdown of release notes: headings, lists, paragraphs.
 * It builds React elements, never HTML from the text.
 */
export function Markdown({ text }: { text: string }) {
  const blocks: ReactNode[] = []
  let list: string[] = []
  let para: string[] = []
  const flush = () => {
    if (list.length) {
      blocks.push(
        <ul key={blocks.length} className="list-disc space-y-1 pl-5">
          {list.map((l, i) => (
            <li key={i}>{inline(l)}</li>
          ))}
        </ul>,
      )
    }
    if (para.length) blocks.push(<p key={blocks.length}>{inline(para.join(' '))}</p>)
    list = []
    para = []
  }
  for (const raw of text.split(/\r?\n/)) {
    const line = raw.trim()
    const heading = /^#{1,6}\s+(.*)$/.exec(line)
    const item = /^[-*]\s+(.*)$/.exec(line)
    if (!line) flush()
    else if (heading) {
      flush()
      blocks.push(
        <h3 key={blocks.length} className="font-semibold">
          {inline(heading[1] ?? '')}
        </h3>,
      )
    } else if (item) {
      if (para.length) flush()
      list.push(item[1] ?? '')
    } else if (list.length) list[list.length - 1] += ' ' + line
    else para.push(line)
  }
  flush()
  return (
    <div className="flex flex-col gap-2 text-sm break-words">
      {blocks.map((b, i) => (
        <Fragment key={i}>{b}</Fragment>
      ))}
    </div>
  )
}
