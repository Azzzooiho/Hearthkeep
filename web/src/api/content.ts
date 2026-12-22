// SPDX-License-Identifier: AGPL-3.0-or-later
// File history, worlds and presets.
import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'
import { sendChunks } from './instances'

export type FileVersion = Schemas['FileVersionView']
export type World = Schemas['WorldView']
export type Preset = Schemas['PresetView']

export const historyQuery = (id: string, path: string) =>
  queryOptions({
    queryKey: ['instances', id, 'history', path],
    queryFn: async () =>
      unwrap(await api.GET('/instances/{id}/history', { params: { path: { id }, query: { path } } })).versions,
    enabled: !!path,
    refetchOnMount: 'always',
  })

export const versionChangesQuery = (id: string, version: number) =>
  queryOptions({
    queryKey: ['instances', id, 'version', version],
    queryFn: async () =>
      unwrap(await api.GET('/instances/{id}/history/{version}', { params: { path: { id, version } } })).lines,
  })

export function useRestoreVersion(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (version: number) =>
      unwrap(await api.POST('/instances/{id}/history/{version}/restore', { params: { path: { id, version } } })),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['instances', id] }),
  })
}

export const worldsQuery = (id: string) =>
  queryOptions({
    queryKey: ['instances', id, 'worlds'],
    queryFn: async () => unwrap(await api.GET('/instances/{id}/worlds', { params: { path: { id } } })).worlds,
  })

export function useWorldOps(id: string) {
  const qc = useQueryClient()
  const p = { params: { path: { id } } }
  return {
    check: useMutation({
      mutationFn: async (name: string) =>
        unwrap(await api.POST('/instances/{id}/worlds/check', { ...p, body: { name } })).worlds,
    }),
    add: useMutation({
      mutationFn: async (body: { folder: string; acceptNewer?: boolean }) =>
        unwrap(await api.POST('/instances/{id}/worlds/import', { ...p, body })),
      onSuccess: () => qc.invalidateQueries({ queryKey: ['instances', id] }),
    }),
    discard: useMutation({
      mutationFn: async () => unwrap(await api.DELETE('/instances/{id}/worlds/upload', p)),
    }),
  }
}

export const uploadWorld = (id: string, file: File, onProgress?: (sent: number) => void, signal?: AbortSignal) =>
  sendChunks(`/instances/${encodeURIComponent(id)}/worlds/upload`, { name: file.name }, file, onProgress, signal)

export const worldUrl = (id: string, folder: string) =>
  `/api/v1/instances/${encodeURIComponent(id)}/worlds/download?${new URLSearchParams({ folder })}`

export const presetsQuery = queryOptions({
  queryKey: ['presets'],
  queryFn: async () => unwrap(await api.GET('/presets')).presets,
})

export function usePresetOps() {
  const qc = useQueryClient()
  const onSuccess = () => qc.invalidateQueries({ queryKey: presetsQuery.queryKey })
  return {
    save: useMutation({
      mutationFn: async ({ id, ...body }: { id: string; name: string; replace?: boolean }) =>
        unwrap(await api.POST('/instances/{id}/presets', { params: { path: { id } }, body })),
      onSuccess,
    }),
    remove: useMutation({
      mutationFn: async (preset: number) =>
        unwrap(await api.DELETE('/presets/{preset}', { params: { path: { preset } } })),
      onSuccess,
    }),
  }
}
