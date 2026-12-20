// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { ArrowUpCircle, X } from 'lucide-react'
import { useState } from 'react'
import { updateQuery } from '../api/updates'

const dismissKey = 'hearthkeep.update-dismissed'
export const updateGuideURL = 'https://github.com/Azzzooiho/hearthkeep#updating'

/** Tells admins that a newer release exists. Hidden per version once dismissed. */
export function UpdateBanner() {
  const { data } = useQuery(updateQuery)
  const [dismissed, setDismissed] = useState(() => localStorage.getItem(dismissKey))
  if (!data?.available || !data.latest || dismissed === data.latest) return null
  const latest = data.latest
  return (
    <div
      role="status"
      className="mb-5 flex items-start gap-3 rounded-lg border border-accent/40 bg-accent/10 px-4 py-3 text-sm"
    >
      <ArrowUpCircle className="mt-0.5 size-5 shrink-0 text-accent" aria-hidden />
      <div className="min-w-0 flex-1">
        <p className="font-medium">Hearthkeep {latest} is available</p>
        <p className="text-muted">
          You have {data.current}. Game servers keep running while you update.{' '}
          {data.url && (
            <a className="underline" href={data.url} target="_blank" rel="noreferrer">
              What&apos;s new
            </a>
          )}
          {data.url && ' · '}
          <a className="underline" href={updateGuideURL} target="_blank" rel="noreferrer">
            How to update
          </a>
        </p>
      </div>
      <button
        type="button"
        aria-label="Hide until the next release"
        className="-m-1 rounded p-1 text-muted hover:text-fg"
        onClick={() => {
          localStorage.setItem(dismissKey, latest)
          setDismissed(latest)
        }}
      >
        <X className="size-4" />
      </button>
    </div>
  )
}
