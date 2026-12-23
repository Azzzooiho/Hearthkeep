// SPDX-License-Identifier: AGPL-3.0-or-later
// Modpacks from Modrinth, CurseForge or a file.
import { keepPreviousData, queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'
import { putChunk, UPLOAD_CHUNK } from './instances'

export type ModpackHit = Schemas['ModpackHitView']
export type ModpackLeft = Schemas['ModpackLeftView']
export type ModpackChoice = Schemas['ModpackChoice']
export type ModpackPreview = Schemas['ModpackPreviewView']
export type ModpackChange = Schemas['ModpackChange']
export type PackSite = 'modrinth' | 'curseforge'

export const modpackSearchQuery = (source: PackSite, query: string, offset: number) =>
  queryOptions({
    queryKey: ['modpacks', 'search', source, query, offset],
    queryFn: async () =>
      unwrap(await api.GET('/modpacks', { params: { query: { source, query, offset, limit: 20 } } })),
    placeholderData: keepPreviousData,
    staleTime: 60_000,
    retry: false,
  })

export const modpackVersionsQuery = (source: PackSite, project: string) =>
  queryOptions({
    queryKey: ['modpacks', 'versions', source, project],
    queryFn: async () =>
      unwrap(await api.GET('/modpacks/{source}/{project}/versions', { params: { path: { source, project } } }))
        .versions,
    enabled: !!project,
    staleTime: 60_000,
  })

export const modpackPreviewQuery = (pack: ModpackChoice | undefined) =>
  queryOptions({
    queryKey: ['modpacks', 'preview', pack],
    queryFn: async () => unwrap(await api.POST('/modpacks/preview', { body: pack as ModpackChoice })),
    enabled: !!pack,
    staleTime: 60_000,
    retry: false,
  })

export const instanceModpackQuery = (id: string) =>
  queryOptions({
    queryKey: ['instances', id, 'modpack'],
    queryFn: async () => unwrap(await api.GET('/instances/{id}/modpack', { params: { path: { id } } })),
    staleTime: 60_000,
    retry: false,
  })

export const modpackCheckQuery = (id: string, pack: ModpackChoice) =>
  queryOptions({
    queryKey: ['instances', id, 'modpack', 'check', pack],
    queryFn: async () =>
      unwrap(await api.POST('/instances/{id}/modpack/check', { params: { path: { id } }, body: pack })),
    staleTime: 0,
    gcTime: 0,
    retry: false,
  })

export function useUpdateModpack(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (body: { pack: ModpackChoice; confirm: string; take: string[] }) =>
      unwrap(await api.POST('/instances/{id}/modpack', { params: { path: { id } }, body })),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['instances'] }),
  })
}

/** Sends a pack file to the panel and returns the choice that names it. */
export function useUploadModpack(onProgress: (percent: number) => void) {
  return useMutation({
    mutationFn: async (file: File): Promise<ModpackChoice> => {
      let upload = ''
      let offset = 0
      do {
        const chunk = file.slice(offset, offset + UPLOAD_CHUNK)
        const res = await putChunk('/modpacks/upload', { upload, offset: String(offset) }, chunk)
        upload = ((await res.json()) as { upload: string }).upload
        offset += chunk.size
        onProgress(file.size ? Math.round((offset / file.size) * 100) : 100)
      } while (offset < file.size)
      return { source: 'upload', upload }
    },
  })
}
