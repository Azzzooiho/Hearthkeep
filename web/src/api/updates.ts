// SPDX-License-Identifier: AGPL-3.0-or-later
import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'

export type UpdateInfo = Schemas['UpdateBody']

const active = ['downloading', 'queued', 'installing', 'checking', 'rolling-back']

/** An update is being installed right now. */
export function updating(u: UpdateInfo | undefined): boolean {
  return !!u?.progress && active.includes(u.progress.phase)
}

export const updateQuery = queryOptions({
  queryKey: ['system', 'update'],
  queryFn: async () => unwrap(await api.GET('/system/update')),
  staleTime: 60 * 60 * 1000,
  // While an update runs the panel goes away for a moment; keep asking.
  refetchInterval: (q) => (updating(q.state.data) ? 1500 : false),
  refetchIntervalInBackground: true,
  retry: false,
})

export function useUpdateOps() {
  const qc = useQueryClient()
  const onSuccess = (data: UpdateInfo) => qc.setQueryData(updateQuery.queryKey, data)
  return {
    check: useMutation({ mutationFn: async () => unwrap(await api.POST('/system/update/check')), onSuccess }),
    install: useMutation({
      mutationFn: async (version: string) => unwrap(await api.POST('/system/update/install', { body: { version } })),
      onSuccess,
    }),
    setPreferences: useMutation({
      mutationFn: async (body: { beta: boolean; auto: boolean }) =>
        unwrap(await api.PUT('/system/update/preferences', { body })),
      onSuccess,
    }),
  }
}
