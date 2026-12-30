// SPDX-License-Identifier: AGPL-3.0-or-later
import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'

export type SafetyReport = Schemas['SafetyReport']
export type SafetyCheck = Schemas['SafetyCheck']
export type SafetyItem = Schemas['SafetyItem']
export type SafetyFix = Schemas['SafetyFix']
export type SafetyDone = Schemas['SafetyDone']
export type SafetyStatus = SafetyCheck['status']
export type Gate = Schemas['GateView']

/** Whether anything is open that should not be; admins only. */
export const safetyQuery = queryOptions({
  queryKey: ['safety'],
  queryFn: async () => unwrap(await api.GET('/safety')),
  refetchInterval: 60_000,
})

export const gateQuery = queryOptions({
  queryKey: ['safety', 'gate'],
  queryFn: async () => unwrap(await api.GET('/safety/gate')),
  // A closed door that nobody confirms opens again by itself.
  refetchInterval: (q) => (q.state.data?.trialUntil ? 5_000 : 60_000),
})

export function useSafety() {
  const qc = useQueryClient()
  const onSuccess = (v: SafetyReport) => {
    qc.setQueryData(safetyQuery.queryKey, v)
    void qc.invalidateQueries({ queryKey: gateQuery.queryKey })
    void qc.invalidateQueries({ queryKey: ['instances'] })
  }
  return {
    check: useMutation({
      mutationFn: async (outside: boolean) => unwrap(await api.POST('/safety/check', { body: { outside } })),
      onSuccess,
    }),
    fix: useMutation({
      mutationFn: async (body: SafetyFix & { people?: string[] }) => unwrap(await api.POST('/safety/fix', { body })),
      onSuccess,
    }),
    undo: useMutation({
      mutationFn: async (id: string) => unwrap(await api.POST('/safety/undo/{id}', { params: { path: { id } } })),
      onSuccess,
    }),
  }
}

export function useGate() {
  const qc = useQueryClient()
  const opts = {
    onSuccess: (v: Gate) => {
      qc.setQueryData(gateQuery.queryKey, v)
      void qc.invalidateQueries({ queryKey: safetyQuery.queryKey, exact: true })
    },
  }
  return {
    close: useMutation({ mutationFn: async () => unwrap(await api.POST('/safety/gate/close-panel')), ...opts }),
    confirm: useMutation({ mutationFn: async () => unwrap(await api.POST('/safety/gate/confirm')), ...opts }),
    open: useMutation({ mutationFn: async () => unwrap(await api.POST('/safety/gate/open-panel')), ...opts }),
    fence: useMutation({
      mutationFn: async (on: boolean) => unwrap(await api.PUT('/safety/gate/fence', { body: { on } })),
      ...opts,
    }),
  }
}
