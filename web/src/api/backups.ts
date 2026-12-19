// SPDX-License-Identifier: AGPL-3.0-or-later
import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'
import { instanceQuery } from './instances'

export type Backup = Schemas['BackupView']
export type Retention = Schemas['RetentionView']

/** Poll quickly while a backup runs, slowly otherwise. */
export const backupsQuery = (id: string) =>
  queryOptions({
    queryKey: ['instances', id, 'backups'],
    queryFn: async () => unwrap(await api.GET('/instances/{id}/backups', { params: { path: { id } } })),
    refetchInterval: (q) => (q.state.data?.backups.some((b) => b.status === 'running') ? 2_000 : 15_000),
  })

export function backupDownloadUrl(id: string, backupId: string): string {
  return `/api/v1/instances/${encodeURIComponent(id)}/backups/${encodeURIComponent(backupId)}/download`
}

export function useBackupOps(id: string) {
  const qc = useQueryClient()
  const refresh = () => {
    void qc.invalidateQueries({ queryKey: ['instances', id, 'backups'] })
    void qc.invalidateQueries({ queryKey: instanceQuery(id).queryKey, exact: true })
  }
  return {
    create: useMutation({
      mutationFn: async (note: string) =>
        unwrap(await api.POST('/instances/{id}/backups', { params: { path: { id } }, body: { note } })),
      onSuccess: refresh,
    }),
    restore: useMutation({
      mutationFn: async (v: { backupId: string; safetyBackup: boolean }) =>
        unwrap(
          await api.POST('/instances/{id}/backups/{backupId}/restore', {
            params: { path: { id, backupId: v.backupId } },
            body: { safetyBackup: v.safetyBackup },
          }),
        ),
      onSuccess: (inst) => {
        qc.setQueryData(instanceQuery(id).queryKey, inst)
        refresh()
      },
    }),
    pin: useMutation({
      mutationFn: async (v: { backupId: string; pinned: boolean }) =>
        unwrap(
          await api.PATCH('/instances/{id}/backups/{backupId}', {
            params: { path: { id, backupId: v.backupId } },
            body: { pinned: v.pinned },
          }),
        ),
      onSuccess: refresh,
    }),
    remove: useMutation({
      mutationFn: async (backupId: string) => {
        const res = await api.DELETE('/instances/{id}/backups/{backupId}', { params: { path: { id, backupId } } })
        if (!res.response.ok) unwrap(res)
      },
      onSuccess: refresh,
    }),
    retention: useMutation({
      mutationFn: async (body: Retention) =>
        unwrap(await api.PUT('/instances/{id}/backups/retention', { params: { path: { id } }, body })),
      onSuccess: (data) => qc.setQueryData(backupsQuery(id).queryKey, data),
    }),
  }
}
