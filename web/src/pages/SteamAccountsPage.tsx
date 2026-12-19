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

export function SteamAccountsPage() {
  const { data, isPending, error } = useQuery(steamAccountsQuery)
  const [adding, setAdding] = useState(false)
  const [changing, setChanging] = useState<SteamAccount | null>(null)
  const [removing, setRemoving] = useState<SteamAccount | null>(null)
  const del = useDeleteSteamAccount()
  return (
    <div className="flex flex-col gap-5">
      <header className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-2xl font-semibold tracking-tight">Steam accounts</h1>
        <Button onClick={() => setAdding(true)} icon={<Plus className="size-4" />}>
          Add account
        </Button>
      </header>
      <Alert tone="info">
        Some game servers (Assetto Corsa Competizione) can only be downloaded by a Steam account that owns the game.
        Save the account here, then choose it in the server's settings. Passwords are stored encrypted and never shown
        again. Anyone allowed to change a server's settings can choose a saved account for that server, so prefer an
        account made just for servers.
      </Alert>
      {isPending && <Spinner label="Loading Steam accounts" />}
      {error && <Alert tone="critical">{error.message}</Alert>}
      {data && data.length === 0 && <p className="text-muted">No Steam account is saved.</p>}
      {data && data.length > 0 && (
        <ul className="flex flex-col gap-3">
          {data.map((a) => (
            <li key={a.id}>
              <Card className="flex flex-wrap items-center justify-between gap-3">
                <div className="min-w-0">
                  <p className="truncate font-medium">{a.username}</p>
                  <p className="text-sm text-muted">
                    {a.lastUsedAt ? `Last used ${new Date(a.lastUsedAt).toLocaleString()}` : 'Not used yet'}
                  </p>
                </div>
                <div className="flex gap-2">
                  <Button variant="secondary" onClick={() => setChanging(a)} icon={<KeyRound className="size-4" />}>
                    Change password
                  </Button>
                  <Button
                    variant="ghost"
                    onClick={() => setRemoving(a)}
                    icon={<Trash2 className="size-4" />}
                    aria-label={`Remove ${a.username}`}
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
        title={`Remove ${removing?.username ?? ''}?`}
        confirmLabel="Remove"
        danger
        pending={del.isPending}
        error={del.error?.message}
      >
        Servers set to this account cannot download updates until you choose another one. Steam forgets this machine
        too, so adding the account again asks for a Steam Guard code.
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
      title="Add a Steam account"
      footer={
        <>
          <Button variant="secondary" onClick={onClose}>
            Cancel
          </Button>
          <Button type="submit" form="steam-add" loading={create.isPending} disabled={!username.trim() || !password}>
            Save
          </Button>
        </>
      }
    >
      <form id="steam-add" onSubmit={submit} className="flex flex-col gap-4">
        <Field
          label="Account name"
          hint="The name you sign in to Steam with, not your profile name."
          value={username}
          onChange={(e) => setUsername(e.target.value)}
          autoComplete="off"
          spellCheck={false}
        />
        <Field
          label="Password"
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
      title={`New password for ${account.username}`}
      footer={
        <>
          <Button variant="secondary" onClick={onClose}>
            Cancel
          </Button>
          <Button type="submit" form="steam-password" loading={set.isPending} disabled={!password}>
            Save
          </Button>
        </>
      }
    >
      <form id="steam-password" onSubmit={submit} className="flex flex-col gap-4">
        <Field
          label="Password"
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
