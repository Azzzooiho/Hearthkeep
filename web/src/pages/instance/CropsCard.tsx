// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { cropsQuery, useSetCrops, type Crops } from '../../api/crops'
import { Dialog } from '../../components/Dialog'
import { Toggle } from '../../components/forms'
import { Alert, Button, Card, CardTitle, Field } from '../../components/ui'
import { t } from '../../lib/i18n'

const whole = (s: string, min: number, max: number) => /^\d{1,4}$/.test(s) && Number(s) >= min && Number(s) <= max

/** Lets fields catch up on the growth they missed. */
export function CropsCard({ id }: { id: string }) {
  const crops = useQuery(cropsQuery(id))
  const set = useSetCrops(id)
  const [confirming, setConfirming] = useState(false)
  if (crops.error) return <Alert tone="critical">{crops.error.message}</Alert>
  if (!crops.data) return null
  const c = crops.data
  const change = (over: Partial<Crops>) =>
    set.mutate(
      { enabled: c.enabled, maxHours: c.maxHours, percent: c.percent, off: c.off, ...over },
      { onSettled: () => setConfirming(false) },
    )
  return (
    <Card>
      <CardTitle>{t('gamerules:cropsTitle')}</CardTitle>
      <p className="text-sm text-muted">{t('gamerules:cropsIntro')}</p>
      {c.supported ? (
        <div className="mt-4 flex flex-col gap-4">
          <Toggle
            label={t('gamerules:cropsOn')}
            hint={t('gamerules:cropsOnHint')}
            checked={c.enabled}
            disabled={set.isPending}
            onChange={() => setConfirming(true)}
          />
          {c.restart && <Alert tone="info">{t('gamerules:cropsRestart')}</Alert>}
          {set.error && <Alert tone="critical">{set.error.message}</Alert>}
          {c.enabled && (
            <Choices key={`${c.maxHours} ${c.percent} ${c.off}`} crops={c} busy={set.isPending} onSave={change} />
          )}
        </div>
      ) : (
        <p className="mt-2 text-sm">
          {c.tooOld ? t('gamerules:cropsTooOld', { version: c.since }) : t('gamerules:cropsPaperOnly')}
        </p>
      )}
      {confirming && (
        <Dialog
          open
          title={c.enabled ? t('gamerules:cropsOffTitle') : t('gamerules:cropsOnTitle')}
          onClose={() => setConfirming(false)}
        >
          <p className="mb-4 text-sm">{c.enabled ? t('gamerules:cropsOffBody') : t('gamerules:cropsOnBody')}</p>
          <Button loading={set.isPending} onClick={() => change({ enabled: !c.enabled })}>
            {c.enabled ? t('gamerules:cropsTurnOff') : t('gamerules:cropsTurnOn')}
          </Button>
        </Dialog>
      )}
    </Card>
  )
}

function Choices({ crops, busy, onSave }: { crops: Crops; busy: boolean; onSave: (c: Partial<Crops>) => void }) {
  const [hours, setHours] = useState(String(crops.maxHours))
  const [percent, setPercent] = useState(String(crops.percent))
  const [off, setOff] = useState(crops.off)
  const okHours = whole(hours, 1, 168)
  const okPercent = whole(percent, 10, 500)
  const dirty = hours !== String(crops.maxHours) || percent !== String(crops.percent) || `${off}` !== `${crops.off}`
  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault()
        if (okHours && okPercent) onSave({ maxHours: Number(hours), percent: Number(percent), off })
      }}
    >
      <div className="grid gap-4 sm:grid-cols-2">
        <Field
          label={t('gamerules:cropsHours')}
          hint={t('gamerules:cropsHoursHint')}
          error={okHours ? undefined : t('gamerules:cropsHoursBad')}
          inputMode="numeric"
          value={hours}
          onChange={(e) => setHours(e.target.value.trim())}
        />
        <Field
          label={t('gamerules:cropsSpeed')}
          hint={t('gamerules:cropsSpeedHint')}
          error={okPercent ? undefined : t('gamerules:cropsSpeedBad')}
          inputMode="numeric"
          value={percent}
          onChange={(e) => setPercent(e.target.value.trim())}
        />
      </div>
      <fieldset>
        <legend className="text-sm font-medium">{t('gamerules:cropsWhich')}</legend>
        <div className="mt-1 grid gap-x-4 sm:grid-cols-2 lg:grid-cols-3">
          {crops.kinds.map((k) => (
            <label key={k} className="flex min-h-11 items-center gap-2 text-sm">
              <input
                type="checkbox"
                className="size-5 accent-accent"
                checked={!off.includes(k)}
                // In the panel's order, so that going back counts as no change.
                onChange={(e) => setOff(crops.kinds.filter((x) => (x === k ? !e.target.checked : off.includes(x))))}
              />
              {t(`gamerules:crop_${k}`)}
            </label>
          ))}
        </div>
      </fieldset>
      {dirty && (
        <Button type="submit" className="self-start" disabled={!okHours || !okPercent} loading={busy}>
          {t('gamerules:cropsSave')}
        </Button>
      )}
    </form>
  )
}
