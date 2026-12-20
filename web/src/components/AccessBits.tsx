// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Link2, X } from 'lucide-react'
import { useState } from 'react'
import { instancesQuery } from '../api/instances'
import {
  type Grant,
  inviteLink,
  type Role,
  rolesQuery,
  useAddGrant,
  useCreateInvite,
  useDeleteGrant,
  usersQuery,
} from '../api/users'
import { CopyLine } from './CopyLine'
import { Dialog } from './Dialog'
import { SelectField } from './forms'
import { Alert, Button, Field } from './ui'

const ALL = ''

/** Roles that only let people create servers mean nothing on one server. */
function createOnly(r: Role): boolean {
  return r.permissions.length > 0 && r.permissions.every((p) => p === 'instances.create')
}

/** A grant as a removable chip: "Operator · Survival". */
export function GrantChip({ grant, showUser }: { grant: Grant; showUser?: boolean }) {
  const del = useDeleteGrant()
  const where = grant.instanceId ? grant.instanceName || grant.instanceId : 'all servers'
  const text = `${showUser ? `${grant.username}: ` : ''}${grant.roleName} on ${where}`
  return (
    <span className="inline-flex max-w-full items-center gap-1 rounded-full bg-surface-2 py-0.5 pr-0.5 pl-3 text-sm">
      <span className="truncate">{text}</span>
      <button
        type="button"
        aria-label={`Remove ${text}`}
        title={del.error?.message ?? 'Remove'}
        onClick={() => del.mutate(grant.id)}
        disabled={del.isPending}
        className="inline-flex size-8 shrink-0 items-center justify-center rounded-full text-muted hover:bg-surface hover:text-danger"
      >
        <X className="size-4" />
      </button>
    </span>
  )
}

/**
 * Give a user a role. With userId fixed the user picks the role and server;
 * with instanceId fixed the user picks the person and role.
 */
export function GrantDialog({
  open,
  onClose,
  userId,
  instanceId,
}: {
  open: boolean
  onClose: () => void
  userId?: number
  instanceId?: string
}) {
  const users = useQuery({ ...usersQuery, enabled: open && userId === undefined })
  const roles = useQuery({ ...rolesQuery, enabled: open })
  const servers = useQuery({ ...instancesQuery, enabled: open && instanceId === undefined, refetchInterval: false })
  const add = useAddGrant()
  const [user, setUser] = useState('')
  const [role, setRole] = useState('')
  const [server, setServer] = useState(ALL)

  const people = (users.data ?? []).filter((u) => !u.isAdmin)
  const pickedUser = userId ?? (user ? Number(user) : people[0]?.id)
  const where = instanceId ?? server
  const roleList = (roles.data ?? []).filter((r) => !where || !createOnly(r))
  const pickedRole = role ? Number(role) : (roleList.find((r) => r.name === 'Operator')?.id ?? roleList[0]?.id)

  const close = () => {
    add.reset()
    onClose()
  }
  return (
    <Dialog
      open={open}
      onClose={close}
      title="Give access"
      footer={
        <>
          <Button variant="secondary" onClick={close}>
            Cancel
          </Button>
          <Button
            disabled={!pickedUser || !pickedRole}
            loading={add.isPending}
            onClick={() =>
              pickedUser &&
              pickedRole &&
              add.mutate(
                { userId: pickedUser, roleId: pickedRole, instanceId: where || undefined },
                { onSuccess: close },
              )
            }
          >
            Give access
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-4">
        {userId === undefined &&
          (people.length === 0 && users.isSuccess ? (
            <Alert>Everyone else is an administrator already. Invite someone to give them access.</Alert>
          ) : (
            <SelectField
              label="Person"
              value={String(pickedUser ?? '')}
              onChange={(e) => setUser(e.target.value)}
              options={people.map((u) => ({
                value: String(u.id),
                label: u.disabled ? `${u.username} (disabled)` : u.username,
              }))}
            />
          ))}
        <SelectField
          label="Role"
          value={String(pickedRole ?? '')}
          onChange={(e) => setRole(e.target.value)}
          options={roleList.map((r) => ({ value: String(r.id), label: r.name }))}
          hint={roleList.find((r) => r.id === pickedRole)?.description}
        />
        {instanceId === undefined && (
          <SelectField
            label="Where"
            value={server}
            onChange={(e) => setServer(e.target.value)}
            options={[
              { value: ALL, label: 'All servers, including new ones' },
              ...(servers.data ?? []).map((s) => ({ value: s.id, label: s.name })),
            ]}
          />
        )}
        {add.error && <Alert tone="critical">{add.error.message}</Alert>}
      </div>
    </Dialog>
  )
}

const expiries = [
  { value: '24', label: '1 day' },
  { value: '168', label: '7 days' },
  { value: '720', label: '30 days' },
]

/** Create a one-time invitation link and show it once. */
export function InviteDialog({
  open,
  onClose,
  instanceId,
}: {
  open: boolean
  onClose: () => void
  instanceId?: string
}) {
  const roles = useQuery({ ...rolesQuery, enabled: open })
  const servers = useQuery({ ...instancesQuery, enabled: open && instanceId === undefined, refetchInterval: false })
  const create = useCreateInvite()
  const [note, setNote] = useState('')
  const [role, setRole] = useState<string | null>(null)
  const [server, setServer] = useState(ALL)
  const [hours, setHours] = useState('168')

  const where = instanceId ?? server
  const roleList = (roles.data ?? []).filter((r) => !where || !createOnly(r))
  const defaultRole = String(roleList.find((r) => r.name === 'Operator')?.id ?? '')
  const pickedRole = role ?? defaultRole
  const token = create.data?.token

  const close = () => {
    create.reset()
    setNote('')
    setRole(null)
    onClose()
  }
  return (
    <Dialog
      open={open}
      onClose={close}
      title={token ? 'Invitation link' : 'Invite someone'}
      footer={
        token ? (
          <Button onClick={close}>Done</Button>
        ) : (
          <>
            <Button variant="secondary" onClick={close}>
              Cancel
            </Button>
            <Button
              icon={<Link2 className="size-4" />}
              loading={create.isPending}
              disabled={!!where && !pickedRole}
              onClick={() =>
                create.mutate({
                  note: note.trim() || undefined,
                  roleId: pickedRole ? Number(pickedRole) : undefined,
                  instanceId: where || undefined,
                  expiresInHours: Number(hours),
                })
              }
            >
              Create link
            </Button>
          </>
        )
      }
    >
      {token ? (
        <div className="flex flex-col gap-3 text-sm">
          <p>Send this link to the person you invite. It works once, and only until it expires.</p>
          <CopyLine text={inviteLink(token)} label="Copy link" />
          <Alert tone="warning">
            Anyone with the link can create the account, so send it privately. It is not shown again; you can delete it
            from the invite list.
          </Alert>
        </div>
      ) : (
        <div className="flex flex-col gap-4">
          <Field
            label="Note"
            hint="Who the link is for. Only administrators see it."
            value={note}
            maxLength={200}
            onChange={(e) => setNote(e.target.value)}
          />
          <SelectField
            label="Role"
            value={pickedRole}
            onChange={(e) => setRole(e.target.value)}
            options={[
              ...(where ? [] : [{ value: '', label: 'None: can sign in, sees nothing yet' }]),
              ...roleList.map((r) => ({ value: String(r.id), label: r.name })),
            ]}
            hint={roleList.find((r) => String(r.id) === pickedRole)?.description}
          />
          {instanceId === undefined && (
            <SelectField
              label="Where"
              value={server}
              onChange={(e) => setServer(e.target.value)}
              options={[
                { value: ALL, label: 'All servers, including new ones' },
                ...(servers.data ?? []).map((s) => ({ value: s.id, label: s.name })),
              ]}
            />
          )}
          <SelectField
            label="Link expires after"
            value={hours}
            onChange={(e) => setHours(e.target.value)}
            options={expiries}
          />
          {create.error && <Alert tone="critical">{create.error.message}</Alert>}
        </div>
      )}
    </Dialog>
  )
}
