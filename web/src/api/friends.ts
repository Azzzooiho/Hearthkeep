// SPDX-License-Identifier: AGPL-3.0-or-later
// People asking to join, the public join page, and the leaderboards.
import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'
import { networkSettingsQuery } from './network'
import type { Edition } from './people'

export type PublicJoin = Schemas['PublicJoinView']
export type JoinRequest = Schemas['JoinRequestView']
export type JoinSite = Schemas['JoinSiteView']
export type Stats = Schemas['StatsView']
export type Board = Schemas['BoardView']
export type Season = Schemas['SeasonView']
export type AskEdition = Edition | ''

const codeKey = (token: string) => `hearthkeep-join-${token}`

/** The secret this browser got when its owner asked to join. */
export function joinCode(token: string): string {
  try {
    return localStorage.getItem(codeKey(token)) ?? ''
  } catch {
    return ''
  }
}

function keepCode(token: string, code: string) {
  try {
    if (code) localStorage.setItem(codeKey(token), code)
    else localStorage.removeItem(codeKey(token))
  } catch {
    // Without storage the visitor has to ask the owner instead.
  }
}

const visitor = (token: string) => {
  const code = joinCode(token)
  return { path: { token }, header: code ? { 'X-Join-Code': code } : {} }
}

/** What someone with the link sees. No session needed. */
export const publicJoinQuery = (token: string) =>
  queryOptions({
    queryKey: ['join', token],
    queryFn: async () => unwrap(await api.GET('/join/{token}', { params: visitor(token) })),
    retry: false,
    refetchInterval: (q) => (q.state.data?.state === 'waiting' ? 30_000 : false),
  })

export function useCheckAsker(token: string) {
  return useMutation({
    mutationFn: async (body: { edition: AskEdition; name: string }) =>
      unwrap(await api.POST('/join/{token}/name', { params: visitor(token), body })),
  })
}

export function useAsk(token: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (body: { edition: AskEdition; name: string; message?: string }) =>
      unwrap(await api.POST('/join/{token}/requests', { params: visitor(token), body })),
    onSuccess: (v) => {
      keepCode(token, v.code)
      return qc.invalidateQueries({ queryKey: publicJoinQuery(token).queryKey })
    },
  })
}

/** Forgets the earlier request, to ask with another name. */
export function useAskAgain(token: string) {
  const qc = useQueryClient()
  return () => {
    keepCode(token, '')
    void qc.invalidateQueries({ queryKey: publicJoinQuery(token).queryKey })
  }
}

export function useHideMyself(token: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (hidden: boolean) =>
      unwrap(await api.PUT('/join/{token}/hidden', { params: visitor(token), body: { hidden } })),
    onSuccess: (v) => qc.setQueryData(publicJoinQuery(token).queryKey, v),
  })
}

export const joinRequestsQuery = (id: string) =>
  queryOptions({
    queryKey: ['instances', id, 'join-requests'],
    queryFn: async () => unwrap(await api.GET('/instances/{id}/join/requests', { params: { path: { id } } })),
    refetchInterval: 30_000,
  })

export function useAnswer(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async ({ request, approve }: { request: number; approve: boolean }) =>
      unwrap(
        await api.POST('/instances/{id}/join/requests/{request}', {
          params: { path: { id, request } },
          body: { approve },
        }),
      ),
    // The badges, the whitelist and the list itself all change.
    onSettled: () => qc.invalidateQueries({ queryKey: ['instances'] }),
  })
}

export const joinSiteQuery = queryOptions({
  queryKey: ['join-site'],
  queryFn: async () => unwrap(await api.GET('/network/join-site')),
  refetchInterval: (q) => (q.state.data?.state === 'working' ? 3000 : 60_000),
})

export function useJoinSite() {
  const qc = useQueryClient()
  const save = useMutation({
    mutationFn: async (body: { enabled: boolean; port: number; forward: boolean }) =>
      unwrap(await api.PUT('/network/join-site', { body })),
    onSuccess: (v) => {
      qc.setQueryData(joinSiteQuery.queryKey, v)
      void qc.invalidateQueries({ queryKey: networkSettingsQuery.queryKey })
    },
  })
  const check = useMutation({
    mutationFn: async (outside: boolean) =>
      unwrap(await api.POST('/network/join-site/check', { body: { outside } })).steps ?? [],
  })
  const firewall = useMutation({
    mutationFn: async () => unwrap(await api.POST('/network/join-site/firewall')),
  })
  return { save, check, firewall }
}

export const statsQuery = (id: string, season = 0) =>
  queryOptions({
    queryKey: ['instances', id, 'stats', season],
    queryFn: async () =>
      unwrap(await api.GET('/instances/{id}/stats', { params: { path: { id }, query: { season } } })),
    refetchInterval: 60_000,
  })

export const playerStatsQuery = (id: string, account: string, season = 0) =>
  queryOptions({
    queryKey: ['instances', id, 'stats', season, account],
    queryFn: async () =>
      unwrap(
        await api.GET('/instances/{id}/stats/players/{account}', {
          params: { path: { id, account }, query: { season } },
        }),
      ),
  })

export function useHidePlayer(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async ({ account, hidden }: { account: string; hidden: boolean }) =>
      unwrap(
        await api.PUT('/instances/{id}/stats/players/{account}/hidden', {
          params: { path: { id, account } },
          body: { hidden },
        }),
      ),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['instances', id, 'stats'] }),
  })
}
