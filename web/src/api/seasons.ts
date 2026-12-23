// SPDX-License-Identifier: AGPL-3.0-or-later
// Seasons, shared memories and the year together.
import { infiniteQueryOptions, queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'
import { putChunk } from './instances'

export type Seasons = Schemas['SeasonsView']
export type SeasonDetail = Schemas['SeasonDetail']
export type SeasonCarry = Schemas['SeasonCarry']
export type SeasonItem = Schemas['SeasonItem']
export type Memory = Schemas['MemoryEntry']
export type Recap = Schemas['RecapView']

const path = (id: string) => ({ path: { id } })

export const seasonsQuery = (id: string) =>
  queryOptions({
    queryKey: ['instances', id, 'seasons'],
    queryFn: async () => unwrap(await api.GET('/instances/{id}/seasons', { params: path(id) })),
    refetchInterval: (q) => (q.state.data?.step ? 2000 : 60_000),
  })

/** What a new season would take away. Changes nothing. */
export const seasonPreviewQuery = (id: string, carry: SeasonCarry) =>
  queryOptions({
    queryKey: ['instances', id, 'season-preview', carry],
    queryFn: async () => unwrap(await api.POST('/instances/{id}/seasons/preview', { params: path(id), body: carry })),
    staleTime: 0,
    gcTime: 0,
    retry: false,
  })

export function useSeasons(id: string) {
  const qc = useQueryClient()
  const onSuccess = (v: Seasons) => {
    qc.setQueryData(seasonsQuery(id).queryKey, v)
    void qc.invalidateQueries({ queryKey: ['instances'] })
  }
  const start = useMutation({
    mutationFn: async (body: { name: string; seed: string; carry: SeasonCarry; confirm: string }) =>
      unwrap(await api.POST('/instances/{id}/seasons', { params: path(id), body })),
    onSuccess,
  })
  const rename = useMutation({
    mutationFn: async ({ season, name }: { season: number; name: string }) =>
      unwrap(await api.PUT('/instances/{id}/seasons/{season}', { params: { path: { id, season } }, body: { name } })),
    onSuccess,
  })
  const dropArchive = useMutation({
    mutationFn: async (season: number) =>
      unwrap(await api.DELETE('/instances/{id}/seasons/{season}/archive', { params: { path: { id, season } } })),
    onSuccess,
  })
  return { start, rename, dropArchive }
}

export const seasonArchiveUrl = (id: string, season: number) =>
  `/api/v1/instances/${encodeURIComponent(id)}/seasons/${season}/archive`

export const memoriesQuery = (instance = '', season = 0) =>
  infiniteQueryOptions({
    queryKey: ['memories', instance, season],
    queryFn: async ({ pageParam }) =>
      unwrap(await api.GET('/memories', { params: { query: { instance, season, before: pageParam } } })),
    initialPageParam: '',
    getNextPageParam: (last) => last.next || undefined,
  })

export const recapQuery = (year = 0) =>
  queryOptions({
    queryKey: ['recap', year],
    queryFn: async () => unwrap(await api.GET('/recap', { params: { query: { year } } })),
  })

export const photoUrl = (m: Memory) =>
  `/api/v1/instances/${encodeURIComponent(m.instanceId)}/memories/${m.id}/photo?v=${m.photo}`

export interface MemoryDraft {
  instance: string
  /** 0 for a new one. */
  id: number
  title: string
  text: string
  at?: string
  hidden: boolean
}

export function useMemories() {
  const qc = useQueryClient()
  const onSettled = () => {
    void qc.invalidateQueries({ queryKey: ['memories'] })
    void qc.invalidateQueries({ queryKey: ['recap'] })
  }
  const save = useMutation({
    mutationFn: async (d: MemoryDraft) =>
      unwrap(
        d.id
          ? await api.PUT('/instances/{id}/memories/{memory}', {
              params: { path: { id: d.instance, memory: d.id } },
              body: { title: d.title, text: d.text, at: d.at, hidden: d.hidden },
            })
          : await api.POST('/instances/{id}/memories', {
              params: path(d.instance),
              body: { title: d.title, text: d.text, at: d.at },
            }),
      ),
    onSettled,
  })
  const photo = useMutation({
    mutationFn: async ({ instance, id, file }: { instance: string; id: number; file: File | null }) => {
      if (file) await putChunk(`/instances/${encodeURIComponent(instance)}/memories/${id}/photo`, {}, file)
      else
        unwrap(
          await api.DELETE('/instances/{id}/memories/{memory}/photo', {
            params: { path: { id: instance, memory: id } },
          }),
        )
    },
    onSettled,
  })
  const remove = useMutation({
    mutationFn: async (m: Memory) =>
      unwrap(
        await api.DELETE('/instances/{id}/memories/{memory}', {
          params: { path: { id: m.instanceId, memory: m.id } },
        }),
      ),
    onSettled,
  })
  return { save, photo, remove }
}
