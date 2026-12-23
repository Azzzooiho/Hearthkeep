// SPDX-License-Identifier: AGPL-3.0-or-later
import type { JoinGuide } from '../api/people'
import { CopyLine } from './CopyLine'
import { t } from '../lib/i18n'

const link = /(https:\/\/[^\s]*[^\s.,;:)])/

/** Text with its web addresses as links. */
export function Linked({ text }: { text: string }) {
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
          {g.address && <CopyLine text={g.address} label={t('joinGuides:copyTheAddress', { title: g.title })} />}
          {g.host && (
            <div className="grid gap-2 sm:grid-cols-2">
              <div>
                <p className="mb-1 text-sm text-muted">{t('joinGuides:address')}</p>
                <CopyLine text={g.host} label={t('joinGuides:copyTheAddress', { title: g.title })} />
              </div>
              <div>
                <p className="mb-1 text-sm text-muted">{t('joinGuides:port')}</p>
                <CopyLine text={String(g.port)} label={t('joinGuides:copyThePort', { title: g.title })} />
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
