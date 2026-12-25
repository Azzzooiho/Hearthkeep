// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { useCallback, useState } from 'react'
import { statusQuery } from '../api/hooks'
import { updateQuery, updating, useUpdateOps, type UpdateInfo } from '../api/updates'
import { CopyLine } from '../components/CopyLine'
import { Dialog } from '../components/Dialog'
import { Toggle } from '../components/forms'
import { Markdown } from '../components/Markdown'
import { Alert, Button, Card, CardTitle, Spinner } from '../components/ui'
import { Trans } from '../components/Trans'
import { t } from '../lib/i18n'

const updateGuideURL = 'https://github.com/Azzzooiho/hearthkeep#updating'

/** Admin page: the panel's version and updating it. */
export function AboutPage() {
  const { data, error } = useQuery(updateQuery)
  return (
    <div className="flex flex-col gap-5">
      <h1 className="text-2xl font-semibold tracking-tight">{t('about:about')}</h1>
      {data ? (
        <>
          <LastUpdate info={data} />
          <VersionCard info={data} />
          <PreferencesCard info={data} />
        </>
      ) : error ? (
        <Alert tone="critical">{error.message}</Alert>
      ) : (
        <Spinner />
      )}
    </div>
  )
}

function LastUpdate({ info }: { info: UpdateInfo }) {
  const p = info.progress
  if (!p || updating(info)) return null
  if (p.phase === 'done') {
    if (p.to !== info.current) return null
    return (
      <p role="status" className="text-sm text-ok">
        {t('about:updatedTo', {
          to: p.to,
          finishedAt: p.finishedAt && ' ' + t('about:on', { value: new Date(p.finishedAt).toLocaleString() }),
        })}
      </p>
    )
  }
  // Old trouble is no longer interesting once that version is installed.
  if (p.to === info.current) return null
  const back = p.phase === 'rolled-back'
  return (
    <Alert
      tone={back ? 'warning' : 'critical'}
      title={back ? t('about:theUpdateToWasUndone', { to: p.to }) : t('about:theUpdateToDidNot', { to: p.to })}
    >
      <p>{p.error}</p>
      {back && <p>{t('about:youAreBackOnThe')}</p>}
      {p.log && (
        <details className="mt-2">
          <summary className="cursor-pointer">{t('about:technicalDetails')}</summary>
          <pre className="mt-2 max-h-64 overflow-auto rounded bg-surface-2 p-2 text-xs whitespace-pre-wrap">
            {p.log}
          </pre>
        </details>
      )}
    </Alert>
  )
}

function VersionCard({ info }: { info: UpdateInfo }) {
  const { check, install } = useUpdateOps()
  const container = useQuery(statusQuery).data?.container
  const [confirm, setConfirm] = useState(false)
  const close = useCallback(() => setConfirm(false), [])
  return (
    <Card>
      <CardTitle>{t('about:hearthkeep', { current: info.current })}</CardTitle>
      <div className="flex flex-col gap-4">
        {info.available && info.latest ? (
          <>
            <p>
              <Trans
                i18nKey="about:versionIsAvailable"
                values={{
                  latest: info.latest,
                  latestBeta: info.latestBeta && ' ' + t('about:testVersion'),
                  publishedAt:
                    info.publishedAt &&
                    t('about:published', { value: new Date(info.publishedAt).toLocaleDateString() }),
                }}
                components={{ 1: <strong /> }}
              />
            </p>
            {info.notes && (
              <section
                aria-label={t('about:whatsNew')}
                className="max-h-96 overflow-auto rounded-lg border border-border p-3"
              >
                <Markdown text={info.notes} />
              </section>
            )}
            {!info.canInstall && (
              <Alert tone="warning" title={t('about:thePanelCannotInstallIt')}>
                {container ? (
                  <div className="flex flex-col gap-3">
                    <p>{t('about:dockerReason', { reason: info.reason })}</p>
                    <CopyLine text={t('about:dockerCommand')} />
                  </div>
                ) : (
                  <Trans
                    i18nKey="about:reasonYouCanStillUpdate"
                    values={{ reason: info.reason }}
                    components={{
                      1: <a className="underline" href={updateGuideURL} target="_blank" rel="noreferrer" />,
                    }}
                  />
                )}
              </Alert>
            )}
          </>
        ) : info.latest ? (
          <p>{t('about:youHaveTheNewestVersion')}</p>
        ) : (
          <p className="text-muted">{t('about:pressTheButtonToLook')}</p>
        )}
        {info.error && <Alert tone="warning">{t('about:theLastCheckDidNot', { error: info.error })}</Alert>}
        {check.error && <Alert tone="critical">{check.error.message}</Alert>}
        <div className="flex flex-wrap items-center gap-3">
          {info.available && info.latest && info.canInstall && (
            <Button onClick={() => setConfirm(true)}>{t('about:updateNow')}</Button>
          )}
          <Button variant="secondary" loading={check.isPending} onClick={() => check.mutate()}>
            {t('about:checkForUpdates')}
          </Button>
          {info.checkedAt && (
            <span className="text-sm text-muted">
              {t('about:lastChecked', { value: new Date(info.checkedAt).toLocaleString() })}
            </span>
          )}
        </div>
      </div>
      <Dialog
        open={confirm}
        title={t('about:updateTo', { latest: info.latest })}
        onClose={close}
        footer={
          <>
            <Button variant="ghost" onClick={close}>
              {t('about:notNow')}
            </Button>
            <Button
              loading={install.isPending}
              onClick={() => info.latest && install.mutate(info.latest, { onSuccess: close })}
            >
              {t('about:updateNow')}
            </Button>
          </>
        }
      >
        <div className="flex flex-col gap-4">
          <p>{t('about:thePanelIsAwayFor', { current: info.current })}</p>
          {install.error && <Alert tone="critical">{install.error.message}</Alert>}
        </div>
      </Dialog>
    </Card>
  )
}

function PreferencesCard({ info }: { info: UpdateInfo }) {
  const { setPreferences: set } = useUpdateOps()
  const save = (p: Partial<{ beta: boolean; auto: boolean }>) => set.mutate({ beta: info.beta, auto: info.auto, ...p })
  return (
    <Card>
      <CardTitle>{t('about:updateSettings')}</CardTitle>
      <div className="flex flex-col gap-4">
        <Toggle
          label={t('about:installUpdatesAutomaticallyAt4')}
          hint={info.enabled ? t('about:onlyWhenNoServerIs') : t('about:doesNothingNowUpdateChecks')}
          checked={info.auto}
          disabled={set.isPending}
          onChange={(auto) => save({ auto })}
        />
        <Toggle
          label={t('about:offerTestVersionsToo')}
          hint={t('about:newThingsEarlierButWith')}
          checked={info.beta}
          disabled={set.isPending}
          onChange={(beta) => save({ beta })}
        />
        {set.error && <Alert tone="critical">{set.error.message}</Alert>}
      </div>
    </Card>
  )
}
