// SPDX-License-Identifier: AGPL-3.0-or-later
import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'

export type Crops = Schemas['CropsView']
export type CropSettings = Pick<Crops, 'enabled' | 'maxHours' | 'percent' | 'off'>

export const cropsQuery = (id: string) =>
  queryOptions({
    queryKey: ['instances', id, 'crops'],
    queryFn: async () => unwrap(await api.GET('/instances/{id}/crops', { params: { path: { id } } })),
  })

export function useSetCrops(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (body: CropSettings) =>
      unwrap(await api.PUT('/instances/{id}/crops', { params: { path: { id } }, body })),
    onSuccess: (data) => {
      qc.setQueryData(cropsQuery(id).queryKey, data)
      void qc.invalidateQueries({ queryKey: ['instances', id, 'mods'] })
    },
  })
}
