// SPDX-License-Identifier: AGPL-3.0-or-later
import { useId } from 'react'
import { t } from '../lib/i18n'
import { play, setSounds, useSounds } from '../lib/sounds'
import { Toggle } from './forms'
import { Button, Card, CardTitle } from './ui'

/** Sounds on this device: off by default, with a volume and a try-out. */
export function SoundCard() {
  const { on, volume } = useSounds()
  const id = useId()
  const percent = Math.round(volume * 100)
  return (
    <Card>
      <CardTitle>{t('sounds:sounds')}</CardTitle>
      <div className="flex flex-col gap-4 text-sm">
        <Toggle
          label={t('sounds:playSounds')}
          hint={t('sounds:what')}
          checked={on}
          onChange={(v) => setSounds({ on: v })}
        />
        {on && (
          <>
            <div>
              <label htmlFor={id} className="font-medium">
                {t('sounds:volume')}
              </label>
              <div className="flex items-center gap-3">
                <input
                  id={id}
                  type="range"
                  min={0}
                  max={100}
                  step={5}
                  value={percent}
                  onChange={(e) => setSounds({ volume: Number(e.target.value) / 100 })}
                  className="min-h-11 flex-1 accent-accent"
                />
                <span className="w-12 text-right tabular-nums">{t('sounds:percent', { percent })}</span>
              </div>
            </div>
            <div className="flex flex-wrap gap-2">
              <Button variant="secondary" onClick={() => play('ready')}>
                {t('sounds:tryReady')}
              </Button>
              <Button variant="secondary" onClick={() => play('trouble')}>
                {t('sounds:tryTrouble')}
              </Button>
            </div>
          </>
        )}
      </div>
    </Card>
  )
}
