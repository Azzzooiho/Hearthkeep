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
import { Trans } from '../components/Trans'
import { t } from '../lib/i18n'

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
  const found = review?.check.templates?.find((item) => item.path === review.path)
  return (
    <div className="flex flex-col gap-5">
      <h1 className="text-2xl font-semibold tracking-tight">{t('games:moreGames')}</h1>
      <p className="max-w-prose text-muted">{t('games:aTemplateTeachesThePanel')}</p>
      <Card>
        <CardTitle>{t('games:addGamesFromGithub')}</CardTitle>
        <div className="flex flex-col gap-4">
          <Alert tone="warning" title={t('games:onlyAddTemplatesFromPeople')}>
            {t('games:aTemplateDecidesWhichPrograms')}
          </Alert>
          <form onSubmit={submit} className="flex flex-col gap-3 sm:flex-row sm:items-end">
            <div className="flex-1">
              <Field
                label={t('games:githubRepository')}
                placeholder={t('games:ownerName')}
                autoCapitalize="none"
                autoComplete="off"
                spellCheck={false}
                value={repo}
                onChange={(e) => setRepo(e.target.value)}
              />
            </div>
            <Button type="submit" loading={check.isPending} disabled={!repo.trim()}>
              {t('games:showItsGames')}
            </Button>
          </form>
          {check.error && <Alert tone="critical">{check.error.message}</Alert>}
          {check.data && !check.isPending && (
            <Offer found={check.data} onReview={(path) => setReview({ check: check.data, path })} />
          )}
        </div>
      </Card>
      <Card>
        <CardTitle>{t('games:addedGames')}</CardTitle>
        {data ? (
          <Installed list={data} busy={check.isPending} onCheck={look} />
        ) : error ? (
          <Alert tone="critical">{error.message}</Alert>
        ) : (
          <Spinner />
        )}
      </Card>
      <p className="text-sm text-muted">
        <Trans
          i18nKey="games:wantToMakeOneYourself"
          components={{ 1: <a className="underline" href={docsURL} target="_blank" rel="noreferrer" /> }}
        />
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

const statusText = { new: '', installed: t('games:youHaveThisOne'), update: t('games:changedSinceYouAddedIt') }

function Offer({ found, onReview }: { found: CommunityCheck; onReview: (path: string) => void }) {
  return (
    <section aria-label={t('games:gamesIn', { repo: found.repo })}>
      <p className="text-sm text-muted">
        {t('games:lastChanged', { repo: found.repo, value: new Date(found.date).toLocaleDateString() })}
      </p>
      <ul className="divide-y divide-border">
        {found.templates?.map((item) => (
          <li key={item.path} className="flex flex-wrap items-center justify-between gap-3 py-3">
            <div className="min-w-0 flex-1 basis-60">
              <p className="font-medium">{item.name || item.path}</p>
              {item.summary && <p className="text-sm text-muted">{item.summary}</p>}
              {item.problem ? (
                <p className="text-sm break-words text-danger">{t('games:cannotBeAdded', { problem: item.problem })}</p>
              ) : (
                statusText[item.status] && <p className="text-sm">{statusText[item.status]}</p>
              )}
            </div>
            {!item.problem && item.status !== 'installed' && (
              <Button
                variant="secondary"
                aria-label={t('games:review', { name: item.name })}
                onClick={() => onReview(item.path)}
              >
                {item.status === 'update' ? t('games:reviewTheChanges') : t('games:review2')}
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
  if (list.length === 0) return <p className="text-muted">{t('games:noneYet')}</p>
  return (
    <>
      <ul className="divide-y divide-border">
        {list.map((item) => (
          <li key={item.id} className="flex flex-wrap items-center justify-between gap-3 py-3">
            <div className="min-w-0 flex-1 basis-60">
              <p className="font-medium">{item.name}</p>
              <p className="text-sm break-words text-muted">
                {t('games:fromAddedByOn', {
                  repo: item.repo,
                  installedBy: item.installedBy,
                  value: new Date(item.installedAt).toLocaleDateString(),
                  value2:
                    item.servers === 0
                      ? t('games:noServerUsesIt')
                      : t('games:serversUseIt', { servers: item.servers, count: item.servers }),
                })}
              </p>
              {item.problem && <p className="text-sm text-danger">{item.problem}</p>}
            </div>
            <div className="flex gap-2">
              <Button
                variant="secondary"
                disabled={busy}
                aria-label={t('games:lookForChangesTo', { name: item.name })}
                onClick={() => onCheck(item.repo)}
              >
                {t('games:lookForChanges')}
              </Button>
              <Button
                variant="ghost"
                aria-label={t('games:remove2', { name: item.name })}
                disabled={item.servers > 0}
                onClick={() => {
                  remove.reset()
                  setRemoving(item)
                }}
              >
                {t('games:remove')}
              </Button>
            </div>
          </li>
        ))}
      </ul>
      <ConfirmDialog
        open={removing !== null}
        onClose={close}
        title={t('games:remove3', { name: removing?.name })}
        confirmLabel={t('games:remove')}
        danger
        pending={remove.isPending}
        error={remove.error?.message}
        onConfirm={() => removing && remove.mutate(removing.id, { onSuccess: close })}
      >
        <p>{t('games:youCanNoLongerCreate')}</p>
      </ConfirmDialog>
    </>
  )
}

function ReviewDialog({
  check,
  found: item,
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
  const r = item.review
  if (!r) return null
  const update = item.status === 'update'
  return (
    <Dialog
      open
      onClose={onClose}
      title={update ? t('games:update', { name: item.name }) : t('games:add', { name: item.name })}
      footer={
        <>
          <Button variant="secondary" onClick={onClose}>
            {t('games:cancel')}
          </Button>
          <Button
            disabled={!trust || (r.hostNetwork && !host)}
            loading={install.isPending}
            onClick={() =>
              install.mutate(
                { repo: check.repo, commit: check.commit, path: item.path, hash: item.hash, acceptHostNetwork: host },
                { onSuccess: onDone },
              )
            }
          >
            {update ? t('games:update2') : t('games:add2')}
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
        {update && (item.changes ?? []).length > 0 && (
          <section>
            <h3 className="font-medium">{t('games:whatChanged')}</h3>
            <DiffLines lines={item.changes ?? []} />
          </section>
        )}
        <dl className="flex flex-col gap-3">
          <Fact name={t('games:madeBy')}>{t('games:onGithub', { repo: check.repo })}</Fact>
          <Fact name={t('games:runsInContainerImage')}>
            <code className="break-all">{r.image}</code>
          </Fact>
          <Fact name={t('games:startsWith')}>
            <code className="break-all whitespace-pre-wrap">{r.command}</code>
          </Fact>
          <Fact name="Network">
            {r.hostNetwork ? t('games:sharesThisMachinesNetwork') : t('games:itsOwnSeparateFromThe')}
          </Fact>
          <List name="Ports" items={r.ports} />
          <List name="Downloads" items={r.downloads} />
          <List name={t('games:writesTheseFiles')} items={r.files} />
          <List name={t('games:setsTheseVariables')} items={r.environment} />
        </dl>
        <details>
          <summary className="cursor-pointer">{t('games:theWholeTemplate')}</summary>
          <pre className="mt-2 max-h-64 overflow-auto rounded bg-surface-2 p-2 text-xs">{item.content}</pre>
        </details>
        <Toggle label={t('games:iTrust', { repo: check.repo })} checked={trust} onChange={setTrust} />
        {r.hostNetwork && (
          <Toggle
            label={t('games:itMayUseThisMachines')}
            hint={t('games:onlyAFewGamesNeed')}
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
