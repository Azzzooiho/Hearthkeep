// SPDX-License-Identifier: AGPL-3.0-or-later
import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'
import { templatesQuery } from './instances'

export type CommunityTemplate = Schemas['CommunityTemplateView']
export type CommunityCheck = Schemas['CommunityCheckView']
export type FoundTemplate = Schemas['FoundTemplateView']

export const communityQuery = queryOptions({
  queryKey: ['community-templates'],
  queryFn: async () => unwrap(await api.GET('/community-templates')).templates ?? [],
})

export function useCommunity() {
  const qc = useQueryClient()
  const onSuccess = async () => {
    await Promise.all([
      qc.invalidateQueries({ queryKey: communityQuery.queryKey }),
      qc.invalidateQueries({ queryKey: templatesQuery.queryKey }),
    ])
  }
  const check = useMutation({
    mutationFn: async (repo: string) => unwrap(await api.POST('/community-templates/check', { body: { repo } })),
  })
  const install = useMutation({
    mutationFn: async (body: Schemas['InstallCommunityTemplateRequest']) =>
      unwrap(await api.POST('/community-templates', { body })),
    onSuccess,
  })
  const remove = useMutation({
    mutationFn: async (id: string) =>
      unwrap(await api.DELETE('/community-templates/{id}', { params: { path: { id } } })),
    onSuccess,
  })
  return { check, install, remove }
}
