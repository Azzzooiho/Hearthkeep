// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { useCallback, useState } from 'react'
import { updateQuery, updating, useUpdateOps, type UpdateInfo } from '../api/updates'
import { Dialog } from '../components/Dialog'
import { Toggle } from '../components/forms'
import { Markdown } from '../components/Markdown'
import { Alert, Button, Card, CardTitle, Spinner } from '../components/ui'

const updateGuideURL = 'https://github.com/Azzzooiho/hearthkeep#updating'

/** Admin page: the panel's version and updating it. */
export function AboutPage() {
  const { data, error } = useQuery(updateQuery)
  return (
    <div className="flex flex-col gap-5">
      <h1 className="text-2xl font-semibold tracking-tight">About</h1>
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
        Updated to {p.to}
        {p.finishedAt && ` on ${new Date(p.finishedAt).toLocaleString()}`}.
      </p>
    )
  }
  // Old trouble is no longer interesting once that version is installed.
  if (p.to === info.current) return null
  const back = p.phase === 'rolled-back'
  return (
    <Alert
      tone={back ? 'warning' : 'critical'}
      title={back ? `The update to ${p.to} was undone` : `The update to ${p.to} did not work`}
    >
      <p>{p.error}</p>
      {back && <p>You are back on the version you had before, and nothing was lost.</p>}
      {p.log && (
        <details className="mt-2">
          <summary className="cursor-pointer">Technical details</summary>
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
  const [confirm, setConfirm] = useState(false)
  const close = useCallback(() => setConfirm(false), [])
  return (
    <Card>
      <CardTitle>Hearthkeep {info.current}</CardTitle>
      <div className="flex flex-col gap-4">
        {info.available && info.latest ? (
          <>
            <p>
              Version <strong>{info.latest}</strong> is available{info.latestBeta && ' (test version)'}
              {info.publishedAt && `, published ${new Date(info.publishedAt).toLocaleDateString()}`}.
            </p>
            {info.notes && (
              <section aria-label="What's new" className="max-h-96 overflow-auto rounded-lg border border-border p-3">
                <Markdown text={info.notes} />
              </section>
            )}
            {!info.canInstall && (
              <Alert tone="warning" title="The panel cannot install it by itself">
                Reason: {info.reason}. You can still{' '}
                <a className="underline" href={updateGuideURL} target="_blank" rel="noreferrer">
                  update with the install command
                </a>
                .
              </Alert>
            )}
          </>
        ) : info.latest ? (
          <p>You have the newest version.</p>
        ) : (
          <p className="text-muted">Press the button to look for a newer version.</p>
        )}
        {info.error && <Alert tone="warning">The last check did not work: {info.error}.</Alert>}
        {check.error && <Alert tone="critical">{check.error.message}</Alert>}
        <div className="flex flex-wrap items-center gap-3">
          {info.available && info.latest && info.canInstall && (
            <Button onClick={() => setConfirm(true)}>Update now</Button>
          )}
          <Button variant="secondary" loading={check.isPending} onClick={() => check.mutate()}>
            Check for updates
          </Button>
          {info.checkedAt && (
            <span className="text-sm text-muted">Last checked {new Date(info.checkedAt).toLocaleString()}</span>
          )}
        </div>
      </div>
      <Dialog
        open={confirm}
        title={`Update to ${info.latest}?`}
        onClose={close}
        footer={
          <>
            <Button variant="ghost" onClick={close}>
              Not now
            </Button>
            <Button
              loading={install.isPending}
              onClick={() => info.latest && install.mutate(info.latest, { onSuccess: close })}
            >
              Update now
            </Button>
          </>
        }
      >
        <div className="flex flex-col gap-4">
          <p>
            The panel is away for about a minute. Your game servers keep running and players notice nothing. If the new
            version does not work, the panel goes back to {info.current} by itself.
          </p>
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
      <CardTitle>Update settings</CardTitle>
      <div className="flex flex-col gap-4">
        <Toggle
          label="Install updates automatically at 4 AM"
          hint={
            info.enabled
              ? 'Only when no server is in the middle of a backup or an installation.'
              : 'Does nothing now: update checks are turned off in config.yaml (updates.check).'
          }
          checked={info.auto}
          disabled={set.isPending}
          onChange={(auto) => save({ auto })}
        />
        <Toggle
          label="Offer test versions too"
          hint="New things earlier, but with more bugs. Leave this off if you are not sure."
          checked={info.beta}
          disabled={set.isPending}
          onChange={(beta) => save({ beta })}
        />
        {set.error && <Alert tone="critical">{set.error.message}</Alert>}
      </div>
    </Card>
  )
}
