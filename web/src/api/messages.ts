// SPDX-License-Identifier: AGPL-3.0-or-later
import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'

export type Discord = Schemas['DiscordView']
export type DiscordKinds = Pick<Discord, 'joinRequests' | 'crashes' | 'backups'>

export const discordQuery = queryOptions({
  queryKey: ['discord'],
  queryFn: async () => unwrap(await api.GET('/messages/discord')),
})

export function useDiscord() {
  const qc = useQueryClient()
  const onSuccess = (v: Discord) => qc.setQueryData(discordQuery.queryKey, v)
  return {
    connect: useMutation({
      mutationFn: async (link: string) => unwrap(await api.PUT('/messages/discord/link', { body: { link } })),
      onSuccess,
    }),
    disconnect: useMutation({
      mutationFn: async () => unwrap(await api.DELETE('/messages/discord/link')),
      onSuccess,
    }),
    save: useMutation({
      mutationFn: async (body: DiscordKinds) => unwrap(await api.PUT('/messages/discord', { body })),
      onSuccess,
    }),
    test: useMutation({
      mutationFn: async () => unwrap(await api.POST('/messages/discord/test')),
      onSuccess,
      // The page shows why it did not work.
      onError: () => qc.invalidateQueries({ queryKey: discordQuery.queryKey }),
    }),
  }
}
