// SPDX-License-Identifier: AGPL-3.0-or-later
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { useRouteContext } from '@tanstack/react-router'
import clsx from 'clsx'
import { useState, type FormEvent } from 'react'
import { auditQuery } from '../api/audit'
import { securityQuery, useSetSecurity } from '../api/twoFactor'
import { SelectField } from '../components/forms'
import { Alert, Button, Card, CardTitle, Field, Spinner } from '../components/ui'
import { auditGroups, describeAction, isNotable } from '../lib/audit'
import { t } from '../lib/i18n'

const policies = [
  { value: 'off', label: t('security:optionalEachPersonDecides') },
  { value: 'admins', label: t('security:requiredForAdministrators') },
  { value: 'everyone', label: t('security:requiredForEveryone') },
]

/** Admin page: two-step login policy and the audit log. */
export function SecurityPage() {
  return (
    <div className="flex flex-col gap-5">
      <h1 className="text-2xl font-semibold tracking-tight">{t('security:security')}</h1>
      <PolicyCard />
      <AuditCard />
    </div>
  )
}

function PolicyCard() {
  const { session } = useRouteContext({ from: '/app' })
  const { data, isPending, error } = useQuery(securityQuery)
  const set = useSetSecurity()
  return (
    <Card>
      <CardTitle>{t('security:twoStepLogin')}</CardTitle>
      {isPending ? (
        <Spinner label={t('security:loading')} />
      ) : error ? (
        <Alert tone="critical">{error.message}</Alert>
      ) : (
        <div className="flex max-w-md flex-col gap-3">
          <SelectField
            label={t('security:whoMustUseIt')}
            value={data.requireTwoFactor}
            disabled={set.isPending}
            onChange={(e) => set.mutate(e.target.value as 'off' | 'admins' | 'everyone')}
            options={policies}
            hint={t('security:peopleItIsRequiredFor')}
          />
          {!session.user.twoFactor && <p className="text-sm text-muted">{t('security:turnItOnForYour')}</p>}
          {set.error && <Alert tone="critical">{set.error.message}</Alert>}
        </div>
      )}
    </Card>
  )
}

function AuditCard() {
  const [typed, setTyped] = useState('')
  const [filter, setFilter] = useState({ username: '', action: '' })
  const log = useInfiniteQuery(auditQuery(filter))
  const entries = log.data?.pages.flatMap((p) => p.entries) ?? []
  const submit = (e: FormEvent) => {
    e.preventDefault()
    setFilter((f) => ({ ...f, username: typed.trim() }))
  }
  return (
    <Card>
      <CardTitle>{t('security:activityLog')}</CardTitle>
      <p className="mb-3 text-sm text-muted">{t('security:whoDidWhatOnThe')}</p>
      <form onSubmit={submit} className="mb-3 flex flex-col gap-3 sm:flex-row sm:items-end">
        <div className="sm:w-64">
          <SelectField
            label={t('security:show')}
            value={filter.action}
            onChange={(e) => setFilter((f) => ({ ...f, action: e.target.value }))}
            options={auditGroups}
          />
        </div>
        <div className="flex-1">
          <Field
            label={t('security:username')}
            value={typed}
            onChange={(e) => setTyped(e.target.value)}
            autoCapitalize="none"
          />
        </div>
        <Button type="submit" variant="secondary">
          {t('security:filter')}
        </Button>
      </form>
      {log.isPending ? (
        <Spinner label={t('security:loadingTheLog')} />
      ) : log.error ? (
        <Alert tone="critical">{log.error.message}</Alert>
      ) : entries.length === 0 ? (
        <p className="text-sm text-muted">{t('security:nothingFound')}</p>
      ) : (
        <ul className="divide-y divide-border rounded-lg border border-border">
          {entries.map((e) => (
            <li key={e.id} className={clsx('flex flex-col gap-0.5 px-3 py-2', isNotable(e.action) && 'bg-danger/10')}>
              <div className="flex flex-wrap items-baseline justify-between gap-x-3">
                <span className="font-medium">
                  {e.username || t('security:panel')} · {describeAction(e.action)}
                </span>
                <time className="text-sm text-muted" dateTime={e.time}>
                  {new Date(e.time).toLocaleString()}
                </time>
              </div>
              <p className="text-sm break-all text-muted">
                <code>{e.action}</code>
                {e.target && ` · ${e.target}`}
                {e.ip && ' ' + t('security:from', { ip: e.ip })}
                {Object.keys(e.details).length > 0 && ` · ${JSON.stringify(e.details)}`}
              </p>
            </li>
          ))}
        </ul>
      )}
      {log.hasNextPage && (
        <div className="mt-3">
          <Button variant="secondary" loading={log.isFetchingNextPage} onClick={() => void log.fetchNextPage()}>
            {t('security:showOlder')}
          </Button>
        </div>
      )}
    </Card>
  )
}
