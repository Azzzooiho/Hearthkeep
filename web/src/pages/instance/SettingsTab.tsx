// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { useParams, useSearch } from '@tanstack/react-router'
import clsx from 'clsx'
import { useCallback, useEffect, useMemo, useState } from 'react'
import {
  instanceQuery,
  settingsQuery,
  templatesQuery,
  useSaveSettings,
  type Instance,
  type Setting,
  type Template,
} from '../../api/instances'
import { ApiError } from '../../api/client'
import { ChangeVersionDialog } from '../../components/ChangeVersion'
import { FileHistory } from '../../components/FileHistory'
import { SelectField } from '../../components/forms'
import { SavePresetDialog } from '../../components/Presets'
import { SettingControl } from '../../components/SettingEditors'
import { TextFileEditor } from '../../components/TextFileEditor'
import { Alert, Button, Card, CardTitle, Spinner } from '../../components/ui'
import { VersionFields } from '../../components/VersionPicker'
import { can } from '../../lib/permissions'
import { coerceValue, groupSettings, settingVisible, validateSetting } from '../../lib/instances'

const views = { form: 'Form', raw: 'Config files', history: 'History' }

export function SettingsTab() {
  const { id } = useParams({ from: '/app/instances/$id' })
  const { data: inst } = useQuery(instanceQuery(id))
  const templates = useQuery(templatesQuery)
  const { find } = useSearch({ from: '/app/instances/$id/settings' })
  const [mode, setMode] = useState<keyof typeof views>('form')
  const [shown, setShown] = useState(find)
  if (find !== shown) {
    setShown(find)
    if (find) setMode('form')
  }
  const template = templates.data?.find((t) => t.id === inst?.templateId)
  if (templates.isPending || !inst) return <Spinner label="Loading settings" />
  if (!template) return <Alert tone="critical">The template {inst.templateId} is not available.</Alert>
  return (
    <div className="flex flex-col gap-4">
      {template.configFiles.length > 0 && (
        <div
          role="tablist"
          aria-label="Settings view"
          className="inline-flex w-fit rounded-lg border border-border bg-surface p-1"
        >
          {(Object.keys(views) as (keyof typeof views)[]).map((m) => (
            <button
              key={m}
              role="tab"
              type="button"
              aria-selected={mode === m}
              onClick={() => setMode(m)}
              className={clsx(
                'min-h-9 rounded-md px-4 text-sm font-medium',
                mode === m ? 'bg-surface-2 text-fg' : 'text-muted hover:text-fg',
              )}
            >
              {views[m]}
            </button>
          ))}
        </div>
      )}
      {mode === 'form' && <SettingsForm inst={inst} template={template} />}
      {mode === 'raw' && <RawFiles id={id} template={template} />}
      {mode === 'history' && <HistoryView id={id} template={template} />}
    </div>
  )
}

function SettingsForm({ inst, template: t }: { inst: Instance; template: Template }) {
  const id = inst.id
  // Re-read the files every time the form is shown, so edits made in the
  // config file view (or over SFTP) appear here.
  const settings = useQuery({ ...settingsQuery(id), refetchOnMount: 'always' })
  const save = useSaveSettings(id)
  const [preset, setPreset] = useState(false)
  const closePreset = useCallback(() => setPreset(false), [])
  const [edits, setEdits] = useState<Record<string, unknown>>({})
  const [result, setResult] = useState<{ restart: boolean; update: boolean } | null>(null)
  const values = useMemo(() => ({ ...(settings.data?.values ?? {}), ...edits }), [settings.data, edits])
  // An installed server changes version through its own card, which checks
  // plugins and worlds first.
  const installed = !!inst.installedAt
  const visible = useMemo(
    () => t.settings.filter((s) => settingVisible(s, values) && !(t.hasVersions && isVersionSetting(s))),
    [t, values],
  )
  const errors = useMemo(() => {
    const e: Record<string, string> = {}
    for (const s of visible) {
      if (!(s.key in edits)) continue
      const m = validateSetting(s, edits[s.key])
      if (m) e[s.key] = m
    }
    return e
  }, [visible, edits])

  // Shows the setting that the quick search was used for.
  const { find } = useSearch({ from: '/app/instances/$id/settings' })
  const loaded = settings.isSuccess
  useEffect(() => {
    if (!find || !loaded) return
    const el = document.querySelector<HTMLElement>(`[data-setting="${CSS.escape(find)}"]`)
    if (!el) return
    el.closest('details')?.setAttribute('open', '')
    el.scrollIntoView?.({ block: 'center' })
    el.querySelector<HTMLElement>('input, select, textarea, [role="switch"]')?.focus({ preventScroll: true })
  }, [find, loaded])

  if (settings.isPending) return <Spinner label="Reading config files" />
  if (settings.error) return <Alert tone="critical">{settings.error.message}</Alert>

  const edit = (more: Record<string, unknown>) => setEdits((e) => ({ ...e, ...more }))
  const changed = Object.keys(edits).filter((k) => String(edits[k]) !== String(settings.data.values[k]))
  const fieldErr = (key: string) => {
    if (errors[key]) return errors[key]
    const p = save.error instanceof ApiError ? save.error.problem : undefined
    return p?.errors?.find((x) => x.location === `body.values.${key}` || x.location === `body.settings.${key}`)?.message
  }

  const submit = () => {
    if (Object.keys(errors).length) return
    const body = Object.fromEntries(
      changed.map((k) => [k, coerceValue(t.settings.find((s) => s.key === k) as Setting, edits[k])]),
    )
    setResult(null)
    save.mutate(body, {
      onSuccess: (r) => {
        setEdits({})
        setResult({ restart: r.restartRequired, update: r.updateRequired })
      },
    })
  }

  const fileErrors = Object.entries(settings.data.fileErrors ?? {})
  return (
    <div className="flex flex-col gap-4">
      {fileErrors.map(([f, msg]) => (
        <Alert key={f} tone="warning" title={`Could not read ${f}`}>
          {msg} Settings stored there show their defaults.
        </Alert>
      ))}
      {t.hasVersions &&
        (installed ? (
          <VersionCard inst={inst} template={t} values={settings.data.values} />
        ) : (
          <Card>
            <VersionFields
              template={t}
              flavor={String(values.flavor ?? '')}
              version={String(values.version ?? 'latest')}
              onFlavor={(v) => edit({ flavor: v, version: 'latest' })}
              onVersion={(v) => edit({ version: v })}
              error={fieldErr('version')}
            />
          </Card>
        ))}
      {groupSettings(visible).map(([group, items]) => {
        const basic = items.filter((s) => !s.advanced)
        const adv = items.filter((s) => s.advanced)
        return (
          <Card key={group}>
            <CardTitle>{group}</CardTitle>
            <div className="flex flex-col gap-4">
              {basic.map((s) => (
                <div key={s.key} data-setting={s.key} className="scroll-mt-24">
                  <SettingControl
                    instanceId={id}
                    values={values}
                    setting={s}
                    value={values[s.key]}
                    onChange={(v) => setEdits((e) => ({ ...e, [s.key]: v }))}
                    error={fieldErr(s.key)}
                    extraHint={s.reinstall ? 'Takes effect when you update the server.' : undefined}
                  />
                </div>
              ))}
              {adv.length > 0 && (
                <details>
                  <summary className="flex min-h-11 cursor-pointer items-center text-sm font-medium text-muted">
                    Advanced
                  </summary>
                  <div className="flex flex-col gap-4 pt-2">
                    {adv.map((s) => (
                      <div key={s.key} data-setting={s.key} className="scroll-mt-24">
                        <SettingControl
                          instanceId={id}
                          values={values}
                          setting={s}
                          value={values[s.key]}
                          onChange={(v) => setEdits((e) => ({ ...e, [s.key]: v }))}
                          error={fieldErr(s.key)}
                          extraHint={s.reinstall ? 'Takes effect when you update the server.' : undefined}
                        />
                      </div>
                    ))}
                  </div>
                </details>
              )}
            </div>
          </Card>
        )
      })}
      <div className="sticky bottom-0 z-10 -mx-3 flex flex-col gap-2 border-t border-border bg-bg/95 px-3 py-3 backdrop-blur sm:mx-0 sm:rounded-xl sm:border sm:px-4">
        {save.error && <Alert tone="critical">{save.error.message}</Alert>}
        {result && (
          <Alert tone={result.restart || result.update ? 'warning' : 'info'}>
            Saved.
            {result.restart && ' Restart the server for the changes to take effect.'}
            {result.update && ' Use Update to install the new server type or version.'}
          </Alert>
        )}
        <div className="flex items-center justify-end gap-2">
          <span className="mr-auto text-sm text-muted">
            {changed.length ? `${changed.length} unsaved change${changed.length > 1 ? 's' : ''}` : 'No changes'}
          </span>
          {!changed.length && (
            <Button variant="ghost" onClick={() => setPreset(true)}>
              Save as preset
            </Button>
          )}
          <Button variant="ghost" onClick={() => setEdits({})} disabled={!changed.length || save.isPending}>
            Discard
          </Button>
          <Button
            onClick={submit}
            loading={save.isPending}
            disabled={!changed.length || Object.keys(errors).length > 0}
          >
            Save
          </Button>
        </div>
      </div>
      {preset && <SavePresetDialog id={id} onClose={closePreset} />}
    </div>
  )
}

const isVersionSetting = (s: Setting) => s.key === 'flavor' || s.key === 'version'

/** What is installed, and the way to change it. */
function VersionCard({
  inst,
  template: t,
  values,
}: {
  inst: Instance
  template: Template
  values: Record<string, unknown>
}) {
  const [open, setOpen] = useState(false)
  const close = useCallback(() => setOpen(false), [])
  const { flavor, version, build, java } = inst.installed
  const type = t.settings.find((s) => s.key === 'flavor')
  const flavorName = type?.options?.find((o) => o.value === flavor)?.label
  const manage = can(inst, 'instance.manage')
  return (
    <Card>
      <CardTitle
        action={
          manage && (
            <Button variant="secondary" onClick={() => setOpen(true)} disabled={!!inst.busy}>
              Change version
            </Button>
          )
        }
      >
        Version
      </CardTitle>
      <p className="font-medium">{[flavorName, version].filter(Boolean).join(' ')}</p>
      <p className="text-sm text-muted">
        {build && `Build ${build}. `}
        {java && `Runs on Java ${java}, picked automatically. `}
        {String(values.version) === 'latest'
          ? 'Follows the latest version; you are asked before a big change.'
          : 'Stays on this version until you change it.'}
      </p>
      {open && (
        <ChangeVersionDialog
          inst={inst}
          template={t}
          pick={{ flavor, version: String(values.version ?? 'latest') }}
          onClose={close}
        />
      )}
    </Card>
  )
}

function HistoryView({ id, template: t }: { id: string; template: Template }) {
  const [path, setPath] = useState(t.configFiles[0]?.path ?? '')
  return (
    <Card>
      <CardTitle>Earlier versions</CardTitle>
      {t.configFiles.length > 1 && (
        <div className="mb-3 max-w-xs">
          <SelectField
            label="File"
            value={path}
            onChange={(e) => setPath(e.target.value)}
            options={t.configFiles.map((f) => ({ value: f.path, label: f.path }))}
          />
        </div>
      )}
      <FileHistory key={path} id={id} path={path} editable />
    </Card>
  )
}

function RawFiles({ id, template: t }: { id: string; template: Template }) {
  const [path, setPath] = useState(t.configFiles[0]?.path ?? '')
  const file = t.configFiles.find((f) => f.path === path)
  const managed = file?.managedKeys ?? []
  return (
    <Card>
      <TextFileEditor
        key={path}
        id={id}
        path={path}
        toolbar={
          t.configFiles.length > 1 ? (
            <div className="w-56">
              <SelectField
                label="File"
                value={path}
                onChange={(e) => setPath(e.target.value)}
                options={t.configFiles.map((f) => ({ value: f.path, label: f.path }))}
              />
            </div>
          ) : (
            <span className="font-mono text-sm">{path}</span>
          )
        }
        notice={
          managed.length > 0 && (
            <Alert tone="info">
              The panel sets{' '}
              {managed.map((k, i) => (
                <span key={k}>
                  {i > 0 && ', '}
                  <code className="font-mono">{k}</code>
                </span>
              ))}{' '}
              before every start; edits to those lines are overwritten. Everything else you write here is kept, and the
              Form view shows it.
            </Alert>
          )
        }
      />
    </Card>
  )
}
