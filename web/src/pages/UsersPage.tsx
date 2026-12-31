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
import { t } from '../lib/i18n'

type Tab = 'people' | 'roles' | 'invites'

export function UsersPage() {
  const [tab, setTab] = useState<Tab>('people')
  const [inviting, setInviting] = useState(false)
  return (
    <div className="flex flex-col gap-5">
      <header className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h1 className="text-3xl leading-tight">{t('users:users')}</h1>
          <p className="text-sm text-muted">{t('users:whoCanSignInAnd')}</p>
        </div>
        <Button icon={<Link2 className="size-4" />} onClick={() => setInviting(true)}>
          {t('users:inviteSomeone')}
        </Button>
      </header>
      <div role="tablist" aria-label={t('users:usersSections')} className="flex gap-1 border-b border-border">
        {(['people', 'roles', 'invites'] as const).map((item) => (
          <button
            key={item}
            role="tab"
            type="button"
            aria-selected={tab === item}
            onClick={() => setTab(item)}
            className={clsx(
              'inline-flex min-h-11 items-center border-b-2 px-3 text-sm font-medium capitalize',
              tab === item ? 'border-accent text-fg' : 'border-transparent text-muted hover:text-fg',
            )}
          >
            {item}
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
  if (isPending) return <Spinner label={t('users:loadingUsers')} />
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
  const [promoting, setPromoting] = useState(false)
  const [own, setOwn] = useState('') // the signed-in person's password
  const ownPassword = (
    <Field
      label={t('users:yourOwnPassword')}
      type="password"
      autoComplete="current-password"
      value={own}
      onChange={(e) => setOwn(e.target.value)}
      hint={t('users:soNobodyElseCanDo')}
    />
  )
  return (
    <Card>
      <div className="flex flex-col gap-3">
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-base font-semibold">{user.username}</span>
          {me && <Badge>{t('users:you')}</Badge>}
          {user.isAdmin && <Badge tone="accent">{t('users:administrator')}</Badge>}
          {user.disabled && <Badge tone="danger">{t('users:disabled')}</Badge>}
          {user.twoFactor && <Badge>{t('users:twoStepLogin')}</Badge>}
        </div>
        {user.isAdmin ? (
          <p className="text-sm text-muted">{t('users:administratorsMayDoEverything')}</p>
        ) : user.grants.length === 0 ? (
          <p className="text-sm text-muted">{t('users:noAccessYetThisPerson')}</p>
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
              {t('users:giveAccess')}
            </Button>
          )}
          <Button
            variant="ghost"
            icon={user.isAdmin ? <ShieldOff className="size-4" /> : <ShieldCheck className="size-4" />}
            loading={update.isPending && update.variables?.isAdmin !== undefined}
            onClick={() => (user.isAdmin ? update.mutate({ userId: user.id, isAdmin: false }) : setPromoting(true))}
          >
            {user.isAdmin ? t('users:removeAdmin') : t('users:makeAdmin')}
          </Button>
          <Button variant="ghost" icon={<KeyRound className="size-4" />} onClick={() => setResetting(true)}>
            {t('users:setPassword')}
          </Button>
          {!me && user.twoFactor && (
            <Button variant="ghost" icon={<ShieldOff className="size-4" />} onClick={() => setResetting2fa(true)}>
              {t('users:turnOffTwoStepLogin')}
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
                {user.disabled ? t('users:enable') : t('users:disable')}
              </Button>
              <Button variant="ghost" icon={<Trash2 className="size-4" />} onClick={() => setDeleting(true)}>
                {t('users:delete')}
              </Button>
            </>
          )}
        </div>
        {update.error && !promoting && <Alert tone="critical">{update.error.message}</Alert>}
      </div>
      <GrantDialog open={granting} onClose={() => setGranting(false)} userId={user.id} />
      <ConfirmDialog
        open={promoting}
        onClose={() => {
          setPromoting(false)
          setOwn('')
          update.reset()
        }}
        onConfirm={() =>
          update.mutate(
            { userId: user.id, isAdmin: true, yourPassword: own },
            {
              onSuccess: () => setPromoting(false),
              onSettled: () => setOwn(''),
            },
          )
        }
        title={t('users:makeAnAdministrator', { username: user.username })}
        confirmLabel={t('users:makeAdmin')}
        pending={update.isPending}
        disabled={!own}
        error={update.error?.message}
      >
        <p>{t('users:anAdministratorCanDoEverything')}</p>
        {ownPassword}
      </ConfirmDialog>
      <ConfirmDialog
        open={resetting2fa}
        onClose={() => {
          setResetting2fa(false)
          setOwn('')
          reset2fa.reset()
        }}
        onConfirm={() =>
          reset2fa.mutate(
            { userId: user.id, yourPassword: own },
            { onSuccess: () => setResetting2fa(false), onSettled: () => setOwn('') },
          )
        }
        disabled={!own}
        title={t('users:turnOffTwoStepLogin2', { username: user.username })}
        confirmLabel={t('users:turnOff')}
        danger
        pending={reset2fa.isPending}
        error={reset2fa.error?.message}
      >
        <p>{t('users:forSomeoneWhoLostTheir')}</p>
        {ownPassword}
      </ConfirmDialog>
      <ConfirmDialog
        open={deleting}
        onClose={() => setDeleting(false)}
        onConfirm={() => del.mutate(user.id, { onSuccess: () => setDeleting(false) })}
        title={t('users:delete2', { username: user.username })}
        confirmLabel={t('users:delete')}
        danger
        pending={del.isPending}
        error={del.error?.message}
      >
        <p>{t('users:theAccountAndItsAccess')}</p>
      </ConfirmDialog>
      <Dialog
        open={resetting}
        onClose={() => {
          setResetting(false)
          setPassword('')
          setOwn('')
          reset.reset()
        }}
        title={t('users:newPasswordFor', { username: user.username })}
        footer={
          <Button
            loading={reset.isPending}
            disabled={[...password].length < 10 || !own}
            onClick={() =>
              reset.mutate(
                { userId: user.id, password, yourPassword: own },
                {
                  onSuccess: () => {
                    setResetting(false)
                    setPassword('')
                  },
                  onSettled: () => setOwn(''),
                },
              )
            }
          >
            {t('users:setPassword')}
          </Button>
        }
      >
        <div className="flex flex-col gap-3">
          <Field
            label={t('users:newPassword')}
            type="password"
            autoComplete="new-password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            hint={me ? t('users:atLeast10CharactersYour') : t('users:atLeast10CharactersThey')}
          />
          {ownPassword}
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
  if (roles.isPending || perms.isPending) return <Spinner label={t('users:loadingRoles')} />
  if (roles.error || perms.error) return <Alert tone="critical">{(roles.error ?? perms.error)!.message}</Alert>
  const label = (p: string) => perms.data.find((i) => i.name === p)?.label ?? p
  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-sm text-muted">{t('users:aRoleIsASet')}</p>
        <Button variant="secondary" icon={<Plus className="size-4" />} onClick={() => setEditing('new')}>
          {t('users:newRole')}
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
                  {r.builtin && <Badge>{t('users:builtIn')}</Badge>}
                  <span className="text-xs text-muted">
                    {r.grants === 1
                      ? t('users:givenOnce')
                      : r.grants
                        ? t('users:givenTimes', { grants: r.grants })
                        : t('users:notGivenToAnyone')}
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
                      {t('users:edit')}
                    </Button>
                    <Button
                      variant="ghost"
                      icon={<Trash2 className="size-4" />}
                      onClick={() => del.mutate(r.id)}
                      loading={del.isPending && del.variables === r.id}
                    >
                      {t('users:delete')}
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
      title={role ? t('users:edit2', { name: role.name }) : t('users:newRole')}
      footer={
        <>
          <Button variant="secondary" onClick={onClose}>
            {t('users:cancel')}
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
            {t('users:save')}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-4">
        <Field label={t('users:name')} value={name} maxLength={40} onChange={(e) => setName(e.target.value)} required />
        <Field
          label={t('users:description')}
          value={description}
          maxLength={200}
          onChange={(e) => setDescription(e.target.value)}
        />
        <fieldset className="flex flex-col gap-1">
          <legend className="mb-1 text-sm font-medium">{t('users:permissions')}</legend>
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
                  {p.globalOnly && <span className="font-normal text-muted">{t('users:onlyOnAllServers')}</span>}
                </span>
                <span className="text-sm text-muted">{p.description}</span>
              </span>
            </label>
          ))}
        </fieldset>
        {role && role.grants > 0 && <Alert>{t('users:changesApplyAtOnceTo', { count: role.grants })}</Alert>}
        {save.error && <Alert tone="critical">{save.error.message}</Alert>}
      </div>
    </Dialog>
  )
}

function Invites({ onInvite }: { onInvite: () => void }) {
  const { data, isPending, error } = useQuery(invitesQuery)
  const del = useDeleteInvite()
  if (isPending) return <Spinner label={t('users:loadingInvites')} />
  if (error) return <Alert tone="critical">{error.message}</Alert>
  if (data.length === 0) {
    return (
      <Card>
        <div className="flex flex-col items-center gap-3 px-4 py-8 text-center">
          <p className="font-medium">{t('users:noInvitationLinks')}</p>
          <p className="max-w-sm text-sm text-muted">{t('users:anInvitationLinkLetsA')}</p>
          <Button icon={<Link2 className="size-4" />} onClick={onInvite}>
            {t('users:inviteSomeone')}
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
                    <span className="font-medium">{v.note || t('users:invitation')}</span>
                    <Badge tone={v.status === 'open' ? 'accent' : undefined}>
                      {v.status === 'open'
                        ? t('users:open')
                        : v.status === 'used'
                          ? t('users:usedBy', { usedBy: v.usedBy || t('users:aDeletedUser') })
                          : t('users:expired')}
                    </Badge>
                  </div>
                  <p className="text-sm text-muted">
                    {t('users:by', {
                      value: v.roleName
                        ? t('users:on', { roleName: v.roleName, instanceName: v.instanceName || t('users:allServers') })
                        : t('users:noAccess'),
                      createdBy: v.createdBy || t('users:aDeletedUser'),
                      value2:
                        v.status === 'open'
                          ? t('users:expires', { value: new Date(v.expiresAt).toLocaleString() })
                          : t('users:created', { value: new Date(v.createdAt).toLocaleDateString() }),
                    })}
                  </p>
                </div>
                <Button
                  variant="ghost"
                  icon={<Trash2 className="size-4" />}
                  onClick={() => del.mutate(v.id)}
                  loading={del.isPending && del.variables === v.id}
                >
                  {v.status === 'open' ? t('users:revoke') : t('users:remove')}
                </Button>
              </div>
            </Card>
          </li>
        ))}
      </ul>
    </div>
  )
}
