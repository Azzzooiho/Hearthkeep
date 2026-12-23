// SPDX-License-Identifier: AGPL-3.0-or-later
import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'
import { networkQuery } from './instances'

export type NetworkView = Schemas['NetworkView']
export type CheckStep = Schemas['CheckStep']
export type NetworkSettings = Schemas['NetworkSettings']

/** Runs the connection check. */
export function useNetworkCheck(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (outside: boolean) =>
      unwrap(await api.POST('/instances/{id}/network/check', { params: { path: { id } }, body: { outside } })).steps ??
      [],
    // The tour's step about connecting depends on it.
    onSuccess: () => qc.invalidateQueries({ queryKey: ['tour'] }),
  })
}

export function useForwarding(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (enabled: boolean) =>
      unwrap(await api.PUT('/instances/{id}/network/forwarding', { params: { path: { id } }, body: { enabled } })),
    onSuccess: (v) => qc.setQueryData(networkQuery(id).queryKey, v),
  })
}

export function useOpenFirewall(id: string) {
  return useMutation({
    mutationFn: async () => unwrap(await api.POST('/instances/{id}/network/firewall', { params: { path: { id } } })),
  })
}

/** The memory and ports a new server would get right now. */
export const defaultsQuery = (templateId: string) =>
  queryOptions({
    queryKey: ['templates', templateId, 'defaults'],
    queryFn: async () => unwrap(await api.GET('/templates/{id}/defaults', { params: { path: { id: templateId } } })),
    staleTime: 0,
    retry: false,
  })

export const networkSettingsQuery = queryOptions({
  queryKey: ['network-settings'],
  queryFn: async () => unwrap(await api.GET('/network')),
})

export function useNetworkSettings() {
  const qc = useQueryClient()
  const onSuccess = (v: NetworkSettings) => {
    qc.setQueryData(networkSettingsQuery.queryKey, v)
    // Every server's addresses depend on these.
    void qc.invalidateQueries({ queryKey: ['instances'] })
  }
  const lookup = useMutation({
    mutationFn: async (publicLookup: boolean) => unwrap(await api.PUT('/network', { body: { publicLookup } })),
    onSuccess,
  })
  const duck = useMutation({
    mutationFn: async (body: { name: string; token?: string }) => unwrap(await api.PUT('/network/duckdns', { body })),
    onSuccess,
  })
  const update = useMutation({
    mutationFn: async () => unwrap(await api.POST('/network/duckdns/update')),
    onSuccess,
  })
  return { lookup, duck, update }
}
