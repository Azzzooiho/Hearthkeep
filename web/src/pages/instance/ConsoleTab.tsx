// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { useParams } from '@tanstack/react-router'
import { useInstanceTemplate } from '../../api/games'
import { instanceQuery } from '../../api/instances'
import { Console } from '../../components/Console'
import { can } from '../../lib/permissions'

export function ConsoleTab() {
  const { id } = useParams({ from: '/app/instances/$id' })
  const { data: inst } = useQuery(instanceQuery(id))
  const live = inst?.state === 'running' || inst?.state === 'starting'
  const mayWrite = can(inst, 'console.write')
  const noInput = useInstanceTemplate(inst)?.console.input === 'none'
  return (
    <Console
      id={id}
      canSend={live && mayWrite && !noInput}
      inputHint={
        noInput
          ? 'This game does not take console commands; this shows its output only'
          : mayWrite
            ? undefined
            : 'You can read this console but not send commands'
      }
    />
  )
}
