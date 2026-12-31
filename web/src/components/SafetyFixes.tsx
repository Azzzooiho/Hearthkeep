// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { instanceQuery } from '../api/instances'
import { peopleQuery } from '../api/people'
import { gateQuery, useGate, useSafety, type Gate, type SafetyFix } from '../api/safety'
import { statusQuery } from '../api/hooks'
import { t } from '../lib/i18n'
import { CopyLine } from './CopyLine'
import { ConfirmDialog } from './Dialog'
import { Alert, Button, Spinner } from './ui'

/** Shows what a fix changes before it is done. */
export function FixDialog({ fix, name, onClose }: { fix: SafetyFix; name: string; onClose: () => void }) {
  const { fix: run } = useSafety()
  const whitelist = fix.kind === 'whitelist'
  const [people, setPeople] = useState<string[] | null>(null)
  const kind = fix.target === 'site' ? 'forwardSite' : fix.kind
  return (
    <ConfirmDialog
      open
      onClose={onClose}
      onConfirm={() => run.mutate({ ...fix, ...(people?.length ? { people } : {}) }, { onSuccess: onClose })}
      title={t(`safety:fix_${fix.kind}`)}
      confirmLabel={t(`safety:fix_${fix.kind}`)}
      pending={run.isPending}
      disabled={whitelist && !people}
      error={run.error?.message}
    >
      <p>{t(`safety:preview_${kind}`, { name })}</p>
      {whitelist && <WhoGetsIn id={fix.target ?? ''} chosen={people} onChange={setPeople} />}
      <p className="text-muted">{t('safety:undoLater')}</p>
    </ConfirmDialog>
  )
}

/** Who is on the whitelist, and who played without being on it. */
function WhoGetsIn({
  id,
  chosen,
  onChange,
}: {
  id: string
  chosen: string[] | null
  onChange: (v: string[] | null) => void
}) {
  const { data, error } = useQuery({ ...peopleQuery(id), refetchInterval: false })
  const { data: inst } = useQuery(instanceQuery(id))
  const on = (data?.players ?? []).filter((p) => p.allowed).map((p) => p.name)
  const missing = (data?.players ?? []).filter((p) => !p.allowed && !p.banned).map((p) => p.name)
  const loaded = !!data
  // Everyone who played before may come back, unless they are taken off.
  useEffect(() => {
    if (loaded && chosen === null) onChange(missing)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [loaded])
  if (error) return <Alert tone="critical">{error.message}</Alert>
  if (!data || !chosen) return <Spinner />
  return (
    <>
      <p>
        {on.length ? t('safety:whitelistOn', { count: on.length, names: on.join(', ') }) : t('safety:whitelistEmpty')}
      </p>
      {missing.length > 0 && (
        <fieldset>
          <legend>{t('safety:whitelistAdd')}</legend>
          <div className="mt-1 grid max-h-56 grid-cols-1 overflow-y-auto sm:grid-cols-2">
            {missing.map((n) => (
              <label key={n} className="flex min-h-11 items-center gap-3">
                <input
                  type="checkbox"
                  className="size-5 shrink-0 accent-accent"
                  checked={chosen.includes(n)}
                  onChange={(e) => onChange(e.target.checked ? [...chosen, n] : chosen.filter((x) => x !== n))}
                />
                <span className="min-w-0 truncate">{n}</span>
              </label>
            ))}
          </div>
        </fieldset>
      )}
      {!on.length && !chosen.length && <Alert tone="warning">{t('safety:whitelistNobody')}</Alert>}
      {inst?.state === 'running' && <p>{t('safety:whitelistRestart')}</p>}
    </>
  )
}

/** Explains the minute, then closes the panel to strangers. */
export function LockDialog({ onClose }: { onClose: () => void }) {
  const { close } = useGate()
  return (
    <ConfirmDialog
      open
      onClose={onClose}
      onConfirm={() =>
        close.mutate(undefined, {
          onSuccess: onClose,
        })
      }
      title={t('safety:lockTitle')}
      confirmLabel={t('safety:lockTry')}
      pending={close.isPending}
      error={close.error?.message}
    >
      <p>{t('safety:lockWhat')}</p>
      <p>{t('safety:lockWho')}</p>
      <p>{t('safety:lockSafe')}</p>
    </ConfirmDialog>
  )
}

/** While the panel is closed on trial: how long, and whether to keep it. */
export function TrialNotice({ gate }: { gate?: Gate }) {
  const container = useQuery(statusQuery).data?.container
  const { confirm, open } = useGate()
  const { dataUpdatedAt } = useQuery(gateQuery)
  const [now, setNow] = useState(Date.now)
  const [last, setLast] = useState<'' | 'trial' | 'kept'>('')
  const trial = !!gate?.trialUntil
  // Counted from the server's answer: this device's clock may be wrong.
  const left = trial ? Math.max(0, Math.ceil((gate.trialSeconds ?? 0) - (now - dataUpdatedAt) / 1000)) : 0
  useEffect(() => {
    if (!trial) return
    const id = setInterval(() => {
      setNow(Date.now())
      setLast('trial')
    }, 500)
    return () => clearInterval(id)
  }, [trial])
  if (trial)
    return (
      // Always in sight: whoever misses it has to start again.
      <div className="sticky top-18 z-20 rounded-lg bg-bg shadow-lg lg:top-4">
        <Alert tone="warning" title={t('safety:trialTitle')}>
          <div className="flex flex-col gap-3">
            <p>{t('safety:trialText')}</p>
            <div className="flex flex-wrap items-center gap-2">
              <Button
                loading={confirm.isPending}
                onClick={() => confirm.mutate(undefined, { onSuccess: () => setLast('kept') })}
              >
                {t('safety:trialKeep')}
              </Button>
              <Button
                variant="secondary"
                loading={open.isPending}
                onClick={() => open.mutate(undefined, { onSuccess: () => setLast('') })}
              >
                {t('safety:trialOpen')}
              </Button>
              <span className="tabular-nums" aria-live="off">
                {t('safety:trialLeft', { count: left })}
              </span>
            </div>
            {(confirm.error ?? open.error) && <p className="text-danger">{(confirm.error ?? open.error)?.message}</p>}
          </div>
        </Alert>
      </div>
    )
  if (last === 'kept' && gate?.panelLocal)
    return (
      <Alert>
        <div className="flex flex-col gap-2">
          <p>{t('safety:kept')}</p>
          <CopyLine
            text={
              container
                ? 'docker compose exec hearthkeep hearthkeep open-panel && docker compose restart'
                : 'sudo hearthkeep open-panel'
            }
            label={t('safety:copyCommand')}
          />
        </div>
      </Alert>
    )
  if (last === 'trial' && gate && !gate.panelLocal) return <Alert>{t('safety:trialOver')}</Alert>
  return null
}
