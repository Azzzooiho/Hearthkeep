// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { KeyRound, Plus, Trash2 } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import {
  type SteamAccount,
  steamAccountsQuery,
  useCreateSteamAccount,
  useDeleteSteamAccount,
  useSetSteamPassword,
} from '../api/steam'
import { ConfirmDialog, Dialog } from '../components/Dialog'
import { Alert, Button, Card, Field, Spinner } from '../components/ui'
import { t } from '../lib/i18n'

export function SteamAccountsPage() {
  const { data, isPending, error } = useQuery(steamAccountsQuery)
  const [adding, setAdding] = useState(false)
  const [changing, setChanging] = useState<SteamAccount | null>(null)
  const [removing, setRemoving] = useState<SteamAccount | null>(null)
  const del = useDeleteSteamAccount()
  return (
    <div className="flex flex-col gap-5">
      <header className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-2xl font-semibold tracking-tight">{t('steamAccounts:steamAccounts')}</h1>
        <Button onClick={() => setAdding(true)} icon={<Plus className="size-4" />}>
          {t('steamAccounts:addAccount')}
        </Button>
      </header>
      <Alert tone="info">{t('steamAccounts:someGameServersAssettoCorsa')}</Alert>
      {isPending && <Spinner label={t('steamAccounts:loadingSteamAccounts')} />}
      {error && <Alert tone="critical">{error.message}</Alert>}
      {data && data.length === 0 && <p className="text-muted">{t('steamAccounts:noSteamAccountIsSaved')}</p>}
      {data && data.length > 0 && (
        <ul className="flex flex-col gap-3">
          {data.map((a) => (
            <li key={a.id}>
              <Card className="flex flex-wrap items-center justify-between gap-3">
                <div className="min-w-0">
                  <p className="truncate font-medium">{a.username}</p>
                  <p className="text-sm text-muted">
                    {a.lastUsedAt
                      ? t('steamAccounts:lastUsed', { value: new Date(a.lastUsedAt).toLocaleString() })
                      : t('steamAccounts:notUsedYet')}
                  </p>
                </div>
                <div className="flex gap-2">
                  <Button variant="secondary" onClick={() => setChanging(a)} icon={<KeyRound className="size-4" />}>
                    {t('steamAccounts:changePassword')}
                  </Button>
                  <Button
                    variant="ghost"
                    onClick={() => setRemoving(a)}
                    icon={<Trash2 className="size-4" />}
                    aria-label={t('steamAccounts:remove', { username: a.username })}
                  />
                </div>
              </Card>
            </li>
          ))}
        </ul>
      )}
      {adding && <AddDialog onClose={() => setAdding(false)} />}
      {changing && <PasswordDialog account={changing} onClose={() => setChanging(null)} />}
      <ConfirmDialog
        open={!!removing}
        onClose={() => setRemoving(null)}
        onConfirm={() => removing && del.mutate(removing.id, { onSuccess: () => setRemoving(null) })}
        title={t('steamAccounts:remove2', { username: removing?.username ?? '' })}
        confirmLabel={t('steamAccounts:remove3')}
        danger
        pending={del.isPending}
        error={del.error?.message}
      >
        {t('steamAccounts:serversSetToThisAccount')}
      </ConfirmDialog>
    </div>
  )
}

function AddDialog({ onClose }: { onClose: () => void }) {
  const create = useCreateSteamAccount()
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const submit = (e: FormEvent) => {
    e.preventDefault()
    create.mutate({ username: username.trim(), password }, { onSuccess: onClose })
  }
  return (
    <Dialog
      open
      onClose={onClose}
      title={t('steamAccounts:addASteamAccount')}
      footer={
        <>
          <Button variant="secondary" onClick={onClose}>
            {t('steamAccounts:cancel')}
          </Button>
          <Button type="submit" form="steam-add" loading={create.isPending} disabled={!username.trim() || !password}>
            {t('steamAccounts:save')}
          </Button>
        </>
      }
    >
      <form id="steam-add" onSubmit={submit} className="flex flex-col gap-4">
        <Field
          label={t('steamAccounts:accountName')}
          hint={t('steamAccounts:theNameYouSignIn')}
          value={username}
          onChange={(e) => setUsername(e.target.value)}
          autoComplete="off"
          spellCheck={false}
        />
        <Field
          label={t('steamAccounts:password')}
          type="password"
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          autoComplete="new-password"
        />
        {create.error && <Alert tone="critical">{create.error.message}</Alert>}
      </form>
    </Dialog>
  )
}

function PasswordDialog({ account, onClose }: { account: SteamAccount; onClose: () => void }) {
  const set = useSetSteamPassword()
  const [password, setPassword] = useState('')
  const submit = (e: FormEvent) => {
    e.preventDefault()
    set.mutate({ id: account.id, password }, { onSuccess: onClose })
  }
  return (
    <Dialog
      open
      onClose={onClose}
      title={t('steamAccounts:newPasswordFor', { username: account.username })}
      footer={
        <>
          <Button variant="secondary" onClick={onClose}>
            {t('steamAccounts:cancel')}
          </Button>
          <Button type="submit" form="steam-password" loading={set.isPending} disabled={!password}>
            {t('steamAccounts:save')}
          </Button>
        </>
      }
    >
      <form id="steam-password" onSubmit={submit} className="flex flex-col gap-4">
        <Field
          label={t('steamAccounts:password')}
          type="password"
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          autoComplete="new-password"
        />
        {set.error && <Alert tone="critical">{set.error.message}</Alert>}
      </form>
    </Dialog>
  )
}
