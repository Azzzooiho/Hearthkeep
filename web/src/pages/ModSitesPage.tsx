// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { integrationsQuery, useCurseForgeKey } from '../api/mods'
import { ConfirmDialog } from '../components/Dialog'
import { Alert, Button, Card, CardTitle, Field, Spinner } from '../components/ui'
import { t } from '../lib/i18n'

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
      <h1 className="text-2xl font-semibold tracking-tight">{t('modSites:modSites')}</h1>
      <Alert tone="info">{t('modSites:modrinthAndHangarWorkWithout')}</Alert>
      <Card>
        <CardTitle>{t('modSites:curseforgeApiKey')}</CardTitle>
        {isPending ? (
          <Spinner label={t('modSites:loading')} />
        ) : error ? (
          <Alert tone="critical">{error.message}</Alert>
        ) : (
          <div className="flex flex-col gap-3">
            <p className="text-sm">{data.curseforgeKey ? t('modSites:aKeyIsSavedIt') : t('modSites:noKeyIsSaved')}</p>
            {(editing || !data.curseforgeKey) && (
              <form onSubmit={submit} className="flex flex-col gap-3 sm:flex-row sm:items-end">
                <div className="flex-1">
                  <Field
                    label={data.curseforgeKey ? t('modSites:newKey') : t('modSites:key')}
                    type="password"
                    autoComplete="off"
                    value={key}
                    onChange={(e) => setKey(e.target.value)}
                  />
                </div>
                <Button type="submit" loading={save.isPending} disabled={!key.trim()}>
                  {t('modSites:saveKey')}
                </Button>
              </form>
            )}
            {data.curseforgeKey && !editing && (
              <div className="flex flex-wrap gap-2">
                <Button variant="secondary" onClick={() => setEditing(true)}>
                  {t('modSites:replaceKey')}
                </Button>
                <Button variant="danger" loading={clear.isPending} onClick={() => setRemoving(true)}>
                  {t('modSites:removeKey')}
                </Button>
              </div>
            )}
            {(save.error || clear.error) && <Alert tone="critical">{(save.error ?? clear.error)?.message}</Alert>}
          </div>
        )}
      </Card>
      <ConfirmDialog
        open={removing}
        title={t('modSites:removeTheCurseforgeKey')}
        confirmLabel={t('modSites:remove')}
        danger
        onClose={() => setRemoving(false)}
        onConfirm={() => {
          clear.mutate()
          setRemoving(false)
        }}
      >
        {t('modSites:modsAlreadyInstalledKeepWorking')}
      </ConfirmDialog>
    </div>
  )
}
