// SPDX-License-Identifier: AGPL-3.0-or-later
import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'

export type Gamerule = Schemas['GameruleView']
export type GameruleSet = Schemas['GameruleSetView']
export type GameruleChange = Schemas['GameruleChange']

export const gamerulesQuery = (id: string) =>
  queryOptions({
    queryKey: ['instances', id, 'gamerules'],
    queryFn: async () => unwrap(await api.GET('/instances/{id}/gamerules', { params: { path: { id } } })),
  })

export function useSetGamerules(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (changes: GameruleChange[]) =>
      unwrap(await api.PUT('/instances/{id}/gamerules', { params: { path: { id } }, body: { changes } })),
    onSuccess: (data) => qc.setQueryData(gamerulesQuery(id).queryKey, data),
    // Some of the changes may have worked.
    onError: () => void qc.invalidateQueries({ queryKey: gamerulesQuery(id).queryKey }),
  })
}
