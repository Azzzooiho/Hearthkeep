// SPDX-License-Identifier: AGPL-3.0-or-later
import { Volume2, VolumeX } from 'lucide-react'
import { useEffect } from 'react'
import type { Instance } from '../api/instances'
import { t } from '../lib/i18n'
import { crackle, setSounds, useSounds } from '../lib/sounds'
import { gathering } from './gathering'
import { Room } from './Room'

// The picture on the home screen. A new scene only has to take SceneProps.
const Scene = Room

/** The group's fire: how it burns shows who is here. */
export function Hearth({ servers, username }: { servers: Instance[]; username: string }) {
  const { title, text, ...scene } = gathering(servers)
  const { on } = useSounds()
  useEffect(() => {
    crackle(scene.fire)
    return () => crackle(0)
  }, [scene.fire, on])
  return (
    <section className="overflow-hidden rounded-2xl border border-border bg-surface">
      <Scene {...scene} />
      <div className="px-4 py-4 sm:px-6">
        <div className="flex items-center justify-between gap-3">
          <p className="text-sm text-muted">{t('dashboard:welcomeBack', { username })}</p>
          <button
            type="button"
            aria-pressed={on}
            aria-label={on ? t('sounds:turnOff') : t('sounds:turnOn')}
            title={on ? t('sounds:turnOff') : t('sounds:turnOn')}
            onClick={() => setSounds({ on: !on })}
            className="-my-3 -mr-2 flex size-11 shrink-0 items-center justify-center rounded-lg text-muted hover:bg-surface-2 hover:text-fg"
          >
            {on ? <Volume2 className="size-5" aria-hidden /> : <VolumeX className="size-5" aria-hidden />}
          </button>
        </div>
        <h2 className="mt-1 text-2xl text-balance sm:text-3xl">{title}</h2>
        <p className="mt-1 text-muted">{text}</p>
      </div>
    </section>
  )
}
