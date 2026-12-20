// SPDX-License-Identifier: AGPL-3.0-or-later
// Game-specific pages: Bedrock players and packs, Assetto Corsa grid and
// content.
import { queryOptions, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'
import { templatesQuery, uploadFile, type Instance, type Template } from './instances'

export type AccessView = Schemas['AccessView']
export type AllowEntry = AccessView['allowlist'][number]
export type PermissionEntry = AccessView['permissions'][number]
export type Pack = Schemas['PackView']
export type Entry = Schemas['EntryView']
export type Car = Schemas['CarView']
export type Track = Schemas['TrackView']

/** The template of an instance, once templates have loaded. */
export function useInstanceTemplate(inst: Instance | undefined): Template | undefined {
  const { data } = useQuery(templatesQuery)
  return data?.find((t) => t.id === inst?.templateId)
}

export const accessQuery = (id: string) =>
  queryOptions({
    queryKey: ['instances', id, 'player-access'],
    queryFn: async () => unwrap(await api.GET('/instances/{id}/access', { params: { path: { id } } })),
  })

export function useSaveAllowlist(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (entries: AllowEntry[]) =>
      unwrap(
        await api.PUT('/instances/{id}/access/allowlist', {
          params: { path: { id } },
          body: { entries },
        }),
      ),
    onSuccess: (v) => qc.setQueryData(accessQuery(id).queryKey, v),
  })
}

export function useSavePermissions(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (entries: PermissionEntry[]) =>
      unwrap(
        await api.PUT('/instances/{id}/access/permissions', {
          params: { path: { id } },
          body: { entries },
        }),
      ),
    onSuccess: (v) => qc.setQueryData(accessQuery(id).queryKey, v),
  })
}

export const packsQuery = (id: string) =>
  queryOptions({
    queryKey: ['instances', id, 'packs'],
    queryFn: async () => unwrap(await api.GET('/instances/{id}/packs', { params: { path: { id } } })).packs,
  })

/** Uploads a file to the server's uploads folder and returns its path. */
async function stage(id: string, file: File, onProgress?: (sent: number) => void): Promise<string> {
  const safe = file.name.replace(/[^A-Za-z0-9._-]+/g, '_').slice(-80) || 'upload'
  const path = `.hearthkeep/uploads/${Date.now()}-${safe}`
  await uploadFile(id, path, file, onProgress)
  return path
}

export function useInstallPacks(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async ({
      file,
      attach,
      onProgress,
    }: {
      file: File
      attach: boolean
      onProgress?: (n: number) => void
    }) => {
      const path = await stage(id, file, onProgress)
      return unwrap(
        await api.POST('/instances/{id}/packs', {
          params: { path: { id } },
          body: { path, attach },
        }),
      ).packs
    },
    onSettled: () => qc.invalidateQueries({ queryKey: packsQuery(id).queryKey }),
  })
}

export function usePackOps(id: string) {
  const qc = useQueryClient()
  const refresh = () => qc.invalidateQueries({ queryKey: packsQuery(id).queryKey })
  const attach = useMutation({
    mutationFn: async ({ pack, attached }: { pack: string; attached: boolean }) =>
      unwrap(
        await api.PUT('/instances/{id}/packs/{pack}/attached', {
          params: { path: { id, pack } },
          body: { attached },
        }),
      ),
    onSettled: refresh,
  })
  const remove = useMutation({
    mutationFn: async (pack: string) =>
      unwrap(
        await api.DELETE('/instances/{id}/packs/{pack}', {
          params: { path: { id, pack } },
        }),
      ),
    onSettled: refresh,
  })
  return { attach, remove }
}

export const entryListQuery = (id: string) =>
  queryOptions({
    queryKey: ['instances', id, 'entry-list'],
    queryFn: async () =>
      unwrap(
        await api.GET('/instances/{id}/entry-list', {
          params: { path: { id } },
        }),
      ).entries,
  })

export function useSaveEntryList(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (entries: Entry[]) =>
      unwrap(
        await api.PUT('/instances/{id}/entry-list', {
          params: { path: { id } },
          body: { entries },
        }),
      ).entries,
    onSuccess: (v) => qc.setQueryData(entryListQuery(id).queryKey, v),
  })
}

export const contentQuery = (id: string) =>
  queryOptions({
    queryKey: ['instances', id, 'content'],
    queryFn: async () => unwrap(await api.GET('/instances/{id}/content', { params: { path: { id } } })),
  })

export function useInstallContent(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async ({ file, onProgress }: { file: File; onProgress?: (n: number) => void }) => {
      const path = await stage(id, file, onProgress)
      return unwrap(
        await api.POST('/instances/{id}/content', {
          params: { path: { id } },
          body: { path },
        }),
      )
    },
    onSettled: () => qc.invalidateQueries({ queryKey: contentQuery(id).queryKey }),
  })
}
