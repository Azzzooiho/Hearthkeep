// SPDX-License-Identifier: AGPL-3.0-or-later
import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, setCsrfToken, unwrap, type Schemas } from './client'
import { sessionQuery, statusQuery } from './hooks'

export type Account = Schemas['AccountView']
export type Role = Schemas['RoleView']
export type Grant = Schemas['GrantView']
export type Invite = Schemas['InviteView']
export type PermissionInfo = Schemas['Info']

export const usersQuery = queryOptions({
  queryKey: ['users'],
  queryFn: async () => unwrap(await api.GET('/users')).users,
})

export const rolesQuery = queryOptions({
  queryKey: ['roles'],
  queryFn: async () => unwrap(await api.GET('/roles')).roles,
})

export const permissionsQuery = queryOptions({
  queryKey: ['permissions'],
  queryFn: async () => unwrap(await api.GET('/permissions')).permissions,
  staleTime: Infinity,
})

export const invitesQuery = queryOptions({
  queryKey: ['invites'],
  queryFn: async () => unwrap(await api.GET('/invites')).invites,
})

export const instanceGrantsQuery = (id: string) =>
  queryOptions({
    queryKey: ['instances', id, 'grants'],
    queryFn: async () => unwrap(await api.GET('/instances/{id}/grants', { params: { path: { id } } })).grants,
  })

export const inviteInfoQuery = (token: string) =>
  queryOptions({
    queryKey: ['invite', token],
    queryFn: async () => unwrap(await api.GET('/invite/{token}', { params: { path: { token } } })),
    retry: false,
  })

/** Access changes touch users, roles, invites and per-server lists. */
function useInvalidateAccess() {
  const qc = useQueryClient()
  return () =>
    Promise.all([
      qc.invalidateQueries({ queryKey: ['users'] }),
      qc.invalidateQueries({ queryKey: ['roles'] }),
      qc.invalidateQueries({ queryKey: ['invites'] }),
      qc.invalidateQueries({ predicate: (q) => q.queryKey[0] === 'instances' && q.queryKey[2] === 'grants' }),
    ])
}

export function useUpdateUser() {
  const done = useInvalidateAccess()
  return useMutation({
    mutationFn: async (v: { userId: number; isAdmin?: boolean; disabled?: boolean; yourPassword?: string }) =>
      unwrap(
        await api.PATCH('/users/{userId}', {
          params: { path: { userId: v.userId } },
          body: { isAdmin: v.isAdmin, disabled: v.disabled, yourPassword: v.yourPassword },
        }),
      ),
    onSuccess: done,
  })
}

export function useDeleteUser() {
  const done = useInvalidateAccess()
  return useMutation({
    mutationFn: async (userId: number) => {
      unwrap(await api.DELETE('/users/{userId}', { params: { path: { userId } } }))
    },
    onSuccess: done,
  })
}

export function useResetPassword() {
  return useMutation({
    mutationFn: async (v: { userId: number; password: string; yourPassword: string }) => {
      unwrap(
        await api.PUT('/users/{userId}/password', {
          params: { path: { userId: v.userId } },
          body: { password: v.password, yourPassword: v.yourPassword },
        }),
      )
    },
  })
}

export function useAddGrant() {
  const done = useInvalidateAccess()
  return useMutation({
    mutationFn: async (v: { userId: number; roleId: number; instanceId?: string }) =>
      unwrap(
        await api.POST('/users/{userId}/grants', {
          params: { path: { userId: v.userId } },
          body: { roleId: v.roleId, instanceId: v.instanceId || undefined },
        }),
      ),
    onSuccess: done,
  })
}

export function useDeleteGrant() {
  const done = useInvalidateAccess()
  return useMutation({
    mutationFn: async (grantId: number) => {
      unwrap(await api.DELETE('/grants/{grantId}', { params: { path: { grantId } } }))
    },
    onSuccess: done,
  })
}

export function useSaveRole() {
  const done = useInvalidateAccess()
  return useMutation({
    mutationFn: async (v: { id?: number; name: string; description: string; permissions: string[] }) => {
      const body = { name: v.name, description: v.description, permissions: v.permissions }
      return v.id
        ? unwrap(await api.PUT('/roles/{roleId}', { params: { path: { roleId: v.id } }, body }))
        : unwrap(await api.POST('/roles', { body }))
    },
    onSuccess: done,
  })
}

export function useDeleteRole() {
  const done = useInvalidateAccess()
  return useMutation({
    mutationFn: async (roleId: number) => {
      unwrap(await api.DELETE('/roles/{roleId}', { params: { path: { roleId } } }))
    },
    onSuccess: done,
  })
}

export function useCreateInvite() {
  const done = useInvalidateAccess()
  return useMutation({
    mutationFn: async (body: { note?: string; roleId?: number; instanceId?: string; expiresInHours?: number }) =>
      unwrap(await api.POST('/invites', { body })),
    onSuccess: done,
  })
}

export function useDeleteInvite() {
  const done = useInvalidateAccess()
  return useMutation({
    mutationFn: async (inviteId: number) => {
      unwrap(await api.DELETE('/invites/{inviteId}', { params: { path: { inviteId } } }))
    },
    onSuccess: done,
  })
}

export function useAcceptInvite(token: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (body: { username: string; password: string }) =>
      unwrap(await api.POST('/invite/{token}/accept', { params: { path: { token } }, body })),
    onSuccess: (s) => {
      setCsrfToken(s.csrfToken)
      qc.setQueryData(sessionQuery.queryKey, s)
      void qc.invalidateQueries({ queryKey: statusQuery.queryKey })
    },
  })
}

export function useChangePassword() {
  return useMutation({
    mutationFn: async (body: { currentPassword: string; newPassword: string }) => {
      unwrap(await api.PUT('/auth/password', { body }))
    },
  })
}

/** The full invitation link for a token. */
export function inviteLink(token: string): string {
  return `${window.location.origin}/invite/${token}`
}
