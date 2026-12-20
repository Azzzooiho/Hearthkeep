// SPDX-License-Identifier: AGPL-3.0-or-later
import { queryOptions } from '@tanstack/react-query'
import { api, unwrap } from './client'

export const updateQuery = queryOptions({
  queryKey: ['system', 'update'],
  queryFn: async () => unwrap(await api.GET('/system/update')),
  staleTime: 60 * 60 * 1000,
})
