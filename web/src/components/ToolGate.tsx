// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Download, RotateCw } from 'lucide-react'
import { useState } from 'react'
import { instanceQuery, useInstanceAction } from '../api/instances'
import { useAddTool, type Tool } from '../api/performance'
import { can } from '../lib/permissions'
import { t } from '../lib/i18n'
import { ConfirmDialog } from './Dialog'
import { Alert, Button } from './ui'

/** Why a helper plugin cannot be used yet, with the next step; or nothing. */
export function ToolGate({ id, tool, why }: { id: string; tool: Tool; why: string }) {
  const [asking, setAsking] = useState(false)
  const add = useAddTool(id)
  if (!tool.supported)
    return (
      <Alert tone="info" title={t('performance:notHere')}>
        {tool.tooOld ? t('performance:tooOld', { name: tool.name }) : t('performance:wrongType', { name: tool.name })}
      </Alert>
    )
  if (tool.installed) return tool.restart ? <RestartNote id={id} name={tool.name} /> : null
  return (
    <div className="flex flex-col items-start gap-3">
      <p className="text-sm">{t('performance:needsTool', { name: tool.name, why })}</p>
      <Button onClick={() => setAsking(true)}>
        <Download className="size-4" />
        {t('performance:addTool', { name: tool.name })}
      </Button>
      <ConfirmDialog
        open={asking}
        onClose={() => setAsking(false)}
        onConfirm={() => add.mutate(tool.id === 'spark' ? 'spark' : 'chunky', { onSuccess: () => setAsking(false) })}
        title={t('performance:addToolTitle', { name: tool.name })}
        confirmLabel={t('performance:addTool', { name: tool.name })}
        pending={add.isPending}
        error={add.error?.message}
      >
        <p>{t('performance:addToolBody', { name: tool.name })}</p>
        <p>{t('performance:addToolUndo')}</p>
      </ConfirmDialog>
    </div>
  )
}

export function RestartNote({ id, name }: { id: string; name: string }) {
  const { data: inst } = useQuery(instanceQuery(id))
  const action = useInstanceAction(id)
  return (
    <Alert tone="info" title={t('performance:restartFirst')}>
      <p>{t('performance:restartBody', { name })}</p>
      {can(inst, 'power') && inst?.state === 'running' && (
        <Button
          variant="secondary"
          className="mt-2"
          loading={action.isPending}
          onClick={() => action.mutate({ action: 'restart' })}
        >
          <RotateCw className="size-4" />
          {t('performance:restartNow')}
        </Button>
      )}
      {action.error && <p className="mt-2 text-danger">{action.error.message}</p>}
    </Alert>
  )
}
