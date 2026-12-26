// SPDX-License-Identifier: AGPL-3.0-or-later
import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap } from './client'

/** The machine's compressed memory; admins only. */
export const machineMemoryQuery = queryOptions({
  queryKey: ['machine-memory'],
  queryFn: async () => unwrap(await api.GET('/system/compressed-memory')),
  refetchInterval: 30_000,
})

export function useSetMachineMemory() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (on: boolean) => unwrap(await api.PUT('/system/compressed-memory', { body: { on } })),
    onSuccess: (v) => {
      qc.setQueryData(machineMemoryQuery.queryKey, v)
      // Servers show how much is squeezed.
      void qc.invalidateQueries({ queryKey: ['instances'] })
    },
    onError: () => qc.invalidateQueries({ queryKey: machineMemoryQuery.queryKey }),
  })
}
