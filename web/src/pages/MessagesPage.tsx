// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { discordQuery, useDiscord, type Discord, type DiscordKinds } from '../api/messages'
import { ConfirmDialog } from '../components/Dialog'
import { Toggle } from '../components/forms'
import { Trans } from '../components/Trans'
import { Alert, Button, Card, CardTitle, Field, Spinner } from '../components/ui'
import { timeAgo } from '../lib/format'
import { t } from '../lib/i18n'

/** Admin page: messages to a Discord channel. */
export function MessagesPage() {
  const { data, error } = useQuery(discordQuery)
  const [changing, setChanging] = useState(false)
  return (
    <div className="flex flex-col gap-5">
      <div>
        <h1 className="text-2xl font-semibold tracking-tight">{t('messages:title')}</h1>
        <p className="mt-1 max-w-prose text-muted">{t('messages:intro')}</p>
      </div>
      {data ? (
        data.connected && !changing ? (
          <>
            <ConnectedCard v={data} onChange={() => setChanging(true)} />
            <KindsCard v={data} />
          </>
        ) : (
          <ConnectCard onDone={() => setChanging(false)} onCancel={changing ? () => setChanging(false) : undefined} />
        )
      ) : error ? (
        <Alert tone="critical">{error.message}</Alert>
      ) : (
        <Spinner />
      )}
    </div>
  )
}

function ConnectCard({ onDone, onCancel }: { onDone: () => void; onCancel?: () => void }) {
  const { connect } = useDiscord()
  const [link, setLink] = useState('')
  const b = { 1: <strong /> }
  return (
    <Card>
      <CardTitle>{t('messages:connect')}</CardTitle>
      <form
        className="flex flex-col gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          connect.mutate(link.trim(), { onSuccess: onDone })
        }}
      >
        <ol className="flex list-decimal flex-col gap-2 pl-5">
          <li>
            <Trans i18nKey="messages:step1" components={b} />
          </li>
          <li>
            <Trans i18nKey="messages:step2" components={b} />
          </li>
          <li>{t('messages:step3')}</li>
        </ol>
        <Alert>{t('messages:who')}</Alert>
        <Field
          label={t('messages:link')}
          hint={t('messages:linkHint')}
          type="password"
          autoComplete="off"
          spellCheck={false}
          value={link}
          onChange={(e) => setLink(e.target.value)}
          error={connect.error?.message}
        />
        <div className="flex flex-wrap gap-2">
          <Button type="submit" loading={connect.isPending} disabled={!link.trim()}>
            {t('messages:connectButton')}
          </Button>
          {onCancel && (
            <Button type="button" variant="secondary" onClick={onCancel}>
              {t('messages:cancel')}
            </Button>
          )}
        </div>
      </form>
    </Card>
  )
}

function ConnectedCard({ v, onChange }: { v: Discord; onChange: () => void }) {
  const { test, disconnect } = useDiscord()
  const [asking, setAsking] = useState(false)
  return (
    <Card>
      <div className="flex flex-col gap-4">
        <p role="status" className="flex items-center gap-2 font-medium">
          <span className="size-3 shrink-0 rounded-full bg-ok" aria-hidden />
          {t('messages:connected')}
        </p>
        {v.sentAt && <p className="text-sm text-muted">{t('messages:lastSent', { when: timeAgo(v.sentAt) })}</p>}
        {v.problem && (
          <Alert tone="warning" title={t('messages:problemTitle')}>
            {v.problem}
          </Alert>
        )}
        {test.isSuccess && !v.problem && <Alert>{t('messages:sent')}</Alert>}
        <div className="flex flex-wrap gap-2">
          <Button variant="secondary" loading={test.isPending} onClick={() => test.mutate()}>
            {t('messages:send')}
          </Button>
          <Button variant="ghost" onClick={onChange}>
            {t('messages:change')}
          </Button>
          <Button variant="ghost" onClick={() => setAsking(true)}>
            {t('messages:disconnect')}
          </Button>
        </div>
      </div>
      <ConfirmDialog
        open={asking}
        onClose={() => setAsking(false)}
        onConfirm={() => disconnect.mutate(undefined, { onSuccess: () => setAsking(false) })}
        title={t('messages:disconnectTitle')}
        confirmLabel={t('messages:disconnect')}
        danger
        pending={disconnect.isPending}
        error={disconnect.error?.message}
      >
        <p>{t('messages:disconnectText')}</p>
      </ConfirmDialog>
    </Card>
  )
}

function KindsCard({ v }: { v: Discord }) {
  const { save } = useDiscord()
  const now: DiscordKinds = { joinRequests: v.joinRequests, crashes: v.crashes, backups: v.backups }
  const set = (change: Partial<DiscordKinds>) => save.mutate({ ...now, ...change })
  return (
    <Card>
      <CardTitle>{t('messages:what')}</CardTitle>
      <div className="flex flex-col gap-4">
        <Toggle
          label={t('messages:joinRequests')}
          hint={t('messages:joinRequestsHint')}
          checked={now.joinRequests}
          disabled={save.isPending}
          onChange={(joinRequests) => set({ joinRequests })}
        />
        <Toggle
          label={t('messages:crashes')}
          hint={t('messages:crashesHint')}
          checked={now.crashes}
          disabled={save.isPending}
          onChange={(crashes) => set({ crashes })}
        />
        <Toggle
          label={t('messages:backups')}
          hint={t('messages:backupsHint')}
          checked={now.backups}
          disabled={save.isPending}
          onChange={(backups) => set({ backups })}
        />
        {save.error && <Alert tone="critical">{save.error.message}</Alert>}
      </div>
    </Card>
  )
}
