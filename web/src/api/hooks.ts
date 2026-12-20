// SPDX-License-Identifier: AGPL-3.0-or-later
import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, ApiError, setCsrfToken, unwrap, type Schemas } from './client'

export type Session = Schemas['SessionBody']

export const statusQuery = queryOptions({
  queryKey: ['status'],
  queryFn: async () => unwrap(await api.GET('/status')),
  staleTime: 30_000,
})

/** The current session, or null when signed out. */
export const sessionQuery = queryOptions({
  queryKey: ['session'],
  queryFn: async (): Promise<Session | null> => {
    try {
      const s = unwrap(await api.GET('/auth/session'))
      setCsrfToken(s.csrfToken)
      return s
    } catch (e) {
      if (e instanceof ApiError && e.status === 401) {
        setCsrfToken('')
        return null
      }
      throw e
    }
  },
  staleTime: 60_000,
})

export const hostQuery = queryOptions({
  queryKey: ['host'],
  queryFn: async () => unwrap(await api.GET('/host')),
  refetchInterval: 30_000,
})

function useSessionUpdate() {
  const qc = useQueryClient()
  return (s: Session) => {
    setCsrfToken(s.csrfToken)
    qc.setQueryData(sessionQuery.queryKey, s)
    qc.invalidateQueries({ queryKey: statusQuery.queryKey })
  }
}

export function useLogin() {
  const update = useSessionUpdate()
  return useMutation({
    mutationFn: async (body: { username: string; password: string; code?: string }) =>
      unwrap(await api.POST('/auth/login', { body })),
    onSuccess: update,
  })
}

export function useSetup() {
  const update = useSessionUpdate()
  return useMutation({
    mutationFn: async (body: { token: string; username: string; password: string }) =>
      unwrap(await api.POST('/setup', { body })),
    onSuccess: update,
  })
}

export function useLogout() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async () => {
      const res = await api.POST('/auth/logout')
      if (!res.response.ok && res.response.status !== 401) unwrap(res)
    },
    onSettled: () => {
      setCsrfToken('')
      qc.setQueryData(sessionQuery.queryKey, null)
      qc.removeQueries({ predicate: (q) => q.queryKey[0] !== 'session' && q.queryKey[0] !== 'status' })
    },
  })
}
