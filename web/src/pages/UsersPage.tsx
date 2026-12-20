// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { useRouteContext } from '@tanstack/react-router'
import clsx from 'clsx'
import { KeyRound, Link2, Pencil, Plus, ShieldCheck, ShieldOff, Trash2, UserCheck, UserX } from 'lucide-react'
import { useState } from 'react'
import {
  type Account,
  invitesQuery,
  permissionsQuery,
  type Role,
  rolesQuery,
  useDeleteInvite,
  useDeleteRole,
  useDeleteUser,
  useResetPassword,
  useSaveRole,
  useUpdateUser,
  usersQuery,
} from '../api/users'
import { GrantChip, GrantDialog, InviteDialog } from '../components/AccessBits'
import { useResetUserTwoFactor } from '../api/twoFactor'
import { ConfirmDialog, Dialog } from '../components/Dialog'
import { Alert, Button, Card, Field, Spinner } from '../components/ui'

type Tab = 'people' | 'roles' | 'invites'

export function UsersPage() {
  const [tab, setTab] = useState<Tab>('people')
  const [inviting, setInviting] = useState(false)
  return (
    <div className="flex flex-col gap-5">
      <header className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight">Users</h1>
          <p className="text-sm text-muted">Who can sign in, and what they may do on which server.</p>
        </div>
        <Button icon={<Link2 className="size-4" />} onClick={() => setInviting(true)}>
          Invite someone
        </Button>
      </header>
      <div role="tablist" aria-label="Users sections" className="flex gap-1 border-b border-border">
        {(['people', 'roles', 'invites'] as const).map((t) => (
          <button
            key={t}
            role="tab"
            type="button"
            aria-selected={tab === t}
            onClick={() => setTab(t)}
            className={clsx(
              'inline-flex min-h-11 items-center border-b-2 px-3 text-sm font-medium capitalize',
              tab === t ? 'border-accent text-fg' : 'border-transparent text-muted hover:text-fg',
            )}
          >
            {t}
          </button>
        ))}
      </div>
      {tab === 'people' && <People />}
      {tab === 'roles' && <Roles />}
      {tab === 'invites' && <Invites onInvite={() => setInviting(true)} />}
      <InviteDialog open={inviting} onClose={() => setInviting(false)} />
    </div>
  )
}

function People() {
  const { data, isPending, error } = useQuery(usersQuery)
  if (isPending) return <Spinner label="Loading users" />
  if (error) return <Alert tone="critical">{error.message}</Alert>
  return (
    <ul className="flex flex-col gap-3">
      {data.map((u) => (
        <li key={u.id}>
          <Person user={u} />
        </li>
      ))}
    </ul>
  )
}

function Person({ user }: { user: Account }) {
  const { session } = useRouteContext({ from: '/app' })
  const me = session.user.id === user.id
  const update = useUpdateUser()
  const del = useDeleteUser()
  const reset = useResetPassword()
  const reset2fa = useResetUserTwoFactor()
  const [resetting2fa, setResetting2fa] = useState(false)
  const [granting, setGranting] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const [resetting, setResetting] = useState(false)
  const [password, setPassword] = useState('')
  return (
    <Card>
      <div className="flex flex-col gap-3">
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-base font-semibold">{user.username}</span>
          {me && <Badge>You</Badge>}
          {user.isAdmin && <Badge tone="accent">Administrator</Badge>}
          {user.disabled && <Badge tone="danger">Disabled</Badge>}
          {user.twoFactor && <Badge>Two-step login</Badge>}
        </div>
        {user.isAdmin ? (
          <p className="text-sm text-muted">Administrators may do everything.</p>
        ) : user.grants.length === 0 ? (
          <p className="text-sm text-muted">No access yet: this person can sign in but sees no servers.</p>
        ) : (
          <div className="flex flex-wrap gap-2">
            {user.grants.map((g) => (
              <GrantChip key={g.id} grant={g} />
            ))}
          </div>
        )}
        <div className="flex flex-wrap gap-2">
          {!user.isAdmin && (
            <Button variant="secondary" icon={<Plus className="size-4" />} onClick={() => setGranting(true)}>
              Give access
            </Button>
          )}
          <Button
            variant="ghost"
            icon={user.isAdmin ? <ShieldOff className="size-4" /> : <ShieldCheck className="size-4" />}
            loading={update.isPending && update.variables?.isAdmin !== undefined}
            onClick={() => update.mutate({ userId: user.id, isAdmin: !user.isAdmin })}
          >
            {user.isAdmin ? 'Remove admin' : 'Make admin'}
          </Button>
          <Button variant="ghost" icon={<KeyRound className="size-4" />} onClick={() => setResetting(true)}>
            Set password
          </Button>
          {!me && user.twoFactor && (
            <Button variant="ghost" icon={<ShieldOff className="size-4" />} onClick={() => setResetting2fa(true)}>
              Turn off two-step login
            </Button>
          )}
          {!me && (
            <>
              <Button
                variant="ghost"
                icon={user.disabled ? <UserCheck className="size-4" /> : <UserX className="size-4" />}
                loading={update.isPending && update.variables?.disabled !== undefined}
                onClick={() => update.mutate({ userId: user.id, disabled: !user.disabled })}
              >
                {user.disabled ? 'Enable' : 'Disable'}
              </Button>
              <Button variant="ghost" icon={<Trash2 className="size-4" />} onClick={() => setDeleting(true)}>
                Delete
              </Button>
            </>
          )}
        </div>
        {update.error && <Alert tone="critical">{update.error.message}</Alert>}
      </div>
      <GrantDialog open={granting} onClose={() => setGranting(false)} userId={user.id} />
      <ConfirmDialog
        open={resetting2fa}
        onClose={() => setResetting2fa(false)}
        onConfirm={() => reset2fa.mutate(user.id, { onSuccess: () => setResetting2fa(false) })}
        title={`Turn off two-step login for ${user.username}?`}
        confirmLabel="Turn off"
        danger
        pending={reset2fa.isPending}
        error={reset2fa.error?.message}
      >
        <p>
          For someone who lost their phone and recovery codes. They are signed out, sign in with just their password,
          and can turn two-step login on again. Make sure the request really comes from them.
        </p>
      </ConfirmDialog>
      <ConfirmDialog
        open={deleting}
        onClose={() => setDeleting(false)}
        onConfirm={() => del.mutate(user.id, { onSuccess: () => setDeleting(false) })}
        title={`Delete ${user.username}?`}
        confirmLabel="Delete"
        danger
        pending={del.isPending}
        error={del.error?.message}
      >
        <p>The account and its access are removed and it is signed out. Servers and files stay.</p>
      </ConfirmDialog>
      <Dialog
        open={resetting}
        onClose={() => {
          setResetting(false)
          setPassword('')
          reset.reset()
        }}
        title={`New password for ${user.username}`}
        footer={
          <Button
            loading={reset.isPending}
            disabled={[...password].length < 10}
            onClick={() =>
              reset.mutate(
                { userId: user.id, password },
                {
                  onSuccess: () => {
                    setResetting(false)
                    setPassword('')
                  },
                },
              )
            }
          >
            Set password
          </Button>
        }
      >
        <div className="flex flex-col gap-3">
          <Field
            label="New password"
            type="password"
            autoComplete="new-password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            hint={
              me
                ? 'At least 10 characters. Your other devices are signed out.'
                : 'At least 10 characters. They are signed out everywhere; tell them the new password.'
            }
          />
          {reset.error && <Alert tone="critical">{reset.error.message}</Alert>}
        </div>
      </Dialog>
    </Card>
  )
}

function Badge({ children, tone }: { children: string; tone?: 'accent' | 'danger' }) {
  return (
    <span
      className={clsx(
        'rounded-full px-2 py-0.5 text-xs font-medium',
        tone === 'accent'
          ? 'bg-accent/15 text-accent'
          : tone === 'danger'
            ? 'bg-danger/15 text-danger'
            : 'bg-surface-2 text-muted',
      )}
    >
      {children}
    </span>
  )
}

function Roles() {
  const roles = useQuery(rolesQuery)
  const perms = useQuery(permissionsQuery)
  const del = useDeleteRole()
  const [editing, setEditing] = useState<Role | 'new' | null>(null)
  if (roles.isPending || perms.isPending) return <Spinner label="Loading roles" />
  if (roles.error || perms.error) return <Alert tone="critical">{(roles.error ?? perms.error)!.message}</Alert>
  const label = (p: string) => perms.data.find((i) => i.name === p)?.label ?? p
  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-sm text-muted">
          A role is a set of permissions. Give it to someone on one server or on all servers.
        </p>
        <Button variant="secondary" icon={<Plus className="size-4" />} onClick={() => setEditing('new')}>
          New role
        </Button>
      </div>
      {del.error && <Alert tone="critical">{del.error.message}</Alert>}
      <ul className="grid grid-cols-1 gap-3 lg:grid-cols-2">
        {roles.data.map((r) => (
          <li key={r.id}>
            <Card className="h-full">
              <div className="flex flex-col gap-2">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="font-semibold">{r.name}</span>
                  {r.builtin && <Badge>Built in</Badge>}
                  <span className="text-xs text-muted">
                    {r.grants === 1 ? 'given once' : r.grants ? `given ${r.grants} times` : 'not given to anyone'}
                  </span>
                </div>
                {r.description && <p className="text-sm text-muted">{r.description}</p>}
                <ul className="flex flex-wrap gap-1.5">
                  {r.permissions.map((p) => (
                    <li key={p} className="rounded bg-surface-2 px-2 py-0.5 text-xs">
                      {label(p)}
                    </li>
                  ))}
                </ul>
                {!r.builtin && (
                  <div className="flex gap-2">
                    <Button variant="ghost" icon={<Pencil className="size-4" />} onClick={() => setEditing(r)}>
                      Edit
                    </Button>
                    <Button
                      variant="ghost"
                      icon={<Trash2 className="size-4" />}
                      onClick={() => del.mutate(r.id)}
                      loading={del.isPending && del.variables === r.id}
                    >
                      Delete
                    </Button>
                  </div>
                )}
              </div>
            </Card>
          </li>
        ))}
      </ul>
      {editing && (
        <RoleDialog
          key={editing === 'new' ? 'new' : editing.id}
          role={editing === 'new' ? undefined : editing}
          onClose={() => setEditing(null)}
        />
      )}
    </div>
  )
}

function RoleDialog({ role, onClose }: { role?: Role; onClose: () => void }) {
  const perms = useQuery(permissionsQuery)
  const save = useSaveRole()
  const [name, setName] = useState(role?.name ?? '')
  const [description, setDescription] = useState(role?.description ?? '')
  const [picked, setPicked] = useState<Set<string>>(new Set(role?.permissions ?? ['instance.view']))
  const toggle = (p: string) =>
    setPicked((s) => {
      const n = new Set(s)
      if (n.has(p)) n.delete(p)
      else n.add(p)
      return n
    })
  return (
    <Dialog
      open
      onClose={onClose}
      title={role ? `Edit ${role.name}` : 'New role'}
      footer={
        <>
          <Button variant="secondary" onClick={onClose}>
            Cancel
          </Button>
          <Button
            loading={save.isPending}
            disabled={!name.trim()}
            onClick={() =>
              save.mutate(
                { id: role?.id, name: name.trim(), description: description.trim(), permissions: [...picked] },
                { onSuccess: onClose },
              )
            }
          >
            Save
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-4">
        <Field label="Name" value={name} maxLength={40} onChange={(e) => setName(e.target.value)} required />
        <Field
          label="Description"
          value={description}
          maxLength={200}
          onChange={(e) => setDescription(e.target.value)}
        />
        <fieldset className="flex flex-col gap-1">
          <legend className="mb-1 text-sm font-medium">Permissions</legend>
          {(perms.data ?? []).map((p) => (
            <label key={p.name} className="flex min-h-11 items-start gap-3 rounded-lg px-1 py-2 hover:bg-surface-2">
              <input
                type="checkbox"
                checked={picked.has(p.name)}
                onChange={() => toggle(p.name)}
                className="mt-1 size-4 accent-[var(--hk-accent)]"
              />
              <span className="flex flex-col">
                <span className="text-sm font-medium">
                  {p.label}
                  {p.globalOnly && <span className="font-normal text-muted"> · only on all servers</span>}
                </span>
                <span className="text-sm text-muted">{p.description}</span>
              </span>
            </label>
          ))}
        </fieldset>
        {role && role.grants > 0 && (
          <Alert>
            Changes apply at once to the {role.grants === 1 ? 'person' : `${role.grants} grants`} with this role.
          </Alert>
        )}
        {save.error && <Alert tone="critical">{save.error.message}</Alert>}
      </div>
    </Dialog>
  )
}

function Invites({ onInvite }: { onInvite: () => void }) {
  const { data, isPending, error } = useQuery(invitesQuery)
  const del = useDeleteInvite()
  if (isPending) return <Spinner label="Loading invites" />
  if (error) return <Alert tone="critical">{error.message}</Alert>
  if (data.length === 0) {
    return (
      <Card>
        <div className="flex flex-col items-center gap-3 px-4 py-8 text-center">
          <p className="font-medium">No invitation links</p>
          <p className="max-w-sm text-sm text-muted">
            An invitation link lets a friend create their own account, with the access you choose. Each link works once.
          </p>
          <Button icon={<Link2 className="size-4" />} onClick={onInvite}>
            Invite someone
          </Button>
        </div>
      </Card>
    )
  }
  return (
    <div className="flex flex-col gap-3">
      {del.error && <Alert tone="critical">{del.error.message}</Alert>}
      <ul className="flex flex-col gap-2">
        {data.map((v) => (
          <li key={v.id}>
            <Card>
              <div className="flex flex-wrap items-center justify-between gap-3">
                <div className="flex min-w-0 flex-col gap-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="font-medium">{v.note || 'Invitation'}</span>
                    <Badge tone={v.status === 'open' ? 'accent' : undefined}>
                      {v.status === 'open'
                        ? 'Open'
                        : v.status === 'used'
                          ? `Used by ${v.usedBy || 'a deleted user'}`
                          : 'Expired'}
                    </Badge>
                  </div>
                  <p className="text-sm text-muted">
                    {v.roleName ? `${v.roleName} on ${v.instanceName || 'all servers'}` : 'No access'} · by{' '}
                    {v.createdBy || 'a deleted user'} ·{' '}
                    {v.status === 'open'
                      ? `expires ${new Date(v.expiresAt).toLocaleString()}`
                      : `created ${new Date(v.createdAt).toLocaleDateString()}`}
                  </p>
                </div>
                <Button
                  variant="ghost"
                  icon={<Trash2 className="size-4" />}
                  onClick={() => del.mutate(v.id)}
                  loading={del.isPending && del.variables === v.id}
                >
                  {v.status === 'open' ? 'Revoke' : 'Remove'}
                </Button>
              </div>
            </Card>
          </li>
        ))}
      </ul>
    </div>
  )
}
