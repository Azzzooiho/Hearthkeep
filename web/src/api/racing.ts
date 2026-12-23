// SPDX-License-Identifier: AGPL-3.0-or-later
// Race weekends, results and championships.
import { keepPreviousData, queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'
import { putChunk } from './instances'

export type WeekendInfo = Schemas['WeekendView']
export type Plan = Schemas['WeekendPlan']
export type Seat = Schemas['EntryView']
export type WeekendField = Schemas['WeekendField']
export type Issue = Schemas['WeekendIssue']
export type SavedWeekend = Schemas['SavedWeekendView']
export type RaceSummary = Schemas['RaceSummary']
export type Race = Schemas['RaceView']
export type RaceRow = Schemas['RaceRow']
export type RacePerson = Schemas['RacePerson']
export type RaceRecord = Schemas['RaceRecordView']
export type ChampionshipPlan = Schemas['ChampionshipPlan']
export type Standing = Schemas['StandingView']
export type Points = Schemas['Points']

const key = (id: string, ...rest: (string | number)[]) => ['instances', id, ...rest]
const path = (id: string) => ({ params: { path: { id } } })

export const weekendQuery = (id: string) =>
  queryOptions({
    queryKey: key(id, 'weekend'),
    queryFn: async () => unwrap(await api.GET('/instances/{id}/race-weekend', path(id))),
    // The plan is being edited: do not swap it under people's hands.
    staleTime: Infinity,
    gcTime: 0,
  })

export const weekendCheckQuery = (id: string, plan: Plan) =>
  queryOptions({
    queryKey: key(id, 'weekend-check', JSON.stringify(plan)),
    queryFn: async () => unwrap(await api.POST('/instances/{id}/race-weekend/check', { ...path(id), body: plan })),
    placeholderData: keepPreviousData,
    gcTime: 10_000,
  })

export function useApplyWeekend(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (body: { weekend: Plan; restart: boolean }) =>
      unwrap(await api.PUT('/instances/{id}/race-weekend', { ...path(id), body })),
    onSuccess: () =>
      qc.invalidateQueries({
        queryKey: key(id),
        predicate: (q) => !String(q.queryKey[2]).startsWith('weekend'),
      }),
  })
}

export function useSaveWeekend(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (body: { name: string; preset: boolean; plan: Plan }) =>
      unwrap(await api.POST('/instances/{id}/race-weekend/saved', { ...path(id), body })).saved,
    onSuccess: (saved) => qc.setQueryData(weekendQuery(id).queryKey, (v) => v && { ...v, saved }),
  })
}

export function useDeleteWeekend(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (weekend: number) =>
      unwrap(await api.DELETE('/instances/{id}/race-weekend/saved/{weekend}', { params: { path: { id, weekend } } })),
    onSuccess: (_, weekend) =>
      qc.setQueryData(weekendQuery(id).queryKey, (v) => v && { ...v, saved: v.saved.filter((s) => s.id !== weekend) }),
  })
}

export type RaceKind = 'practice' | 'qualify' | 'race'

export const racesQuery = (id: string, kind?: RaceKind, limit = 30) =>
  queryOptions({
    queryKey: key(id, 'races', kind ?? '', limit),
    queryFn: async () =>
      unwrap(await api.GET('/instances/{id}/races', { params: { path: { id }, query: { kind, limit } } })),
    placeholderData: keepPreviousData,
    refetchInterval: 60_000,
  })

export const raceQuery = (id: string, race: number) =>
  queryOptions({
    queryKey: key(id, 'races', 'one', race),
    queryFn: async () => unwrap(await api.GET('/instances/{id}/races/{race}', { params: { path: { id, race } } })),
  })

export const recordsQuery = (id: string) =>
  queryOptions({
    queryKey: key(id, 'races', 'records'),
    queryFn: async () => unwrap(await api.GET('/instances/{id}/race-records', path(id))).records,
  })

/** Results, records and standings are all counted from the same races. */
function useRacesChanged(id: string) {
  const qc = useQueryClient()
  return () => {
    void qc.invalidateQueries({ queryKey: key(id, 'races') })
    void qc.invalidateQueries({ queryKey: key(id, 'championships') })
  }
}

export function useUploadRace(id: string) {
  const changed = useRacesChanged(id)
  return useMutation({
    mutationFn: async (file: File) => {
      const res = await putChunk(`/instances/${encodeURIComponent(id)}/races/upload`, { name: file.name }, file)
      return (await res.json()) as { id: number; added: boolean }
    },
    onSuccess: changed,
  })
}

export function useDeleteRace(id: string) {
  const changed = useRacesChanged(id)
  return useMutation({
    mutationFn: async (race: number) =>
      unwrap(await api.DELETE('/instances/{id}/races/{race}', { params: { path: { id, race } } })),
    onSuccess: changed,
  })
}

export interface Correction {
  driver: string
  kind: 'disqualify' | 'time'
  seconds: number
  reason: string
}

export function useCorrectRace(id: string, race: number) {
  const changed = useRacesChanged(id)
  return useMutation({
    mutationFn: async (body: Correction) =>
      unwrap(await api.POST('/instances/{id}/races/{race}/corrections', { params: { path: { id, race } }, body })),
    onSuccess: changed,
  })
}

export function useUndoCorrection(id: string, race: number) {
  const changed = useRacesChanged(id)
  return useMutation({
    mutationFn: async (correction: number) =>
      unwrap(
        await api.DELETE('/instances/{id}/races/{race}/corrections/{correction}', {
          params: { path: { id, race, correction } },
        }),
      ),
    onSuccess: changed,
  })
}

export function useLinkDriver(id: string) {
  const changed = useRacesChanged(id)
  return useMutation({
    mutationFn: async (body: { driver: string; account: string }) =>
      unwrap(await api.PUT('/instances/{id}/race-drivers', { ...path(id), body })),
    onSuccess: changed,
  })
}

export const championshipsQuery = (id: string) =>
  queryOptions({
    queryKey: key(id, 'championships'),
    queryFn: async () => unwrap(await api.GET('/instances/{id}/championships', path(id))),
  })

export const championshipQuery = (id: string, championship: number) =>
  queryOptions({
    queryKey: key(id, 'championships', championship),
    queryFn: async () =>
      unwrap(await api.GET('/instances/{id}/championships/{championship}', { params: { path: { id, championship } } })),
  })

/** Creates a championship (without a number) or changes one. */
export function useSaveChampionship(id: string, championship?: number) {
  const changed = useRacesChanged(id)
  return useMutation({
    mutationFn: async (body: ChampionshipPlan) =>
      unwrap(
        championship
          ? await api.PUT('/instances/{id}/championships/{championship}', {
              params: { path: { id, championship } },
              body,
            })
          : await api.POST('/instances/{id}/championships', { ...path(id), body }),
      ),
    onSuccess: changed,
  })
}

export function useDeleteChampionship(id: string) {
  const changed = useRacesChanged(id)
  return useMutation({
    mutationFn: async (championship: number) =>
      unwrap(
        await api.DELETE('/instances/{id}/championships/{championship}', { params: { path: { id, championship } } }),
      ),
    onSuccess: changed,
  })
}
