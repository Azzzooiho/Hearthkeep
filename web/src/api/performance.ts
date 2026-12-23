// SPDX-License-Identifier: AGPL-3.0-or-later
import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'

export type Tool = Schemas['ToolView']
export type Lag = Schemas['LagView']
export type LagReport = Schemas['Report']
export type Cause = Schemas['Cause']
export type Pregen = Schemas['PregenView']
export type PregenJob = Schemas['PregenJobView']
export type MapSettings = Schemas['MapSettingsView']

const key = (id: string, ...rest: string[]) => ['instances', id, ...rest]

export const lagQuery = (id: string) =>
  queryOptions({
    queryKey: key(id, 'lag'),
    queryFn: async () => unwrap(await api.GET('/instances/{id}/lag', { params: { path: { id } } })),
    refetchInterval: (q) => (q.state.data?.until ? 2_000 : false),
  })

export function useCheckLag(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async () => unwrap(await api.POST('/instances/{id}/lag', { params: { path: { id } } })),
    onSuccess: (v) => qc.setQueryData(lagQuery(id).queryKey, v),
  })
}

export const lagProfileUrl = (id: string) => `/api/v1/instances/${encodeURIComponent(id)}/lag/profile`

export function useAddTool(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (tool: 'spark' | 'chunky') =>
      unwrap(await api.POST('/instances/{id}/tools/{tool}', { params: { path: { id, tool } } })),
    onSuccess: (_, tool) => {
      void qc.invalidateQueries({ queryKey: key(id, tool === 'spark' ? 'lag' : 'pregen') })
      void qc.invalidateQueries({ queryKey: key(id, 'mods') })
    },
  })
}

const moving = ['measuring', 'running']

export const pregenQuery = (id: string) =>
  queryOptions({
    queryKey: key(id, 'pregen'),
    queryFn: async () => unwrap(await api.GET('/instances/{id}/pregen', { params: { path: { id } } })),
    refetchInterval: (q) => (moving.includes(q.state.data?.job?.state ?? '') ? 3_000 : false),
  })

export type Area = Pick<PregenJob, 'x' | 'z' | 'radius'> & {
  dimension: 'overworld' | 'the_nether' | 'the_end'
  shape: 'square' | 'circle'
}

export function useMeasurePregen(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (body: Area) =>
      unwrap(await api.POST('/instances/{id}/pregen', { params: { path: { id } }, body })),
    onSuccess: (v) => qc.setQueryData(pregenQuery(id).queryKey, v),
  })
}

export function useControlPregen(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (action: 'start' | 'pause' | 'cancel') =>
      unwrap(await api.POST('/instances/{id}/pregen/{action}', { params: { path: { id, action } } })),
    onSuccess: (v) => qc.setQueryData(pregenQuery(id).queryKey, v),
  })
}

export const mapQuery = (id: string) =>
  queryOptions({
    queryKey: key(id, 'map'),
    queryFn: async () => unwrap(await api.GET('/instances/{id}/map', { params: { path: { id } } })),
    // Each answer has a new address, and a new address reloads the map.
    staleTime: Infinity,
    gcTime: 0,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
    refetchInterval: (q) => (q.state.data?.enabled && !q.state.data.ready ? 5_000 : false),
  })

export const mapSettingsQuery = (id: string) =>
  queryOptions({
    queryKey: key(id, 'mapSettings'),
    queryFn: async () => unwrap(await api.GET('/instances/{id}/map/settings', { params: { path: { id } } })),
  })

export type MapChange = Schemas['MapSettingsInputBody']

export function useSetMap(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (body: MapChange) =>
      unwrap(await api.PUT('/instances/{id}/map/settings', { params: { path: { id } }, body })),
    onSuccess: (v) => {
      qc.setQueryData(mapSettingsQuery(id).queryKey, v)
      void qc.invalidateQueries({ queryKey: key(id), exact: true })
      void qc.invalidateQueries({ queryKey: key(id, 'map'), exact: true })
      void qc.invalidateQueries({ queryKey: key(id, 'mods') })
    },
  })
}

export function useDeleteMap(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async () => unwrap(await api.DELETE('/instances/{id}/map', { params: { path: { id } } })),
    onSuccess: (v) => qc.setQueryData(mapSettingsQuery(id).queryKey, v),
  })
}
