// SPDX-License-Identifier: AGPL-3.0-or-later
import { keepPreviousData, queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'

export type Schedule = Schemas['ScheduleView']
export type ScheduleBody = Schemas['ScheduleBody']

export const schedulesQuery = (id: string) =>
  queryOptions({
    queryKey: ['instances', id, 'schedules'],
    queryFn: async () => unwrap(await api.GET('/instances/{id}/schedules', { params: { path: { id } } })),
    refetchInterval: (q) => (q.state.data?.schedules.some((s) => s.running) ? 3_000 : 30_000),
  })

export const schedulePreviewQuery = (cron: string) =>
  queryOptions({
    queryKey: ['schedule-preview', cron],
    queryFn: async () => unwrap(await api.GET('/schedule-preview', { params: { query: { cron } } })),
    enabled: cron !== '',
    retry: false,
    placeholderData: keepPreviousData,
  })

export function useScheduleOps(id: string) {
  const qc = useQueryClient()
  const refresh = () => void qc.invalidateQueries({ queryKey: ['instances', id, 'schedules'] })
  const path = (scheduleId: number) => ({ params: { path: { id, scheduleId } } })
  return {
    create: useMutation({
      mutationFn: async (body: ScheduleBody) =>
        unwrap(await api.POST('/instances/{id}/schedules', { params: { path: { id } }, body })),
      onSuccess: refresh,
    }),
    update: useMutation({
      mutationFn: async (v: { scheduleId: number; body: ScheduleBody }) =>
        unwrap(await api.PUT('/instances/{id}/schedules/{scheduleId}', { ...path(v.scheduleId), body: v.body })),
      onSuccess: refresh,
    }),
    remove: useMutation({
      mutationFn: async (scheduleId: number) => {
        const res = await api.DELETE('/instances/{id}/schedules/{scheduleId}', path(scheduleId))
        if (!res.response.ok) unwrap(res)
      },
      onSuccess: refresh,
    }),
    run: useMutation({
      mutationFn: async (scheduleId: number) =>
        unwrap(await api.POST('/instances/{id}/schedules/{scheduleId}/run', path(scheduleId))),
      onSuccess: refresh,
    }),
    cancel: useMutation({
      mutationFn: async (scheduleId: number) =>
        unwrap(await api.POST('/instances/{id}/schedules/{scheduleId}/cancel', path(scheduleId))),
      onSuccess: refresh,
    }),
  }
}

export function bodyOf(s: Schedule): ScheduleBody {
  return {
    name: s.name,
    cron: s.cron,
    action: s.action,
    command: s.command,
    warnMinutes: s.warnMinutes,
    onlyWhenEmpty: s.onlyWhenEmpty,
    enabled: s.enabled,
  }
}
