// SPDX-License-Identifier: AGPL-3.0-or-later
import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { gameWords } from '../lib/games'
import { api, unwrap, type Schemas } from './client'
import { modsQuery } from './mods'

export type Bundle = Schemas['BundleView']
export type BundlePlugin = Schemas['BundlePluginView']

export const bundlesQuery = (id: string) =>
  queryOptions({
    queryKey: ['instances', id, 'bundles'],
    queryFn: async () =>
      gameWords(unwrap(await api.GET('/instances/{id}/bundles', { params: { path: { id } } })).bundles),
    staleTime: 5 * 60_000,
  })

export function useBundleOps(id: string) {
  const qc = useQueryClient()
  const onSettled = () => {
    void qc.invalidateQueries({ queryKey: bundlesQuery(id).queryKey })
    void qc.invalidateQueries({ queryKey: modsQuery(id).queryKey })
  }
  const install = useMutation({
    mutationFn: async ({ bundle, projects }: { bundle: string; projects: string[] }) =>
      unwrap(
        await api.POST('/instances/{id}/bundles/{bundle}', { params: { path: { id, bundle } }, body: { projects } }),
      ).names,
    onSettled,
  })
  const remove = useMutation({
    mutationFn: async ({ bundle, deleteData }: { bundle: string; deleteData: boolean }) =>
      unwrap(
        await api.DELETE('/instances/{id}/bundles/{bundle}', {
          params: { path: { id, bundle }, query: { deleteData } },
        }),
      ).names,
    onSettled,
  })
  return { install, remove }
}
