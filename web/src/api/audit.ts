// SPDX-License-Identifier: AGPL-3.0-or-later
import { infiniteQueryOptions } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'

export type AuditEntry = Schemas['AuditView']

export const auditQuery = (filter: { username: string; action: string }) =>
  infiniteQueryOptions({
    queryKey: ['audit', filter],
    queryFn: async ({ pageParam }) =>
      unwrap(
        await api.GET('/audit', {
          params: {
            query: {
              username: filter.username || undefined,
              action: filter.action || undefined,
              before: pageParam || undefined,
              limit: 50,
            },
          },
        }),
      ),
    initialPageParam: 0,
    getNextPageParam: (last) => last.next || undefined,
  })
