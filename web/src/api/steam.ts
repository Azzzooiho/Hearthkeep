// SPDX-License-Identifier: AGPL-3.0-or-later
import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'

export type SteamAccount = Schemas['SteamAccountView']

export const steamAccountsQuery = queryOptions({
  queryKey: ['steam-accounts'],
  queryFn: async () => unwrap(await api.GET('/steam-accounts')).accounts,
})

function useInvalidateSteam() {
  const qc = useQueryClient()
  return () => qc.invalidateQueries({ queryKey: ['steam-accounts'] })
}

export function useCreateSteamAccount() {
  const done = useInvalidateSteam()
  return useMutation({
    mutationFn: async (v: { username: string; password: string }) =>
      unwrap(await api.POST('/steam-accounts', { body: v })),
    onSuccess: done,
  })
}

export function useSetSteamPassword() {
  const done = useInvalidateSteam()
  return useMutation({
    mutationFn: async (v: { id: string; password: string }) => {
      unwrap(
        await api.PUT('/steam-accounts/{id}/password', {
          params: { path: { id: Number(v.id) } },
          body: { password: v.password },
        }),
      )
    },
    onSuccess: done,
  })
}

export function useDeleteSteamAccount() {
  const done = useInvalidateSteam()
  return useMutation({
    mutationFn: async (id: string) => {
      unwrap(await api.DELETE('/steam-accounts/{id}', { params: { path: { id: Number(id) } } }))
    },
    onSuccess: done,
  })
}

/** Answers the question an install is waiting on (a Steam Guard code). */
export function useAnswerPrompt(instanceId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (answer: string) => {
      unwrap(await api.POST('/instances/{id}/prompt', { params: { path: { id: instanceId } }, body: { answer } }))
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: ['instances', instanceId] }),
  })
}
