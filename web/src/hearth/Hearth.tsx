// SPDX-License-Identifier: AGPL-3.0-or-later
import type { Instance } from '../api/instances'
import { t } from '../lib/i18n'
import { gathering } from './gathering'
import { Room } from './Room'

// The picture on the home screen. A new scene only has to take SceneProps.
const Scene = Room

/** The group's fire: how it burns shows who is here. */
export function Hearth({ servers, username }: { servers: Instance[]; username: string }) {
  const { title, text, ...scene } = gathering(servers)
  return (
    <section className="overflow-hidden rounded-2xl border border-border bg-surface">
      <Scene {...scene} />
      <div className="px-4 py-4 sm:px-6">
        <p className="text-sm text-muted">{t('dashboard:welcomeBack', { username })}</p>
        <h2 className="mt-1 text-2xl text-balance sm:text-3xl">{title}</h2>
        <p className="mt-1 text-muted">{text}</p>
      </div>
    </section>
  )
}
