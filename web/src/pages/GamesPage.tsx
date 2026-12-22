// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { useCallback, useState, type FormEvent, type ReactNode } from 'react'
import {
  communityQuery,
  useCommunity,
  type CommunityCheck,
  type CommunityTemplate,
  type FoundTemplate,
} from '../api/community'
import { DiffLines } from '../components/DiffLines'
import { ConfirmDialog, Dialog } from '../components/Dialog'
import { Toggle } from '../components/forms'
import { Alert, Button, Card, CardTitle, Field, Spinner } from '../components/ui'

const docsURL = 'https://github.com/Azzzooiho/hearthkeep/blob/main/docs/templates.md'

/** Admin page: game templates other people made. */
export function GamesPage() {
  const { data, error } = useQuery(communityQuery)
  const { check } = useCommunity()
  const [repo, setRepo] = useState('')
  const [review, setReview] = useState<{ check: CommunityCheck; path: string } | null>(null)
  const closeReview = useCallback(() => setReview(null), [])
  const look = (r: string) => {
    setRepo(r)
    check.mutate(r)
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    look(repo.trim())
  }
  const found = review?.check.templates?.find((t) => t.path === review.path)
  return (
    <div className="flex flex-col gap-5">
      <h1 className="text-2xl font-semibold tracking-tight">More games</h1>
      <p className="max-w-prose text-muted">
        A template teaches the panel how to run a game. Other people share theirs on GitHub, and you can add them here.
      </p>
      <Card>
        <CardTitle>Add games from GitHub</CardTitle>
        <div className="flex flex-col gap-4">
          <Alert tone="warning" title="Only add templates from people you trust">
            A template decides which programs run on your machine. Nothing is installed before you have seen what it
            does.
          </Alert>
          <form onSubmit={submit} className="flex flex-col gap-3 sm:flex-row sm:items-end">
            <div className="flex-1">
              <Field
                label="GitHub repository"
                placeholder="owner/name"
                autoCapitalize="none"
                autoComplete="off"
                spellCheck={false}
                value={repo}
                onChange={(e) => setRepo(e.target.value)}
              />
            </div>
            <Button type="submit" loading={check.isPending} disabled={!repo.trim()}>
              Show its games
            </Button>
          </form>
          {check.error && <Alert tone="critical">{check.error.message}</Alert>}
          {check.data && !check.isPending && (
            <Offer found={check.data} onReview={(path) => setReview({ check: check.data, path })} />
          )}
        </div>
      </Card>
      <Card>
        <CardTitle>Added games</CardTitle>
        {data ? (
          <Installed list={data} busy={check.isPending} onCheck={look} />
        ) : error ? (
          <Alert tone="critical">{error.message}</Alert>
        ) : (
          <Spinner />
        )}
      </Card>
      <p className="text-sm text-muted">
        Want to make one yourself?{' '}
        <a className="underline" href={docsURL} target="_blank" rel="noreferrer">
          This is how templates work
        </a>
        .
      </p>
      {review && found && (
        <ReviewDialog
          key={found.hash}
          check={review.check}
          found={found}
          onClose={closeReview}
          onDone={() => {
            closeReview()
            check.mutate(review.check.repo)
          }}
        />
      )}
    </div>
  )
}

const statusText = { new: '', installed: 'You have this one', update: 'Changed since you added it' }

function Offer({ found, onReview }: { found: CommunityCheck; onReview: (path: string) => void }) {
  return (
    <section aria-label={`Games in ${found.repo}`}>
      <p className="text-sm text-muted">
        {found.repo}, last changed {new Date(found.date).toLocaleDateString()}
      </p>
      <ul className="divide-y divide-border">
        {found.templates?.map((t) => (
          <li key={t.path} className="flex flex-wrap items-center justify-between gap-3 py-3">
            <div className="min-w-0 flex-1 basis-60">
              <p className="font-medium">{t.name || t.path}</p>
              {t.summary && <p className="text-sm text-muted">{t.summary}</p>}
              {t.problem ? (
                <p className="text-sm break-words text-danger">Cannot be added: {t.problem}</p>
              ) : (
                statusText[t.status] && <p className="text-sm">{statusText[t.status]}</p>
              )}
            </div>
            {!t.problem && t.status !== 'installed' && (
              <Button variant="secondary" aria-label={`Review ${t.name}`} onClick={() => onReview(t.path)}>
                {t.status === 'update' ? 'Review the changes' : 'Review'}
              </Button>
            )}
          </li>
        ))}
      </ul>
    </section>
  )
}

function Installed({
  list,
  busy,
  onCheck,
}: {
  list: CommunityTemplate[]
  busy: boolean
  onCheck: (repo: string) => void
}) {
  const { remove } = useCommunity()
  const [removing, setRemoving] = useState<CommunityTemplate | null>(null)
  const close = useCallback(() => setRemoving(null), [])
  if (list.length === 0) return <p className="text-muted">None yet.</p>
  return (
    <>
      <ul className="divide-y divide-border">
        {list.map((t) => (
          <li key={t.id} className="flex flex-wrap items-center justify-between gap-3 py-3">
            <div className="min-w-0 flex-1 basis-60">
              <p className="font-medium">{t.name}</p>
              <p className="text-sm break-words text-muted">
                From {t.repo}, added by {t.installedBy} on {new Date(t.installedAt).toLocaleDateString()}.{' '}
                {t.servers === 0
                  ? 'No server uses it.'
                  : `${t.servers} ${t.servers === 1 ? 'server uses' : 'servers use'} it.`}
              </p>
              {t.problem && <p className="text-sm text-danger">{t.problem}</p>}
            </div>
            <div className="flex gap-2">
              <Button
                variant="secondary"
                disabled={busy}
                aria-label={`Look for changes to ${t.name}`}
                onClick={() => onCheck(t.repo)}
              >
                Look for changes
              </Button>
              <Button
                variant="ghost"
                aria-label={`Remove ${t.name}`}
                disabled={t.servers > 0}
                onClick={() => {
                  remove.reset()
                  setRemoving(t)
                }}
              >
                Remove
              </Button>
            </div>
          </li>
        ))}
      </ul>
      <ConfirmDialog
        open={removing !== null}
        onClose={close}
        title={`Remove ${removing?.name}?`}
        confirmLabel="Remove"
        danger
        pending={remove.isPending}
        error={remove.error?.message}
        onConfirm={() => removing && remove.mutate(removing.id, { onSuccess: close })}
      >
        <p>You can no longer create servers for this game. You can add it again later.</p>
      </ConfirmDialog>
    </>
  )
}

function ReviewDialog({
  check,
  found: t,
  onClose,
  onDone,
}: {
  check: CommunityCheck
  found: FoundTemplate
  onClose: () => void
  onDone: () => void
}) {
  const { install } = useCommunity()
  const [trust, setTrust] = useState(false)
  const [host, setHost] = useState(false)
  const r = t.review
  if (!r) return null
  const update = t.status === 'update'
  return (
    <Dialog
      open
      onClose={onClose}
      title={update ? `Update ${t.name}?` : `Add ${t.name}?`}
      footer={
        <>
          <Button variant="secondary" onClick={onClose}>
            Cancel
          </Button>
          <Button
            disabled={!trust || (r.hostNetwork && !host)}
            loading={install.isPending}
            onClick={() =>
              install.mutate(
                { repo: check.repo, commit: check.commit, path: t.path, hash: t.hash, acceptHostNetwork: host },
                { onSuccess: onDone },
              )
            }
          >
            {update ? 'Update' : 'Add'}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-4 text-sm">
        {(r.warnings ?? []).map((w) => (
          <Alert key={w} tone="warning">
            {w}
          </Alert>
        ))}
        {update && (t.changes ?? []).length > 0 && (
          <section>
            <h3 className="font-medium">What changed</h3>
            <DiffLines lines={t.changes ?? []} />
          </section>
        )}
        <dl className="flex flex-col gap-3">
          <Fact name="Made by">{check.repo} on GitHub</Fact>
          <Fact name="Runs in (container image)">
            <code className="break-all">{r.image}</code>
          </Fact>
          <Fact name="Starts with">
            <code className="break-all whitespace-pre-wrap">{r.command}</code>
          </Fact>
          <Fact name="Network">
            {r.hostNetwork ? "Shares this machine's network" : 'Its own, separate from the machine'}
          </Fact>
          <List name="Ports" items={r.ports} />
          <List name="Downloads" items={r.downloads} />
          <List name="Writes these files" items={r.files} />
          <List name="Sets these variables" items={r.environment} />
        </dl>
        <details>
          <summary className="cursor-pointer">The whole template</summary>
          <pre className="mt-2 max-h-64 overflow-auto rounded bg-surface-2 p-2 text-xs">{t.content}</pre>
        </details>
        <Toggle label={`I trust ${check.repo}`} checked={trust} onChange={setTrust} />
        {r.hostNetwork && (
          <Toggle
            label="It may use this machine's network"
            hint="Only a few games need this. If you are not sure, do not add it."
            checked={host}
            onChange={setHost}
          />
        )}
        {install.error && <Alert tone="critical">{install.error.message}</Alert>}
      </div>
    </Dialog>
  )
}

function Fact({ name, children }: { name: string; children: ReactNode }) {
  return (
    <div>
      <dt className="text-muted">{name}</dt>
      <dd>{children}</dd>
    </div>
  )
}

function List({ name, items }: { name: string; items: string[] | null }) {
  if (!items?.length) return null
  return (
    <Fact name={name}>
      <ul>
        {items.map((x) => (
          <li key={x} className="break-words">
            {x}
          </li>
        ))}
      </ul>
    </Fact>
  )
}
