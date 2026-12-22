// SPDX-License-Identifier: AGPL-3.0-or-later
import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'
import { instanceQuery, instancesQuery } from './instances'

export type Maintenance = Schemas['MaintenanceView']

export const maintenanceQuery = queryOptions({
  queryKey: ['system', 'maintenance'],
  queryFn: async () => unwrap(await api.GET('/system/maintenance')),
  refetchInterval: 30_000,
})

export function useSetMaintenance() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (on: boolean) => unwrap(await api.PUT('/system/maintenance', { body: { on } })),
    onSuccess: (m) => qc.setQueryData(maintenanceQuery.queryKey, m),
  })
}

export function useSetInstanceMaintenance(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (on: boolean) =>
      unwrap(await api.PUT('/instances/{id}/maintenance', { params: { path: { id } }, body: { on } })),
    onSuccess: (inst) => {
      qc.setQueryData(instanceQuery(id).queryKey, inst)
      void qc.invalidateQueries({ queryKey: instancesQuery.queryKey, exact: true })
    },
  })
}
