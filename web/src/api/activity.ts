// SPDX-License-Identifier: AGPL-3.0-or-later
import { infiniteQueryOptions, queryOptions } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'

export type Activity = Schemas['ActivityView']

/** What happened, on one server or on all that the user can see. */
export const activityQuery = (instance?: string) =>
  infiniteQueryOptions({
    queryKey: ['activity', instance ?? ''],
    queryFn: async ({ pageParam }) =>
      unwrap(
        await api.GET('/activity', { params: { query: { instance, before: pageParam || undefined, limit: 20 } } }),
      ),
    initialPageParam: 0,
    getNextPageParam: (last) => last.next || undefined,
    refetchInterval: (q) => ((q.state.data?.pages.length ?? 0) > 1 ? false : 30_000),
  })

export const fileSearchQuery = (q: string) =>
  queryOptions({
    queryKey: ['search', 'files', q],
    queryFn: async ({ signal }) => unwrap(await api.GET('/search/files', { params: { query: { q } }, signal })).files,
    enabled: q.length >= 2,
    staleTime: 30_000,
    retry: false,
  })
