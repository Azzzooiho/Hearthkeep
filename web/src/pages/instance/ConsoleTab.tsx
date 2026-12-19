// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { useParams } from '@tanstack/react-router'
import { instanceQuery } from '../../api/instances'
import { Console } from '../../components/Console'

export function ConsoleTab() {
  const { id } = useParams({ from: '/app/instances/$id' })
  const { data: inst } = useQuery(instanceQuery(id))
  const canSend = inst?.state === 'running' || inst?.state === 'starting'
  return <Console id={id} canSend={canSend} />
}
