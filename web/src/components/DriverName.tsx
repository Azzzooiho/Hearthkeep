// SPDX-License-Identifier: AGPL-3.0-or-later
import type { RacePerson } from '../api/racing'
import { t } from '../lib/i18n'

/** A driver, with the panel account when it is known. */
export function DriverName({ person: p }: { person: RacePerson }) {
  return (
    <>
      <span className="font-medium break-words">{p.name}</span>
      {p.me ? (
        <span className="text-accent"> {t('races:you')}</span>
      ) : (
        p.account && p.account !== p.name && <span className="text-muted"> ({p.account})</span>
      )}
    </>
  )
}
