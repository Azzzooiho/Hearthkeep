// SPDX-License-Identifier: AGPL-3.0-or-later
// Players of a server, letting Bedrock players in, and the join page.
import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'
import { accessQuery } from './games'

export type PeopleView = Schemas['PeopleView']
export type Person = Schemas['PersonView']
export type BridgeView = Schemas['BridgeView']
export type JoinView = Schemas['JoinView']
export type JoinPack = Schemas['JoinPackView']
export type JoinGuide = Schemas['JoinGuideView']
export type Edition = 'java' | 'bedrock'
export type PlayerAction = 'kick' | 'ban' | 'unban' | 'op' | 'deop' | 'allow' | 'disallow'

export const peopleQuery = (id: string) =>
  queryOptions({
    queryKey: ['instances', id, 'people'],
    queryFn: async () => unwrap(await api.GET('/instances/{id}/people', { params: { path: { id } } })),
    refetchInterval: 15_000,
  })

export function usePlayerAction(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (body: { action: PlayerAction; name: string; accountId?: string; edition?: Edition }) =>
      unwrap(await api.POST('/instances/{id}/people/action', { params: { path: { id } }, body })),
    onSettled: () =>
      Promise.all([
        qc.invalidateQueries({ queryKey: peopleQuery(id).queryKey }),
        qc.invalidateQueries({ queryKey: accessQuery(id).queryKey }),
      ]),
  })
}

export function useCheckName(id: string) {
  return useMutation({
    mutationFn: async (query: { edition: Edition; name: string }) =>
      unwrap(await api.GET('/instances/{id}/people/lookup', { params: { path: { id }, query } })),
  })
}

export const bridgeQuery = (id: string) =>
  queryOptions({
    queryKey: ['instances', id, 'bridge'],
    queryFn: async () => unwrap(await api.GET('/instances/{id}/bridge', { params: { path: { id } } })),
  })

export function useSetBridge(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (enabled: boolean) =>
      unwrap(await api.PUT('/instances/{id}/bridge', { params: { path: { id } }, body: { enabled } })),
    // Ports, add-ons, guides and whitelist all change with it.
    onSettled: () => qc.invalidateQueries({ queryKey: ['instances', id] }),
  })
}

export const joinQuery = (id: string) =>
  queryOptions({
    queryKey: ['instances', id, 'join'],
    queryFn: async () => unwrap(await api.GET('/instances/{id}/join', { params: { path: { id } } })),
  })

export function useSetJoinPage(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (body: { place: JoinView['place']; link: boolean }) =>
      unwrap(await api.PUT('/instances/{id}/join', { params: { path: { id } }, body })),
    onSuccess: (v) => qc.setQueryData(joinQuery(id).queryKey, v),
  })
}

/** What someone with the link sees. No session needed. */
export const publicJoinQuery = (token: string) =>
  queryOptions({
    queryKey: ['join', token],
    queryFn: async () => unwrap(await api.GET('/join/{token}', { params: { path: { token } } })),
    retry: false,
  })
