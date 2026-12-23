// SPDX-License-Identifier: AGPL-3.0-or-later
import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'

export type Tour = Schemas['TourView']
export type TourStep = Schemas['TourStep']

export const tourQuery = queryOptions({
  queryKey: ['tour'],
  queryFn: async () => unwrap(await api.GET('/tour')),
})

export function useSetTour() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (body: { open?: boolean; replay?: boolean; server?: string; skipped?: TourStep['id'][] }) =>
      unwrap(await api.PUT('/tour', { body })),
    onSuccess: (v) => qc.setQueryData(tourQuery.queryKey, v),
  })
}

/** Where someone is in the tour: the first step that is neither done nor skipped. */
export function tourProgress(tour: Tour) {
  const steps = tour.steps ?? []
  return {
    done: steps.filter((s) => s.state === 'done').length,
    all: steps.length,
    next: steps.find((s) => s.state === 'todo')?.id,
  }
}
