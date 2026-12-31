// SPDX-License-Identifier: AGPL-3.0-or-later
import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'

export type TunnelAccount = Schemas['TunnelAccountView']
export type ServerTunnel = Schemas['ServerTunnelView']
export type TunnelPort = Schemas['TunnelPortView']
export type Gates = Schemas['GatesView']

/** The connection to playit.gg; admins only. */
export const tunnelAccountQuery = queryOptions({
  queryKey: ['tunnel-account'],
  queryFn: async () => unwrap(await api.GET('/network/tunnel')),
  refetchInterval: (q) => {
    const d = q.state.data
    return (d?.linkUrl && !d.connected) || (d?.connected && !d.known) ? 3_000 : 60_000
  },
})

export function useTunnelAccount() {
  const qc = useQueryClient()
  const onSuccess = (v: TunnelAccount) => qc.setQueryData(tunnelAccountQuery.queryKey, v)
  return {
    connect: useMutation({ mutationFn: async () => unwrap(await api.POST('/network/tunnel/connect')), onSuccess }),
    cancel: useMutation({ mutationFn: async () => unwrap(await api.DELETE('/network/tunnel/connect')), onSuccess }),
    disconnect: useMutation({
      mutationFn: async () => unwrap(await api.DELETE('/network/tunnel')),
      onSuccess: () => {
        void qc.invalidateQueries({ queryKey: tunnelAccountQuery.queryKey })
        void qc.invalidateQueries({ queryKey: ['instances'] })
      },
    }),
  }
}

/** Whether friends can join a server from anywhere. */
export const serverTunnelQuery = (id: string) =>
  queryOptions({
    queryKey: ['instances', id, 'tunnel'],
    queryFn: async () => unwrap(await api.GET('/instances/{id}/tunnel', { params: { path: { id } } })),
    refetchInterval: (q) => (q.state.data?.on && !q.state.data.ready ? 4_000 : 30_000),
  })

export function useServerTunnel(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (body: { on: boolean; real: boolean; geyser: boolean }) =>
      unwrap(await api.PUT('/instances/{id}/tunnel', { params: { path: { id } }, body })),
    onSuccess: (v) => {
      qc.setQueryData(serverTunnelQuery(id).queryKey, v)
      // Its addresses and its join page change with it.
      void qc.invalidateQueries({ queryKey: ['instances', id] })
    },
  })
}

/** Whether the ports opened for a server on the router are closed again. */
export function useOldPorts(id: string) {
  return useMutation({
    mutationFn: async () =>
      unwrap(await api.POST('/instances/{id}/network/old-ports', { params: { path: { id } } })).ports,
  })
}

/** The emergency button; admins only. */
export const gatesQuery = queryOptions({
  queryKey: ['safety', 'gates'],
  queryFn: async () => unwrap(await api.GET('/safety/gates')),
  refetchInterval: 60_000,
})

export function useGates() {
  const qc = useQueryClient()
  const opts = {
    onSuccess: (v: Gates) => {
      qc.setQueryData(gatesQuery.queryKey, v)
      void qc.invalidateQueries({ queryKey: ['safety'], exact: true })
      void qc.invalidateQueries({ queryKey: ['instances'] })
      void qc.invalidateQueries({ queryKey: ['join-site'] })
    },
  }
  return {
    close: useMutation({ mutationFn: async () => unwrap(await api.POST('/safety/gates/close')), ...opts }),
    retry: useMutation({ mutationFn: async () => unwrap(await api.POST('/safety/gates/retry')), ...opts }),
    open: useMutation({ mutationFn: async () => unwrap(await api.POST('/safety/gates/open')), ...opts }),
  }
}
