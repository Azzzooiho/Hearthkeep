// SPDX-License-Identifier: AGPL-3.0-or-later
import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'

export type RemoteView = Schemas['RemoteView']
export type RemoteAction = 'install' | 'sign-in' | 'resume' | 'pause' | 'sign-out'

export const remoteQuery = queryOptions({
  queryKey: ['remote-access'],
  queryFn: async () => unwrap(await api.GET('/system/remote')),
  // Quick while something is going on, for example a sign-in in another tab.
  refetchInterval: (q) => {
    const v = q.state.data
    // Commands typed on the machine itself, when the panel runs in Docker.
    if (v?.state === 'missing' && !v.canChange) return 5000
    return v && (v.state === 'installing' || v.state === 'starting' || v.state === 'approval' || v.signInUrl)
      ? 3000
      : 30_000
  },
})

export function useRemoteAction() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (action: RemoteAction) =>
      unwrap(await api.POST('/system/remote/{action}', { params: { path: { action } } })),
    onSuccess: (v) => {
      qc.setQueryData(remoteQuery.queryKey, v)
      // Servers show their Tailscale address.
      void qc.invalidateQueries({ queryKey: ['instances'] })
    },
  })
}
