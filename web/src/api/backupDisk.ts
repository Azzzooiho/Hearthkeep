// SPDX-License-Identifier: AGPL-3.0-or-later
import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'

export type BackupDisk = Schemas['BackupDiskView']
export type CopiedServer = Schemas['CopiedServerView']

export const backupDiskQuery = queryOptions({
  queryKey: ['backup-disk'],
  queryFn: async () => unwrap(await api.GET('/backup-disk')),
  // Quick while something is being copied.
  refetchInterval: (q) => (q.state.data?.copying || q.state.data?.waiting ? 3_000 : 30_000),
})

export function useBackupDisk() {
  const qc = useQueryClient()
  const show = (v: BackupDisk) => {
    qc.setQueryData(backupDiskQuery.queryKey, v)
    void qc.invalidateQueries({ queryKey: ['instances'] })
  }
  return {
    check: useMutation({ mutationFn: async () => unwrap(await api.POST('/backup-disk/check')), onSuccess: show }),
    save: useMutation({
      mutationFn: async (body: Pick<BackupDisk, 'enabled' | 'retention'>) =>
        unwrap(await api.PUT('/backup-disk', { body })),
      onSuccess: show,
    }),
    bringBack: useMutation({
      mutationFn: async (v: { id: string; acceptEula: boolean }) =>
        unwrap(
          await api.POST('/backup-disk/servers/{id}', {
            params: { path: { id: v.id } },
            body: { acceptEula: v.acceptEula },
          }),
        ),
      onSuccess: () => {
        void qc.invalidateQueries({ queryKey: ['instances'] })
        void qc.invalidateQueries({ queryKey: backupDiskQuery.queryKey })
      },
    }),
    remove: useMutation({
      mutationFn: async (id: string) => {
        const res = await api.DELETE('/backup-disk/servers/{id}', { params: { path: { id } } })
        if (!res.response.ok) unwrap(res)
      },
      onSuccess: () => qc.invalidateQueries({ queryKey: backupDiskQuery.queryKey }),
    }),
  }
}
