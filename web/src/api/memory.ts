// SPDX-License-Identifier: AGPL-3.0-or-later
import { keepPreviousData, queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'

export type MemoryAdvice = Schemas['MemoryAdviceView']
export type Shelf = Schemas['ShelfView']
export type ShelfServer = Schemas['ShelfServer']

/** How much memory a server really needs, and what the panel suggests. */
export const memoryAdviceQuery = (id: string) =>
  queryOptions({
    queryKey: ['instances', id, 'memory-advice'],
    queryFn: async () =>
      unwrap(await api.GET('/instances/{id}/memory-advice', { params: { path: { id } } })).advice ?? null,
    refetchInterval: 60_000,
  })

/** Servers with a suggestion this user may follow. */
export const memoryHintsQuery = queryOptions({
  queryKey: ['memory-hints'],
  queryFn: async () => unwrap(await api.GET('/memory-advice')).hints,
  refetchInterval: 5 * 60_000,
})

export function useAnswerMemoryAdvice(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (body: { do: 'apply' | 'undo' | 'keep'; toMiB?: number }) =>
      unwrap(await api.POST('/instances/{id}/memory-advice', { params: { path: { id } }, body })).advice ?? null,
    onSuccess: (v) => {
      qc.setQueryData(memoryAdviceQuery(id).queryKey, v)
      void qc.invalidateQueries({ queryKey: ['instances', id], predicate: (q) => q.queryKey[2] !== 'memory-advice' })
      void qc.invalidateQueries({ queryKey: memoryHintsQuery.queryKey })
      void qc.invalidateQueries({ queryKey: ['shelf'] })
    },
    onError: () => qc.invalidateQueries({ queryKey: memoryAdviceQuery(id).queryKey }),
  })
}

/** What fits together; null asks about the servers that run now. Admins only. */
export const shelfQuery = (servers: string[] | null) =>
  queryOptions({
    queryKey: ['shelf', servers],
    queryFn: async () =>
      unwrap(
        await api.GET('/memory/shelf', {
          params: { query: servers ? { servers, choose: true } : {} },
          querySerializer: { array: { style: 'form', explode: false } },
        }),
      ),
    placeholderData: keepPreviousData,
    refetchInterval: 15_000,
  })
