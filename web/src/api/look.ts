// SPDX-License-Identifier: AGPL-3.0-or-later
import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'
import { instanceQuery } from './instances'

export const serverListQuery = (id: string) =>
  queryOptions({
    queryKey: ['instances', id, 'server-list'],
    queryFn: async () => unwrap(await api.GET('/instances/{id}/look/server-list', { params: { path: { id } } })),
    staleTime: 0,
  })

export function useSetLook(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (body: Schemas['LookInputBody']) =>
      unwrap(await api.PUT('/instances/{id}/look', { params: { path: { id } }, body })),
    onSuccess: (look) => {
      qc.setQueryData(instanceQuery(id).queryKey, (old) => old && { ...old, look })
      void qc.invalidateQueries({ queryKey: ['instances'] })
    },
  })
}
