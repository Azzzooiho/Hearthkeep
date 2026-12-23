// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Check } from 'lucide-react'
import { useId, useState } from 'react'
import { bundlesQuery, useBundleOps, type Bundle, type BundlePlugin } from '../api/bundles'
import { t } from '../lib/i18n'
import { ConfirmDialog, Dialog } from './Dialog'
import { Toggle } from './forms'
import { Alert, Button, Card, CardTitle, Spinner } from './ui'

/** Sets of plugins, installed and removed together. */
export function BundlesCard({ id, editable, running }: { id: string; editable: boolean; running: boolean }) {
  const list = useQuery(bundlesQuery(id))
  const [adding, setAdding] = useState<Bundle | null>(null)
  const [removing, setRemoving] = useState<Bundle | null>(null)
  const [done, setDone] = useState('')

  if (list.isPending) return <Spinner label={t('bundles:loading')} />
  if (list.error) return <Alert tone="critical">{list.error.message}</Alert>
  if (list.data.length === 0) return null
  return (
    <Card>
      <CardTitle>{t('bundles:title')}</CardTitle>
      <p className="mb-3 text-sm text-muted">{t('bundles:intro')}</p>
      {done && (
        <div className="mb-3">
          <Alert tone="info">
            {done} {running ? t('bundles:restart') : t('bundles:nextStart')}
          </Alert>
        </div>
      )}
      <ul className="grid gap-3 md:grid-cols-3">
        {list.data.map((b) => {
          const missing = b.plugins.some((p) => p.state !== 'installed')
          return (
            <li key={b.id} className="flex flex-col gap-3 rounded-lg border border-border p-4">
              <div>
                <h3 className="font-medium">{b.title}</h3>
                <p className="text-sm text-muted">{b.summary}</p>
              </div>
              <ul className="flex flex-1 flex-col gap-1 text-sm">
                {b.plugins.map((p) => (
                  <li key={p.project} className="flex items-center gap-1.5">
                    {p.name}
                    {p.state === 'installed' && (
                      <Check className="size-4 text-ok" aria-label={t('bundles:installed')} role="img" />
                    )}
                    {p.state === 'not_ready' && <span className="text-muted">({t('bundles:notReadyShort')})</span>}
                  </li>
                ))}
              </ul>
              {editable && (
                <div className="flex flex-wrap gap-2">
                  {missing && (
                    <Button
                      variant={b.installed ? 'secondary' : 'primary'}
                      onClick={() => {
                        setDone('')
                        setAdding(b)
                      }}
                      aria-label={t('bundles:chooseFrom', { title: b.title })}
                    >
                      {b.installed ? t('bundles:addMore') : t('bundles:look')}
                    </Button>
                  )}
                  {b.installed && (
                    <Button
                      variant="ghost"
                      onClick={() => {
                        setDone('')
                        setRemoving(b)
                      }}
                      aria-label={t('bundles:removeThe', { title: b.title })}
                    >
                      {t('bundles:remove')}
                    </Button>
                  )}
                </div>
              )}
            </li>
          )
        })}
      </ul>
      {adding && (
        <InstallDialog
          id={id}
          bundle={adding}
          onClose={() => setAdding(null)}
          onDone={(names) => {
            setAdding(null)
            setDone(t('bundles:added', { names: names.join(', ') }))
          }}
        />
      )}
      {removing && (
        <RemoveDialog
          id={id}
          bundle={removing}
          running={running}
          onClose={() => setRemoving(null)}
          onDone={(names) => {
            setRemoving(null)
            setDone(t('bundles:removed', { names: names.join(', ') }))
          }}
        />
      )}
    </Card>
  )
}

interface DialogProps {
  id: string
  bundle: Bundle
  onClose: () => void
  onDone: (names: string[]) => void
}

function InstallDialog({ id, bundle, onClose, onDone }: DialogProps) {
  const { install } = useBundleOps(id)
  // A plugin next to another that does the same job is a choice, not a default.
  const [picked, setPicked] = useState(
    () => new Set(bundle.plugins.filter((p) => p.state === 'ready' && !p.similarTo).map((p) => p.project)),
  )
  const toggle = (project: string) =>
    setPicked((old) => {
      const next = new Set(old)
      if (!next.delete(project)) next.add(project)
      return next
    })
  return (
    <Dialog
      open
      title={bundle.title}
      onClose={onClose}
      footer={
        <>
          <Button variant="secondary" onClick={onClose}>
            {t('dialog:cancel')}
          </Button>
          <Button
            disabled={picked.size === 0}
            loading={install.isPending}
            onClick={() =>
              install.mutate({ bundle: bundle.id, projects: [...picked] }, { onSuccess: (names) => onDone(names) })
            }
          >
            {t('bundles:install', { count: picked.size })}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-3">
        <p className="text-sm">{t('bundles:choose')}</p>
        <ul className="flex flex-col gap-2">
          {bundle.plugins.map((p) => (
            <li key={p.project}>
              <PluginChoice plugin={p} checked={picked.has(p.project)} onToggle={() => toggle(p.project)} />
            </li>
          ))}
        </ul>
        <p className="text-sm text-muted">{t('bundles:settingsNote')}</p>
        {install.error && <Alert tone="critical">{install.error.message}</Alert>}
      </div>
    </Dialog>
  )
}

function PluginChoice({
  plugin: p,
  checked,
  onToggle,
}: {
  plugin: BundlePlugin
  checked: boolean
  onToggle: () => void
}) {
  const id = useId()
  return (
    <div className="flex gap-3 rounded-lg border border-border p-3">
      <input
        id={id}
        type="checkbox"
        className="mt-1 size-5 shrink-0 accent-accent"
        checked={checked}
        disabled={p.state !== 'ready'}
        onChange={onToggle}
        aria-describedby={`${id}-help`}
      />
      <div className="min-w-0">
        <label htmlFor={id} className="font-medium">
          {p.name} {p.version && <span className="text-sm font-normal text-muted">{p.version}</span>}
        </label>
        <div id={`${id}-help`} className="text-sm text-muted">
          <p>{p.help}</p>
          {p.state === 'installed' && <p className="text-ok">{t('bundles:alreadyThere')}</p>}
          {p.state === 'not_ready' && <p className="text-warn">{t('bundles:notReady')}</p>}
          {p.state === 'unknown' && <p className="text-warn">{t('bundles:unknown')}</p>}
          {p.similarTo && p.state === 'ready' && (
            <p className="text-warn">{t('bundles:similar', { name: p.similarTo })}</p>
          )}
        </div>
      </div>
    </div>
  )
}

function RemoveDialog({ id, bundle, running, onClose, onDone }: DialogProps & { running: boolean }) {
  const { remove } = useBundleOps(id)
  const [deleteData, setDeleteData] = useState(false)
  const going = bundle.plugins.filter((p) => p.fromBundle)
  const staying = bundle.plugins.filter((p) => p.state === 'installed' && !p.fromBundle)
  const data = going.filter((p) => p.data.length > 0)
  return (
    <ConfirmDialog
      open
      danger
      title={t('bundles:removeTitle', { title: bundle.title })}
      confirmLabel={deleteData ? t('bundles:removeWithData') : t('bundles:removePlugins')}
      pending={remove.isPending}
      error={remove.error?.message}
      onClose={onClose}
      onConfirm={() => remove.mutate({ bundle: bundle.id, deleteData }, { onSuccess: (names) => onDone(names) })}
    >
      <p>{t('bundles:goes', { names: going.map((p) => p.name).join(', ') })}</p>
      {staying.length > 0 && <p>{t('bundles:stays', { names: staying.map((p) => p.name).join(', ') })}</p>}
      {data.length > 0 && (
        <Toggle
          label={t('bundles:deleteData')}
          hint={
            running
              ? t('bundles:deleteDataRunning')
              : deleteData
                ? t('bundles:deleteDataOn', { names: data.map((p) => p.name).join(', ') })
                : t('bundles:deleteDataOff')
          }
          checked={deleteData}
          disabled={running}
          onChange={setDeleteData}
        />
      )}
    </ConfirmDialog>
  )
}
