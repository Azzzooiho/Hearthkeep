// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { useEffect, useRef, useState } from 'react'
import type { Instance } from '../api/instances'
import { seasonPreviewQuery, useSeasons, type SeasonCarry, type SeasonDetail } from '../api/seasons'
import { formatBytes } from '../lib/format'
import { t } from '../lib/i18n'
import { seasonTitle } from '../lib/memories'
import { Toggle } from './forms'
import { Trans } from './Trans'
import { Alert, Button, Card, Field, Spinner } from './ui'

const usual: SeasonCarry = {
  plugins: true,
  settings: true,
  gamerules: true,
  whitelist: true,
  inventories: false,
  stats: false,
  pluginData: false,
}
const parts = ['name', 'carry', 'seed', 'check'] as const

/** Name the season, choose what stays, choose a seed, check and confirm. */
export function SeasonFlow({ inst, current, onClose }: { inst: Instance; current: SeasonDetail; onClose: () => void }) {
  const [step, setStep] = useState(0)
  const [name, setName] = useState(seasonTitle(current))
  const [carry, setCarry] = useState(usual)
  const [random, setRandom] = useState(true)
  const [seed, setSeed] = useState('')
  const [confirm, setConfirm] = useState('')
  const preview = useQuery(seasonPreviewQuery(inst.id, carry))
  const { start } = useSeasons(inst.id)
  const keep = preview.data?.keepPlugins
  const chosen = {
    ...carry,
    plugins: carry.plugins || !!keep,
    pluginData: carry.pluginData && (carry.plugins || !!keep),
  }
  const part = parts[step]!
  const last = step === parts.length - 1
  const tooBig = !!preview.data && preview.data.bytes > preview.data.freeBytes
  const missing = (part === 'name' && !name.trim()) || (part === 'seed' && !random && !seed.trim())
  const heading = useRef<HTMLHeadingElement>(null)
  useEffect(() => heading.current?.focus(), [step])

  const toggle = (key: keyof SeasonCarry, disabled = false) => (
    <Toggle
      label={t(`seasons:carry_${key}`)}
      hint={
        key === 'plugins' && keep
          ? t(`seasons:keepPlugins_${keep}`)
          : key === 'pluginData' && disabled
            ? t('seasons:dataNeedsPlugins')
            : t(`seasons:carryHint_${key}`)
      }
      checked={chosen[key]}
      disabled={disabled}
      onChange={(v) => setCarry({ ...carry, [key]: v })}
    />
  )

  return (
    <Card>
      <form
        className="flex max-w-xl flex-col gap-5"
        onSubmit={(e) => {
          e.preventDefault()
          if (missing) return
          if (!last) return setStep(step + 1)
          if (confirm.trim() !== inst.name || tooBig || !preview.data) return
          start.mutate(
            { name: name.trim(), seed: random ? '' : seed.trim(), carry: chosen, confirm: confirm.trim() },
            { onSuccess: onClose },
          )
        }}
      >
        <div>
          <p className="text-sm text-muted">{t('seasons:stepOf', { n: step + 1, of: parts.length })}</p>
          <h2 ref={heading} tabIndex={-1} className="text-xl outline-none">
            {t(`seasons:title_${part}`)}
          </h2>
        </div>

        {part === 'name' && (
          <Field
            label={t('seasons:name')}
            hint={t('seasons:nameHint')}
            value={name}
            maxLength={60}
            onChange={(e) => setName(e.target.value)}
          />
        )}

        {part === 'carry' && (
          <>
            <p className="text-sm text-muted">{t('seasons:everythingIsKept')}</p>
            {toggle('plugins', !!keep)}
            {toggle('settings')}
            {toggle('gamerules')}
            {toggle('whitelist')}
            {toggle('inventories')}
            {toggle('stats')}
            {toggle('pluginData', !chosen.plugins)}
          </>
        )}

        {part === 'seed' && (
          <>
            <p className="text-sm text-muted">{t('seasons:whatASeedIs')}</p>
            <Toggle
              label={t('seasons:randomSeed')}
              hint={t('seasons:randomSeedHint')}
              checked={random}
              onChange={setRandom}
            />
            {!random && (
              <Field
                label={t('seasons:seed')}
                hint={t('seasons:seedHint')}
                value={seed}
                maxLength={100}
                autoComplete="off"
                onChange={(e) => setSeed(e.target.value)}
              />
            )}
          </>
        )}

        {part === 'check' && (
          <>
            {preview.isPending && <Spinner label={t('seasons:lookingAtTheWorld')} />}
            {preview.error && <Alert tone="critical">{preview.error.message}</Alert>}
            {preview.data && (
              <div className="flex flex-col gap-3 text-sm">
                <p>{t('seasons:goesIntoTheArchive', { name: name.trim() })}</p>
                <ul className="divide-y divide-border rounded-lg border border-border">
                  {(preview.data.items ?? []).map((i) => (
                    <li key={i.path} className="flex flex-wrap justify-between gap-x-4 px-3 py-2">
                      <span className="min-w-0 break-all">
                        <code>{i.path}</code> <span className="text-muted">{t(`seasons:item_${i.kind}`)}</span>
                      </span>
                      <span className="tabular-nums">{formatBytes(i.bytes)}</span>
                    </li>
                  ))}
                </ul>
                <p className="text-muted">
                  {t('seasons:space', {
                    need: formatBytes(preview.data.bytes),
                    free: formatBytes(preview.data.freeBytes),
                  })}
                </p>
              </div>
            )}
            {tooBig && <Alert tone="critical">{t('seasons:notEnoughSpace')}</Alert>}
            {(inst.players?.online ?? 0) > 0 && (
              <Alert tone="warning">{t('seasons:peopleArePlaying', { count: inst.players!.online })}</Alert>
            )}
            <p className="text-sm">
              <Trans i18nKey="seasons:howItGoes" components={{ 1: <strong /> }} />
            </p>
            <Field
              label={t('seasons:typeTheName', { name: inst.name })}
              value={confirm}
              autoComplete="off"
              onChange={(e) => setConfirm(e.target.value)}
            />
            {start.error && <Alert tone="critical">{start.error.message}</Alert>}
          </>
        )}

        <div className="flex flex-wrap justify-between gap-2">
          <Button variant="secondary" onClick={() => (step ? setStep(step - 1) : onClose())}>
            {step ? t('seasons:back') : t('seasons:cancel')}
          </Button>
          <Button
            type="submit"
            variant={last ? 'danger' : 'primary'}
            loading={start.isPending}
            disabled={missing || (last && (confirm.trim() !== inst.name || tooBig || !preview.data))}
          >
            {last ? t('seasons:endAndStart') : t('seasons:next')}
          </Button>
        </div>
      </form>
    </Card>
  )
}
