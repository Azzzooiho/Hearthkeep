// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Trash2 } from 'lucide-react'
import { useState } from 'react'
import { ApiError } from '../api/client'
import { presetsQuery, usePresetOps, type Preset } from '../api/content'
import { Dialog } from './Dialog'
import { SelectField } from './forms'
import { Alert, Button, Card, CardTitle, Field } from './ui'

/** Saves a server's settings under a name. */
export function SavePresetDialog({ id, onClose }: { id: string; onClose: () => void }) {
  const { save } = usePresetOps()
  const [name, setName] = useState('')
  const exists = save.error instanceof ApiError && save.error.status === 409
  const submit = (replace = false) => name.trim() && save.mutate({ id, name: name.trim(), replace })
  return (
    <Dialog
      open
      onClose={onClose}
      title="Save as a preset"
      footer={
        save.isSuccess ? (
          <Button onClick={onClose}>Done</Button>
        ) : (
          <>
            <Button variant="ghost" onClick={onClose}>
              Cancel
            </Button>
            <Button onClick={() => submit(exists)} loading={save.isPending} disabled={!name.trim()}>
              {exists ? 'Replace it' : 'Save preset'}
            </Button>
          </>
        )
      }
    >
      {save.isSuccess ? (
        <p role="status">Saved. You can pick "{save.data.name}" when you create a new server of this game.</p>
      ) : (
        <form
          className="flex flex-col gap-3"
          onSubmit={(e) => {
            e.preventDefault()
            submit(exists)
          }}
        >
          <p className="text-sm text-muted">
            Keeps this server's saved settings to start new servers with. Names, passwords, accounts, the world and
            ports are left out.
          </p>
          <Field
            label="Preset name"
            placeholder="e.g. Our usual rates"
            maxLength={60}
            value={name}
            onChange={(e) => {
              setName(e.target.value)
              save.reset()
            }}
          />
          {save.error && <Alert tone={exists ? 'warning' : 'critical'}>{save.error.message}</Alert>}
        </form>
      )}
    </Dialog>
  )
}

/** Fills in the new-server form from a preset. */
export function PresetPicker({ templateId, onPick }: { templateId: string; onPick: (p: Preset | null) => void }) {
  const { data } = useQuery(presetsQuery)
  const { remove } = usePresetOps()
  const [picked, setPicked] = useState('')
  const list = (data ?? []).filter((p) => p.templateId === templateId)
  if (list.length === 0) return null
  const current = list.find((p) => String(p.id) === picked)
  const pick = (v: string) => {
    setPicked(v)
    onPick(list.find((p) => String(p.id) === v) ?? null)
  }
  return (
    <Card>
      <CardTitle>Preset</CardTitle>
      <div className="flex flex-wrap items-end gap-2">
        <div className="min-w-0 flex-1">
          <SelectField
            label="Start with"
            value={current ? picked : ''}
            onChange={(e) => pick(e.target.value)}
            options={[
              { value: '', label: 'The standard settings' },
              ...list.map((p) => ({ value: String(p.id), label: p.name })),
            ]}
          />
        </div>
        {current?.canDelete && (
          <Button
            variant="ghost"
            icon={<Trash2 className="size-4" />}
            loading={remove.isPending}
            onClick={() => {
              if (window.confirm(`Delete the preset "${current.name}"? Servers made with it keep their settings.`)) {
                remove.mutate(current.id, { onSuccess: () => pick('') })
              }
            }}
          >
            Delete preset
          </Button>
        )}
      </div>
      {current && (
        <p className="mt-2 text-sm text-muted">
          Filled in below. You can still change everything. Saved by {current.createdBy || 'someone'}.
        </p>
      )}
      {remove.error && <Alert tone="critical">{remove.error.message}</Alert>}
    </Card>
  )
}
