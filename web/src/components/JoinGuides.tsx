// SPDX-License-Identifier: AGPL-3.0-or-later
import type { JoinGuide } from '../api/people'
import { CopyLine } from './CopyLine'

const link = /(https:\/\/[^\s]*[^\s.,;:)])/

/** Text with its web addresses as links. */
function Linked({ text }: { text: string }) {
  return text.split(link).map((part, i) =>
    link.test(part) ? (
      <a key={i} href={part} rel="noreferrer noopener" className="font-medium break-all text-accent underline">
        {part}
      </a>
    ) : (
      part
    ),
  )
}

/** Step-by-step instructions, one block per kind of device. */
export function JoinGuides({ guides }: { guides: JoinGuide[] }) {
  return (
    <div className="flex flex-col gap-6">
      {guides.map((g) => (
        <section key={g.title} className="flex flex-col gap-3">
          <h3 className="font-semibold">{g.title}</h3>
          {g.address && <CopyLine text={g.address} label={`Copy the address: ${g.title}`} />}
          {g.host && (
            <div className="grid gap-2 sm:grid-cols-2">
              <div>
                <p className="mb-1 text-sm text-muted">Address</p>
                <CopyLine text={g.host} label={`Copy the address: ${g.title}`} />
              </div>
              <div>
                <p className="mb-1 text-sm text-muted">Port</p>
                <CopyLine text={String(g.port)} label={`Copy the port: ${g.title}`} />
              </div>
            </div>
          )}
          <ol className="flex list-decimal flex-col gap-1.5 pl-5 text-sm">
            {(g.steps ?? []).map((s) => (
              <li key={s}>
                <Linked text={s} />
              </li>
            ))}
          </ol>
        </section>
      ))}
    </div>
  )
}
