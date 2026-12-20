// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { integrationsQuery, useCurseForgeKey } from '../api/mods'
import { ConfirmDialog } from '../components/Dialog'
import { Alert, Button, Card, CardTitle, Field, Spinner } from '../components/ui'

/** Admin page for the keys mod sites need. */
export function ModSitesPage() {
  const { data, isPending, error } = useQuery(integrationsQuery)
  const { save, clear } = useCurseForgeKey()
  const [key, setKey] = useState('')
  const [editing, setEditing] = useState(false)
  const [removing, setRemoving] = useState(false)
  const submit = (e: FormEvent) => {
    e.preventDefault()
    save.mutate(key.trim(), {
      onSuccess: () => {
        setKey('')
        setEditing(false)
      },
    })
  }
  return (
    <div className="flex flex-col gap-5">
      <h1 className="text-2xl font-semibold tracking-tight">Mod sites</h1>
      <Alert tone="info">
        Modrinth and Hangar work without any setup. CurseForge needs a free API key from the CurseForge for Studios
        console (console.curseforge.com). With a key, Minecraft servers can install mods from CurseForge and ARK servers
        show mod names in their mod list.
      </Alert>
      <Card>
        <CardTitle>CurseForge API key</CardTitle>
        {isPending ? (
          <Spinner label="Loading" />
        ) : error ? (
          <Alert tone="critical">{error.message}</Alert>
        ) : (
          <div className="flex flex-col gap-3">
            <p className="text-sm">
              {data.curseforgeKey
                ? 'A key is saved. It is stored encrypted and never shown again.'
                : 'No key is saved.'}
            </p>
            {(editing || !data.curseforgeKey) && (
              <form onSubmit={submit} className="flex flex-col gap-3 sm:flex-row sm:items-end">
                <div className="flex-1">
                  <Field
                    label={data.curseforgeKey ? 'New key' : 'Key'}
                    type="password"
                    autoComplete="off"
                    value={key}
                    onChange={(e) => setKey(e.target.value)}
                  />
                </div>
                <Button type="submit" loading={save.isPending} disabled={!key.trim()}>
                  Save key
                </Button>
              </form>
            )}
            {data.curseforgeKey && !editing && (
              <div className="flex flex-wrap gap-2">
                <Button variant="secondary" onClick={() => setEditing(true)}>
                  Replace key
                </Button>
                <Button variant="danger" loading={clear.isPending} onClick={() => setRemoving(true)}>
                  Remove key
                </Button>
              </div>
            )}
            {(save.error || clear.error) && <Alert tone="critical">{(save.error ?? clear.error)?.message}</Alert>}
          </div>
        )}
      </Card>
      <ConfirmDialog
        open={removing}
        title="Remove the CurseForge key?"
        confirmLabel="Remove"
        danger
        onClose={() => setRemoving(false)}
        onConfirm={() => {
          clear.mutate()
          setRemoving(false)
        }}
      >
        Mods already installed keep working. Searching CurseForge and checking its mods for updates stop until you add a
        key again.
      </ConfirmDialog>
    </div>
  )
}
