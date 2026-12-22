// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import clsx from 'clsx'
import { ArrowLeft, ExternalLink } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { hostQuery } from '../api/hooks'
import { portPreviewQuery } from '../api/network'
import { templatesQuery, useCreateInstance, type Setting, type Template } from '../api/instances'
import { Toggle } from '../components/forms'
import { SettingControl } from '../components/SettingEditors'
import { Alert, Button, Card, CardTitle, Field, Spinner } from '../components/ui'
import { PresetPicker } from '../components/Presets'
import { VersionFields } from '../components/VersionPicker'
import { formatBytes } from '../lib/format'
import { coerceValue, defaultValues, settingVisible, validateSetting } from '../lib/instances'

export function NewInstancePage() {
  const { data, isPending, error } = useQuery(templatesQuery)
  const [picked, setPicked] = useState<string>('')
  if (isPending) return <Spinner label="Loading templates" />
  if (error)
    return (
      <Alert tone="critical" title="Could not load templates">
        {error.message}
      </Alert>
    )
  const template = data.find((t) => t.id === picked) ?? (data.length === 1 ? data[0] : undefined)
  return (
    <div className="flex flex-col gap-5">
      <header>
        <Link to="/instances" className="inline-flex min-h-11 items-center gap-1 text-sm text-muted hover:text-fg">
          <ArrowLeft className="size-4" aria-hidden /> Game servers
        </Link>
        <h1 className="text-2xl font-semibold tracking-tight">New game server</h1>
      </header>
      {data.length > 1 && (
        <Card>
          <CardTitle>Game</CardTitle>
          <div role="radiogroup" aria-label="Game" className="grid grid-cols-1 gap-2 sm:grid-cols-2">
            {data.map((t) => (
              <button
                key={t.id}
                type="button"
                role="radio"
                aria-checked={template?.id === t.id}
                onClick={() => setPicked(t.id)}
                className={clsx(
                  'rounded-lg border p-3 text-left transition',
                  template?.id === t.id ? 'border-accent bg-accent/10' : 'border-border hover:border-accent/50',
                )}
              >
                <span className="block font-medium">{t.name}</span>
                <span className="block text-sm text-muted">{t.summary}</span>
              </button>
            ))}
          </div>
        </Card>
      )}
      {template && <CreateForm key={template.id} template={template} />}
    </div>
  )
}

function CreateForm({ template: t }: { template: Template }) {
  const navigate = useNavigate()
  const create = useCreateInstance()
  const host = useQuery(hostQuery)
  const preview = useQuery(portPreviewQuery(t.id))
  const [name, setName] = useState('')
  const [values, setValues] = useState<Record<string, unknown>>(() => defaultValues(t.settings))
  const [ports, setPorts] = useState<Record<string, string>>({})
  const [eula, setEula] = useState(false)
  const [autostart, setAutostart] = useState(false)
  const [touched, setTouched] = useState(false)

  const visible = t.settings.filter((s) => settingVisible(s, values))
  // The wizard asks for the server group; the rest can be changed later.
  const picker = (s: Setting) => t.hasVersions && (s.key === 'flavor' || s.key === 'version')
  const basic = visible.filter((s) => s.group === 'Server' && !s.advanced && !picker(s))
  const more = visible.filter((s) => !basic.includes(s) && !picker(s))

  const errors: Record<string, string> = {}
  for (const s of visible) {
    const msg = validateSetting(s, values[s.key])
    if (msg) errors[s.key] = msg
  }
  if (!name.trim()) errors._name = 'Give the server a name.'
  for (const [k, v] of Object.entries(ports)) {
    const n = Number(v)
    if (v !== '' && (!Number.isInteger(n) || n < 1024 || n > 65535))
      errors[`port:${k}`] = 'Use a port from 1024 to 65535.'
  }
  if (t.eula && !eula) errors._eula = 'You must accept the licence to run this server.'

  const memoryHint = (s: Setting) => {
    if (s.key !== 'memory' || !host.data) return undefined
    const total = host.data.host.memoryTotalBytes
    const want = Number(values[s.key]) * 1024 * 1024
    return (
      <>
        This host has {formatBytes(total)} in total.
        {want > total * 0.9 && <span className="text-warn"> That is more than this host can spare.</span>}
      </>
    )
  }

  const submit = (e: FormEvent) => {
    e.preventDefault()
    setTouched(true)
    if (Object.keys(errors).length) return
    const settings = Object.fromEntries(t.settings.map((s) => [s.key, coerceValue(s, values[s.key])]))
    const chosenPorts = Object.fromEntries(
      Object.entries(ports)
        .filter(([, v]) => v !== '')
        .map(([k, v]) => [k, Number(v)]),
    )
    create.mutate(
      { name: name.trim(), templateId: t.id, settings, ports: chosenPorts, acceptEula: eula, autostart },
      {
        // The panel starts installing the server as soon as it is created.
        onSuccess: (inst) => void navigate({ to: '/instances/$id', params: { id: inst.id } }),
      },
    )
  }

  const err = (k: string) => (touched ? errors[k] : undefined)
  const set = (k: string) => (v: unknown) => setValues((p) => ({ ...p, [k]: v }))

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-5">
      <PresetPicker
        templateId={t.id}
        onPick={(p) =>
          // Keep what belongs to this server; the rest starts again from the
          // standard settings, so nothing of an earlier preset stays behind.
          setValues((old) => ({
            ...defaultValues(t.settings),
            ...Object.fromEntries(t.settings.filter((s) => s.perServer).map((s) => [s.key, old[s.key]])),
            ...p?.settings,
            ...(t.hasVersions ? { version: 'latest' } : {}),
          }))
        }
      />
      <Card>
        <CardTitle>{t.name}</CardTitle>
        {t.description && <p className="mb-4 text-sm whitespace-pre-line text-muted">{t.description}</p>}
        <div className="flex flex-col gap-4">
          <Field
            label="Name"
            value={name}
            onChange={(e) => setName(e.target.value)}
            maxLength={64}
            placeholder="e.g. Survival with friends"
            error={err('_name')}
            autoFocus
          />
          {t.hasVersions && (
            <VersionFields
              template={t}
              flavor={String(values.flavor ?? '')}
              version={String(values.version ?? 'latest')}
              // Another server type may not have the chosen version.
              onFlavor={(v) => setValues((p) => ({ ...p, flavor: v, version: 'latest', loader_version: '' }))}
              onVersion={set('version')}
              error={err('version')}
            />
          )}
          {basic.map((s) => (
            <SettingControl
              key={s.key}
              setting={s}
              value={values[s.key]}
              onChange={set(s.key)}
              error={err(s.key)}
              extraHint={memoryHint(s)}
            />
          ))}
        </div>
      </Card>

      <Card>
        <details>
          <summary className="flex min-h-11 cursor-pointer items-center font-semibold">More settings</summary>
          <p className="mb-4 text-sm text-muted">All of these can be changed later in the server's Settings.</p>
          <div className="flex flex-col gap-4">
            {more.map((s) => (
              <SettingControl key={s.key} setting={s} value={values[s.key]} onChange={set(s.key)} error={err(s.key)} />
            ))}
          </div>
        </details>
      </Card>

      <Card>
        <details open={Object.keys(errors).some((k) => k.startsWith('port:')) && touched}>
          <summary className="flex min-h-11 cursor-pointer items-center font-semibold">Ports</summary>
          <p className="mb-4 text-sm text-muted">
            Leave these empty unless you know you need another port. The panel then uses the game's standard port, or
            the next free one.
          </p>
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
            {t.ports
              .filter((p) => !p.follows)
              .map((p) => {
                const next = preview.data?.find((x) => x.name === p.name)
                return (
                  <Field
                    key={p.name}
                    label={`${p.label} (${p.protocol.toUpperCase()})`}
                    hint={
                      p.public
                        ? `Players connect here.${next?.note ? ` ${next.note} This server gets ${next.port}.` : ''}`
                        : 'Used only by the panel.'
                    }
                    inputMode="numeric"
                    placeholder={String(next?.port ?? p.default)}
                    value={ports[p.name] ?? ''}
                    onChange={(e) => setPorts((v) => ({ ...v, [p.name]: e.target.value.replace(/\D/g, '') }))}
                    error={err(`port:${p.name}`)}
                  />
                )
              })}
          </div>
        </details>
      </Card>

      <Card>
        <div className="flex flex-col gap-4">
          {t.eula && (
            <div className="flex flex-col gap-1.5">
              <label className="flex min-h-11 items-start gap-3 text-sm">
                <input
                  type="checkbox"
                  checked={eula}
                  onChange={(e) => setEula(e.target.checked)}
                  className="mt-1 size-5 accent-[var(--hk-accent)]"
                  aria-invalid={err('_eula') ? true : undefined}
                />
                <span>
                  I accept the{' '}
                  <a
                    href={t.eula.url}
                    target="_blank"
                    rel="noreferrer noopener"
                    className="inline-flex items-center gap-0.5 font-medium text-accent underline"
                  >
                    {t.eula.title} <ExternalLink className="size-3.5" aria-hidden />
                  </a>
                  . The server does not start without it.
                </span>
              </label>
              {err('_eula') && <p className="text-sm text-danger">{err('_eula')}</p>}
            </div>
          )}
          <Toggle
            label="Start with the panel"
            hint="Start this server when the panel or the machine starts."
            checked={autostart}
            onChange={setAutostart}
          />
        </div>
      </Card>

      {touched && Object.keys(errors).length > 0 && (
        <Alert tone="warning">Some fields need attention: {Object.values(errors)[0]}</Alert>
      )}
      {create.error && (
        <Alert tone="critical" title="Could not create the server">
          {create.error.message}
        </Alert>
      )}
      <div className="flex flex-wrap items-center justify-end gap-2 pb-4">
        <p className="mr-auto text-sm text-muted">The server software is downloaded as soon as you create it.</p>
        <Link
          to="/instances"
          className="inline-flex min-h-11 items-center rounded-lg px-4 text-sm font-medium hover:bg-surface-2"
        >
          Cancel
        </Link>
        <Button type="submit" loading={create.isPending}>
          Create server
        </Button>
      </div>
    </form>
  )
}
