// SPDX-License-Identifier: AGPL-3.0-or-later
// Mods and plugins from Modrinth, Hangar and CurseForge.
import { keepPreviousData, queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'
import { t } from '../lib/i18n'

export type Mod = Schemas['ModView']
export type ModProject = Schemas['Project']
export type ModVersion = Schemas['Version']
export type ModUpdate = Schemas['ModUpdateView']
export type ModSource = 'modrinth' | 'hangar' | 'curseforge'

export const sourceNames: Record<string, string> = {
  modrinth: t('mods:modrinth'),
  hangar: t('mods:hangar'),
  curseforge: 'CurseForge',
}

export const modsQuery = (id: string) =>
  queryOptions({
    queryKey: ['instances', id, 'mods'],
    queryFn: async () => unwrap(await api.GET('/instances/{id}/mods', { params: { path: { id } } })),
  })

export const modSearchQuery = (id: string, source: string, query: string, offset = 0) =>
  queryOptions({
    queryKey: ['instances', id, 'mods', 'search', source, query, offset],
    queryFn: async () =>
      unwrap(
        await api.GET('/instances/{id}/mods/search', {
          params: { path: { id }, query: { source: source as ModSource, query, offset, limit: 20 } },
        }),
      ),
    enabled: !!source,
    placeholderData: keepPreviousData,
    staleTime: 60_000,
  })

export const modVersionsQuery = (id: string, source: string, project: string) =>
  queryOptions({
    queryKey: ['instances', id, 'mods', 'versions', source, project],
    queryFn: async () =>
      unwrap(
        await api.GET('/instances/{id}/mods/versions', {
          params: { path: { id }, query: { source: source as ModSource, project } },
        }),
      ).versions,
    enabled: !!project,
    staleTime: 60_000,
  })

export const modUpdatesQuery = (id: string) =>
  queryOptions({
    queryKey: ['instances', id, 'mods', 'updates'],
    queryFn: async () => unwrap(await api.GET('/instances/{id}/mods/updates', { params: { path: { id } } })),
    // The panel remembers the answer too, so this is cheap.
    staleTime: 30 * 60_000,
    retry: false,
  })

/** Updates that can be installed now. */
export const readyUpdates = (list?: ModUpdate[]) => (list ?? []).filter((u) => u.latest && !u.latest.unavailable)

export function useModOps(id: string) {
  const qc = useQueryClient()
  const refresh = () => qc.invalidateQueries({ queryKey: modsQuery(id).queryKey })
  const install = useMutation({
    mutationFn: async (body: { source: ModSource; projectId: string; versionId?: string }) =>
      unwrap(await api.POST('/instances/{id}/mods', { params: { path: { id } }, body })).installed,
    onSettled: refresh,
  })
  const setEnabled = useMutation({
    mutationFn: async ({ file, enabled }: { file: string; enabled: boolean }) =>
      unwrap(
        await api.PUT('/instances/{id}/mods/{file}/enabled', {
          params: { path: { id, file } },
          body: { enabled },
        }),
      ),
    onSettled: refresh,
  })
  const remove = useMutation({
    mutationFn: async (file: string) =>
      unwrap(await api.DELETE('/instances/{id}/mods/{file}', { params: { path: { id, file } } })),
    onSettled: refresh,
  })
  const update = useMutation({
    mutationFn: async (file: string) =>
      unwrap(await api.POST('/instances/{id}/mods/{file}/update', { params: { path: { id, file } } })),
    onSettled: () => {
      refresh()
      qc.invalidateQueries({ queryKey: modUpdatesQuery(id).queryKey })
    },
  })
  const check = useMutation({
    mutationFn: async () =>
      unwrap(await api.GET('/instances/{id}/mods/updates', { params: { path: { id }, query: { refresh: true } } })),
    onSuccess: (r) => qc.setQueryData(modUpdatesQuery(id).queryKey, r),
  })
  const updateAll = useMutation({
    mutationFn: async () => unwrap(await api.POST('/instances/{id}/mods/updates', { params: { path: { id } } })),
    onSettled: () => {
      refresh()
      qc.invalidateQueries({ queryKey: modUpdatesQuery(id).queryKey })
    },
  })
  return { install, setEnabled, remove, update, check, updateAll }
}

export const integrationsQuery = queryOptions({
  queryKey: ['integrations'],
  queryFn: async () => unwrap(await api.GET('/integrations')),
})

export function useCurseForgeKey() {
  const qc = useQueryClient()
  const refresh = () => qc.invalidateQueries({ queryKey: integrationsQuery.queryKey })
  const save = useMutation({
    mutationFn: async (key: string) => unwrap(await api.PUT('/integrations/curseforge-key', { body: { key } })),
    onSettled: refresh,
  })
  const clear = useMutation({
    mutationFn: async () => unwrap(await api.DELETE('/integrations/curseforge-key')),
    onSettled: refresh,
  })
  return { save, clear }
}

/** Names of CurseForge projects, for ARK mod lists. */
export const curseForgeNamesQuery = (ids: string[]) =>
  queryOptions({
    queryKey: ['curseforge', 'mods', ids.join(',')],
    queryFn: async () =>
      unwrap(await api.GET('/curseforge/mods', { params: { query: { ids: ids.join(',') } } })).projects,
    enabled: ids.length > 0,
    staleTime: 10 * 60_000,
    retry: false,
  })
