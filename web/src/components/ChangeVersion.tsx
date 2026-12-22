// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Check, CircleHelp, Download, PowerOff } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import {
  type Instance,
  type ModCheck,
  type Template,
  useChangeVersion,
  type VersionCheck,
  versionCheckQuery,
} from '../api/instances'
import { summarize, versionName } from '../lib/versions'
import { Dialog } from './Dialog'
import { Alert, Button, Spinner } from './ui'
import { VersionFields } from './VersionPicker'
import { Trans } from './Trans'
import { t } from '../lib/i18n'

type Target = { flavor?: string; version: string }

/**
 * Changes an installed server's version: pick one, see what it does to the
 * plugins and worlds, then confirm. Without `pick` it starts at the check,
 * for the version the settings ask for.
 */
export function ChangeVersionDialog({
  inst,
  template,
  pick,
  onClose,
}: {
  inst: Instance
  template: Template
  pick?: Target
  onClose: () => void
}) {
  const [target, setTarget] = useState<Target | undefined>(pick)
  const [step, setStep] = useState<'pick' | 'check'>(pick ? 'pick' : 'check')
  if (step === 'pick' && target) {
    return (
      <Dialog
        open
        onClose={onClose}
        title={t('changeVersion:changeVersion')}
        footer={
          <>
            <Button variant="secondary" onClick={onClose}>
              {t('changeVersion:cancel')}
            </Button>
            <Button onClick={() => setStep('check')}>{t('changeVersion:nextCheckIt')}</Button>
          </>
        }
      >
        <VersionFields
          template={template}
          flavor={target.flavor ?? ''}
          version={target.version}
          // Another server type may not have the chosen version.
          onFlavor={(flavor) => setTarget({ flavor, version: 'latest' })}
          onVersion={(version) => setTarget((item) => ({ ...item, version }))}
        />
      </Dialog>
    )
  }
  return <CheckStep inst={inst} target={target} onClose={onClose} onBack={pick ? () => setStep('pick') : undefined} />
}

function CheckStep({
  inst,
  target,
  onClose,
  onBack,
}: {
  inst: Instance
  target?: Target
  onClose: () => void
  onBack?: () => void
}) {
  const check = useQuery(versionCheckQuery(inst.id, target))
  const change = useChangeVersion(inst.id)
  const [accepted, setAccepted] = useState(false)
  const c = check.data
  const live = inst.state === 'running' || inst.state === 'starting' || inst.state === 'stopping'
  const s = c && summarize(c)
  const stay = !!s && s.missing.length > 0

  const go = () =>
    c &&
    change.mutate(
      { check: c, acceptDowngrade: accepted },
      {
        onSuccess: onClose,
        // Most refusals mean the summary is out of date.
        onError: () => void check.refetch(),
      },
    )
  const label = !c
    ? t('changeVersion:changeVersion')
    : !c.changes
      ? t('changeVersion:update')
      : stay || c.downgrade
        ? t('changeVersion:changeAnyway')
        : s && s.updates.length > 0
          ? t('changeVersion:updateMinecraftAndAllTogether', { value: c.modsLabel?.toLowerCase() })
          : t('changeVersion:changeTo', { to: versionName(c.to) })

  return (
    <Dialog
      open
      onClose={onClose}
      title={!c || c.changes ? t('changeVersion:changeVersion') : t('changeVersion:updateTheServer')}
      footer={
        <>
          {onBack && (
            <Button variant="ghost" onClick={onBack} className="mr-auto">
              {t('changeVersion:back')}
            </Button>
          )}
          <Button variant={stay ? 'primary' : 'secondary'} onClick={onClose}>
            {stay && c ? t('changeVersion:stayOn', { version: c.from.version }) : t('changeVersion:cancel')}
          </Button>
          <Button
            variant={c?.downgrade ? 'danger' : stay ? 'secondary' : 'primary'}
            onClick={go}
            loading={change.isPending}
            disabled={!c || check.isFetching || live || (c.downgrade && !accepted)}
          >
            {label}
          </Button>
        </>
      }
    >
      {check.isPending && <Spinner label={t('changeVersion:checkingYourServer')} />}
      {check.error && <Alert tone="critical">{check.error.message}</Alert>}
      <div className="flex flex-col gap-3 text-sm">
        {c && s && <Summary c={c} />}
        {c?.downgrade && (
          <Alert
            tone="critical"
            title={t('changeVersion:isOlderThan', { version: c.to.version, version2: c.from.version })}
          >
            <p>{t('changeVersion:worldsUsuallyCannotGoBack')}</p>
            <label className="mt-2 flex min-h-11 items-center gap-3 font-medium">
              <input
                type="checkbox"
                checked={accepted}
                onChange={(e) => setAccepted(e.target.checked)}
                className="size-5 accent-[var(--hk-accent)]"
              />
              {t('changeVersion:iUnderstandThatMyWorld')}
            </label>
          </Alert>
        )}
        {c && live && <Alert tone="warning">{t('changeVersion:stopTheServerFirstThen')}</Alert>}
        {change.error && <Alert tone="critical">{change.error.message}</Alert>}
        {c && !live && <p className="text-muted">{t('changeVersion:aBackupIsMadeFirst')}</p>}
      </div>
    </Dialog>
  )
}

function Summary({ c }: { c: VersionCheck }) {
  const s = summarize(c)
  const word = (c.modsLabel ?? 'mods').toLowerCase()
  const one = word.replace(/s$/, '')
  const yet = c.downgrade ? '' : ' yet'
  const count = (n: number) => `${n} ${n === 1 ? one : word}`
  if (!c.changes)
    return (
      <>
        <p>
          <Trans
            i18nKey="changeVersion:theServerStaysOnAnd"
            values={{ to: versionName(c.to), value: c.to.build && c.to.build !== c.from.build && ` (${c.to.build})` }}
            components={{ 1: <b /> }}
          />
        </p>
        <Notes c={c} />
      </>
    )
  return (
    <>
      <p>
        <Trans
          i18nKey="changeVersion:fromTo"
          values={{ from: versionName(c.from), to: versionName(c.to) }}
          components={{ 1: <b />, 2: <b /> }}
        />
        {c.java && <span className="text-muted">{t('changeVersion:javaPickedAutomatically', { java: c.java })}</span>}
      </p>
      {s.unused.length > 0 && (
        <Alert tone="warning">
          {t('changeVersion:doesNotLoadYourThe', { flavorName: c.to.flavorName, number: count(s.unused.length) })}
        </Alert>
      )}
      {s.total > 0 && s.unused.length === 0 && (
        <p className="text-base font-medium">
          {t('changeVersion:ofWorkWithAsThey', { works: s.works, total: count(s.total), version: c.to.version })}
        </p>
      )}
      <ModGroup
        icon={<Download className="size-4 text-ok" />}
        title={t('changeVersion:needAnotherVersionWhichIs', { number: s.updates.length, count: s.updates.length })}
        mods={s.updates}
        text={(m) => `${m.current} → ${m.latest}`}
      />
      <ModGroup
        icon={<Check className="size-4 text-ok" />}
        title={t('changeVersion:addedBecauseAnUpdateNeeds', { number: s.added.length, count: s.added.length })}
        mods={s.added}
        text={(m) => m.reason}
      />
      <ModGroup
        icon={<PowerOff className="size-4 text-danger" />}
        title={
          s.missing.length === 1
            ? t('changeVersion:hasNoVersionForStay', {
                name: s.missing[0]?.name,
                version: c.to.version,
                yet,
                version2: c.from.version,
              })
            : t('changeVersion:doNotWorkWithStay', {
                number: s.missing.length,
                word,
                version: c.to.version,
                yet,
                version2: c.from.version,
              })
        }
        mods={s.missing}
        text={(m) => m.reason}
        after={t('changeVersion:turnedOffIfYouChange')}
      />
      <ModGroup
        icon={<CircleHelp className="size-4 text-warn" />}
        title={t('changeVersion:couldNotBeCheckedAnd', { number: s.unknown.length, count: s.unknown.length })}
        mods={s.unknown}
        text={(m) => m.reason}
      />
      <Notes c={c} />
    </>
  )
}

function Notes({ c }: { c: VersionCheck }) {
  return c.notes.map((n) => (
    <Alert key={n} tone="warning">
      {n}
    </Alert>
  ))
}

function ModGroup({
  icon,
  title,
  mods,
  text,
  after,
}: {
  icon: ReactNode
  title: string
  mods: ModCheck[]
  text: (m: ModCheck) => string | undefined
  after?: string
}) {
  if (mods.length === 0) return null
  return (
    <div className="rounded-lg border border-border p-3">
      <p className="flex items-start gap-2 font-medium">
        <span className="mt-0.5 shrink-0" aria-hidden>
          {icon}
        </span>
        {title}
      </p>
      <ul className="mt-2 flex flex-col gap-1.5">
        {mods.map((m) => (
          <li key={m.file ?? m.name} className="min-w-0 break-words">
            {m.name}
            {!m.enabled && <span className="text-muted">{t('changeVersion:turnedOff')}</span>}
            {text(m) && <span className="block text-muted">{text(m)}</span>}
          </li>
        ))}
      </ul>
      {after && <p className="mt-2 text-muted">{after}</p>}
    </div>
  )
}
