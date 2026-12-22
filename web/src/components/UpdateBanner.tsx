// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { ArrowUpCircle, LoaderCircle } from 'lucide-react'
import { useEffect, useRef } from 'react'
import { updateQuery, updating, type UpdateInfo } from '../api/updates'
import { reloadPage } from '../lib/reload'
import { t } from '../lib/i18n'

/** A small link in the header for admins when a newer release exists. */
export function UpdateBadge() {
  const { data } = useQuery(updateQuery)
  if (!data?.available || !data.enabled) return null
  return (
    <Link
      to="/about"
      className="inline-flex min-h-9 items-center gap-1.5 rounded-full bg-accent/15 px-3 text-xs font-medium text-accent hover:bg-accent/25"
    >
      <ArrowUpCircle className="size-4" aria-hidden />
      {t('updateBanner:updateAvailable')}
    </Link>
  )
}

function step(u: UpdateInfo, offline: boolean): string {
  if (offline) return t('updateBanner:thePanelIsRestartingThis')
  switch (u.progress?.phase) {
    case 'downloading':
      return t('updateBanner:downloadingAndCheckingTheNew')
    case 'checking':
      return t('updateBanner:makingSureTheNewVersion')
    case 'rolling-back':
      return t('updateBanner:theNewVersionDidNot')
    default:
      return t('updateBanner:installing')
  }
}

/** Covers the page while the panel updates itself, then loads the new version. */
export function UpdateOverlay() {
  const { data, isError } = useQuery(updateQuery)
  const seen = useRef(false)
  const busy = updating(data)
  const phase = data?.progress?.phase
  useEffect(() => {
    if (busy) seen.current = true
    else if (seen.current) {
      seen.current = false
      // The web pages belong to the version: fetch the new ones.
      if (phase === 'done') reloadPage()
    }
  }, [busy, phase])
  if (!busy || !data) return null
  return (
    <div
      role="alertdialog"
      aria-modal="true"
      aria-label={t('updateBanner:updatingHearthkeep')}
      className="fixed inset-0 z-50 flex items-center justify-center bg-bg p-6"
    >
      <div className="flex max-w-sm flex-col items-center gap-3 text-center">
        <LoaderCircle className="size-10 animate-spin text-accent" aria-hidden />
        <h2 className="text-xl font-semibold">{t('updateBanner:updatingTo', { to: data.progress?.to })}</h2>
        <p role="status">{step(data, isError)}</p>
        <p className="text-sm text-muted">{t('updateBanner:thisUsuallyTakesAboutA')}</p>
      </div>
    </div>
  )
}
