// SPDX-License-Identifier: AGPL-3.0-or-later
import clsx from 'clsx'
import type { Schemas } from '../api/client'
import { t } from '../lib/i18n'

/** The changes between two versions of a text. */
export function DiffLines({ lines }: { lines: Schemas['Line'][] }) {
  return (
    <div className="my-2 overflow-x-auto rounded-lg border border-border bg-bg font-mono text-sm">
      <div className="w-max min-w-full py-1">
        {lines.map((l, i) =>
          l.kind === 'gap' ? (
            <div key={i} className="px-3 text-muted" aria-hidden>
              ⋯
            </div>
          ) : (
            <div
              key={i}
              className={clsx(
                'px-3 whitespace-pre',
                l.kind === 'added' && 'bg-ok/15',
                l.kind === 'removed' && 'bg-danger/15',
                l.kind === 'same' && 'text-muted',
              )}
            >
              <span aria-hidden>{l.kind === 'added' ? '+ ' : l.kind === 'removed' ? '− ' : '  '}</span>
              {l.kind !== 'same' && (
                <span className="sr-only">
                  {l.kind === 'added' ? t('diffLines:new') + ' ' : t('diffLines:before') + ' '}
                </span>
              )}
              {l.text}
            </div>
          ),
        )}
      </div>
    </div>
  )
}
