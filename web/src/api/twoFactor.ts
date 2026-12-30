// SPDX-License-Identifier: AGPL-3.0-or-later
// Two-step login and panel security settings.
import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, ApiError, unwrap } from './client'
import { sessionQuery } from './hooks'

/** True when a sign-in failed only because the two-step code is missing or wrong. */
export function needsCode(err: unknown): boolean {
  return err instanceof ApiError && err.status === 401 && !!err.problem.errors?.some((e) => e.location === 'body.code')
}

export const twoFactorQuery = queryOptions({
  queryKey: ['auth', 'two-factor'],
  queryFn: async () => unwrap(await api.GET('/auth/two-factor')),
})

export function useTwoFactorOps() {
  const qc = useQueryClient()
  const refresh = () => {
    qc.invalidateQueries({ queryKey: twoFactorQuery.queryKey })
    qc.invalidateQueries({ queryKey: sessionQuery.queryKey })
  }
  const setup = useMutation({
    mutationFn: async (password: string) => unwrap(await api.POST('/auth/two-factor/setup', { body: { password } })),
  })
  const enable = useMutation({
    mutationFn: async (code: string) =>
      unwrap(await api.POST('/auth/two-factor/enable', { body: { code } })).recoveryCodes,
    onSuccess: refresh,
  })
  const disable = useMutation({
    mutationFn: async (body: { password: string; code: string }) =>
      unwrap(await api.POST('/auth/two-factor/disable', { body })),
    onSuccess: refresh,
  })
  const newCodes = useMutation({
    mutationFn: async (body: { password: string; code: string }) =>
      unwrap(await api.POST('/auth/two-factor/recovery-codes', { body })).recoveryCodes,
    onSuccess: refresh,
  })
  return { setup, enable, disable, newCodes }
}

export const securityQuery = queryOptions({
  queryKey: ['security'],
  queryFn: async () => unwrap(await api.GET('/security')),
})

export function useSetSecurity() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (requireTwoFactor: 'off' | 'admins' | 'everyone') =>
      unwrap(await api.PUT('/security', { body: { requireTwoFactor } })),
    onSuccess: (data) => {
      qc.setQueryData(securityQuery.queryKey, data)
      qc.invalidateQueries({ queryKey: sessionQuery.queryKey })
    },
  })
}

export function useResetUserTwoFactor() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (v: { userId: number; yourPassword: string }) =>
      unwrap(
        await api.DELETE('/users/{userId}/two-factor', {
          params: { path: { userId: v.userId } },
          body: { yourPassword: v.yourPassword },
        }),
      ),
    onSettled: () => qc.invalidateQueries({ queryKey: ['users'] }),
  })
}
