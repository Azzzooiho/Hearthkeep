// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import clsx from 'clsx'
import { ArrowLeft, ExternalLink } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { defaultsQuery } from '../api/network'
import { templatesQuery, useCreateInstance, type Setting, type Template } from '../api/instances'
import { Toggle } from '../components/forms'
import { SettingControl } from '../components/SettingEditors'
import { Alert, Button, Card, CardTitle, Field, Spinner } from '../components/ui'
import { NewModpackServer } from '../components/NewModpackServer'
import { PresetPicker } from '../components/Presets'
import { VersionFields } from '../components/VersionPicker'
import { formatMiB } from '../lib/format'
import { coerceValue, defaultValues, settingVisible, validateSetting } from '../lib/instances'
import { Banner } from '../look/Pictures'
import { Trans } from '../components/Trans'
import { t } from '../lib/i18n'

export function NewInstancePage() {
  const { data, isPending, error } = useQuery(templatesQuery)
  const [picked, setPicked] = useState<string>('')
  const [fromPack, setFromPack] = useState(false)
  if (isPending) return <Spinner label={t('newInstance:loadingTemplates')} />
  if (error)
    return (
      <Alert tone="critical" title={t('newInstance:couldNotLoadTemplates')}>
        {error.message}
      </Alert>
    )
  const template = data.find((item) => item.id === picked) ?? (data.length === 1 ? data[0] : undefined)
  return (
    <div className="flex flex-col gap-5">
      <header>
        <Link to="/instances" className="inline-flex min-h-11 items-center gap-1 text-sm text-muted hover:text-fg">
          <ArrowLeft className="size-4" aria-hidden /> {t('newInstance:gameServers')}
        </Link>
        <h1 className="text-3xl leading-tight">{t('newInstance:newGameServer')}</h1>
      </header>
      {data.length > 1 && (
        <section>
          <h2 className="mb-3 text-xl">{t('newInstance:game')}</h2>
          <div
            role="radiogroup"
            aria-label={t('newInstance:game')}
            className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3"
          >
            {data.map((item) => (
              <button
                key={item.id}
                type="button"
                role="radio"
                aria-checked={template?.id === item.id}
                onClick={() => setPicked(item.id)}
                className={clsx(
                  'flex flex-col overflow-hidden rounded-2xl border bg-surface text-left transition',
                  template?.id === item.id ? 'border-accent ring-2 ring-accent' : 'border-border hover:border-accent',
                )}
              >
                <Banner look={{ ...item.look, version: 0 }} base="" className="h-28" />
                <span className="block p-4">
                  <span className="block font-display text-lg leading-snug">{item.name}</span>
                  <span className="mt-1 block text-sm text-muted">{item.summary}</span>
                </span>
              </button>
            ))}
          </div>
        </section>
      )}
      {template?.features.modpacks && (
        <Card>
          <CardTitle>{t('newInstance:startFrom')}</CardTitle>
          <div
            role="radiogroup"
            aria-label={t('newInstance:startFrom')}
            className="grid grid-cols-1 gap-2 sm:grid-cols-2"
          >
            {[false, true].map((pack) => (
              <button
                key={String(pack)}
                type="button"
                role="radio"
                aria-checked={fromPack === pack}
                onClick={() => setFromPack(pack)}
                className={clsx(
                  'rounded-lg border p-3 text-left transition',
                  fromPack === pack ? 'border-accent bg-accent/10' : 'border-border hover:border-accent/50',
                )}
              >
                <span className="block font-medium">
                  {pack ? t('newInstance:aModpack') : t('newInstance:aNormalServer')}
                </span>
                <span className="block text-sm text-muted">
                  {pack ? t('newInstance:aModpackHelp') : t('newInstance:aNormalServerHelp')}
                </span>
              </button>
            ))}
          </div>
        </Card>
      )}
      {template &&
        (fromPack && template.features.modpacks ? (
          <NewModpackServer template={template} />
        ) : (
          <CreateForm key={template.id} template={template} />
        ))}
    </div>
  )
}

function CreateForm({ template: item }: { template: Template }) {
  const navigate = useNavigate()
  const create = useCreateInstance()
  const smart = useQuery(defaultsQuery(item.id))
  const [name, setName] = useState('')
  const [chosen, setValues] = useState<Record<string, unknown>>(() => defaultValues(item.settings))
  const [ownMemory, setOwnMemory] = useState(false)
  const [ports, setPorts] = useState<Record<string, string>>({})
  const [eula, setEula] = useState(false)
  const [autostart, setAutostart] = useState(false)
  const [touched, setTouched] = useState(false)

  // Until someone picks an amount, the server gets what fits the machine now.
  const memory = smart.data?.memory
  const values = memory && !ownMemory ? { ...chosen, [memory.setting]: memory.mib } : chosen

  const visible = item.settings.filter((s) => settingVisible(s, values))
  const picker = (s: Setting) => item.hasVersions && (s.key === 'flavor' || s.key === 'version')
  // Only what has no usable default (such as a Steam account) must be asked.
  const standard = defaultValues(item.settings)
  const needed = visible.filter((s) => !picker(s) && validateSetting(s, standard[s.key]))
  const more = visible.filter((s) => !needed.includes(s) && !picker(s))
  const common = more.filter((s) => s.group === 'Server' && !s.advanced)
  const rest = more.filter((s) => !common.includes(s))

  const errors: Record<string, string> = {}
  for (const s of visible) {
    const msg = validateSetting(s, values[s.key])
    if (msg) errors[s.key] = msg
  }
  if (!name.trim()) errors._name = t('newInstance:giveTheServerAName')
  for (const [k, v] of Object.entries(ports)) {
    const n = Number(v)
    if (v !== '' && (!Number.isInteger(n) || n < 1024 || n > 65535))
      errors[`port:${k}`] = t('newInstance:useAPortFrom1024')
  }
  if (item.eula && !eula) errors._eula = t('newInstance:youMustAcceptTheLicence')

  const memoryHint = (s: Setting) =>
    memory && s.key === memory.setting && !ownMemory
      ? t(`newInstance:memoryWhy_${memory.reason}`, {
          recommended: formatMiB(memory.recommendedMib),
          free: formatMiB(memory.freeMib),
        })
      : undefined

  const submit = (e: FormEvent) => {
    e.preventDefault()
    setTouched(true)
    if (Object.keys(errors).length) return
    const settings = Object.fromEntries(item.settings.map((s) => [s.key, coerceValue(s, values[s.key])]))
    const chosenPorts = Object.fromEntries(
      Object.entries(ports)
        .filter(([, v]) => v !== '')
        .map(([k, v]) => [k, Number(v)]),
    )
    create.mutate(
      { name: name.trim(), templateId: item.id, settings, ports: chosenPorts, acceptEula: eula, autostart },
      {
        // The panel starts installing the server as soon as it is created.
        onSuccess: (inst) => void navigate({ to: '/instances/$id', params: { id: inst.id } }),
      },
    )
  }

  const err = (k: string) => (touched ? errors[k] : undefined)
  const set = (k: string) => (v: unknown) => {
    if (k === memory?.setting) setOwnMemory(true)
    setValues((p) => ({ ...p, [k]: v }))
  }
  const flavor = item.settings.find((s) => s.key === 'flavor')?.options?.find((o) => o.value === values.flavor)
  const game = smart.data?.ports?.find((p) => p.public)
  const port = game && (ports[game.name] || game.port)
  const summary = [
    flavor?.label,
    item.hasVersions &&
      (values.version === 'latest'
        ? t('newInstance:latestVersion')
        : t('newInstance:versionNumber', { version: values.version })),
    memory && t('newInstance:memoryAmount', { amount: formatMiB(Number(values[memory.setting])) }),
    port && t('newInstance:portNumber', { port }),
  ].filter(Boolean)
  const hidden =
    more.some((s) => errors[s.key]) || !!errors.version || Object.keys(errors).some((k) => k.startsWith('port:'))

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-5">
      <Card>
        <CardTitle>{item.name}</CardTitle>
        <div className="flex flex-col gap-4">
          <Field
            label={t('newInstance:name')}
            value={name}
            onChange={(e) => setName(e.target.value)}
            maxLength={64}
            placeholder={t('newInstance:eGSurvivalWithFriends')}
            error={err('_name')}
            autoFocus
          />
          {needed.map((s) => (
            <SettingControl key={s.key} setting={s} value={values[s.key]} onChange={set(s.key)} error={err(s.key)} />
          ))}
          {item.eula && (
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
                  <Trans
                    i18nKey="newInstance:iAcceptTheTheServer"
                    components={{
                      1: (
                        <a
                          href={item.eula.url}
                          target="_blank"
                          rel="noreferrer noopener"
                          className="inline-flex items-center gap-0.5 font-medium text-accent underline"
                        >
                          {item.eula.title} <ExternalLink className="size-3.5" aria-hidden />
                        </a>
                      ),
                    }}
                  />
                </span>
              </label>
              {err('_eula') && <p className="text-sm text-danger">{err('_eula')}</p>}
            </div>
          )}
          {summary.length > 0 && (
            <p className="rounded-lg bg-surface-2 px-3 py-2.5">
              <span className="block text-sm text-muted">{t('newInstance:youGet')}</span>
              <span className="font-medium">{summary.join(', ')}</span>
            </p>
          )}
          {memory?.reason === 'tight' && !ownMemory && (
            <Alert tone="warning">
              {t('newInstance:memoryWhy_tight', {
                free: formatMiB(memory.freeMib),
                recommended: formatMiB(memory.recommendedMib),
              })}
            </Alert>
          )}
        </div>
      </Card>

      <Card>
        <details open={(touched && hidden) || undefined}>
          <summary className="flex min-h-11 cursor-pointer items-center font-semibold">
            {t('newInstance:advanced')}
          </summary>
          <p className="mb-4 text-sm text-muted">{t('newInstance:allOfTheseCanBe')}</p>
          <div className="flex flex-col gap-4">
            <PresetPicker
              templateId={item.id}
              onPick={(p) => {
                setOwnMemory(!!memory && p?.settings?.[memory.setting] !== undefined)
                // Keep what belongs to this server; the rest starts again from the
                // standard settings, so nothing of an earlier preset stays behind.
                setValues((old) => ({
                  ...defaultValues(item.settings),
                  ...Object.fromEntries(item.settings.filter((s) => s.perServer).map((s) => [s.key, old[s.key]])),
                  ...p?.settings,
                  ...(item.hasVersions ? { version: 'latest' } : {}),
                }))
              }}
            />
            {item.hasVersions && (
              <VersionFields
                template={item}
                flavor={String(values.flavor ?? '')}
                version={String(values.version ?? 'latest')}
                // Another server type may not have the chosen version.
                onFlavor={(v) => setValues((p) => ({ ...p, flavor: v, version: 'latest', loader_version: '' }))}
                onVersion={set('version')}
                error={err('version')}
              />
            )}
            {common.map((s) => (
              <SettingControl
                key={s.key}
                setting={s}
                value={values[s.key]}
                onChange={set(s.key)}
                error={err(s.key)}
                extraHint={memoryHint(s)}
              />
            ))}
            <Toggle
              label={t('newInstance:startWithThePanel')}
              hint={t('newInstance:startThisServerWhenThe')}
              checked={autostart}
              onChange={setAutostart}
            />
            {rest.map((s) => (
              <SettingControl key={s.key} setting={s} value={values[s.key]} onChange={set(s.key)} error={err(s.key)} />
            ))}
          </div>
          <h3 className="mt-6 font-semibold">{t('newInstance:ports')}</h3>
          <p className="mb-4 text-sm text-muted">{t('newInstance:leaveTheseEmptyUnlessYou')}</p>
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
            {item.ports
              .filter((p) => !p.follows)
              .map((p) => {
                const next = smart.data?.ports?.find((x) => x.name === p.name)
                return (
                  <Field
                    key={p.name}
                    label={`${p.label} (${p.protocol.toUpperCase()})`}
                    hint={
                      p.public
                        ? t('newInstance:playersConnectHere', {
                            value: next?.note
                              ? ' ' + t('newInstance:thisServerGets', { note: next.note, port: next.port })
                              : '',
                          })
                        : t('newInstance:usedOnlyByThePanel')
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

      {touched && Object.keys(errors).length > 0 && (
        <Alert tone="warning">{t('newInstance:someFieldsNeedAttention', { value: Object.values(errors)[0] })}</Alert>
      )}
      {create.error && (
        <Alert tone="critical" title={t('newInstance:couldNotCreateTheServer')}>
          {create.error.message}
        </Alert>
      )}
      <div className="flex flex-wrap items-center justify-end gap-2 pb-4">
        <p className="mr-auto text-sm text-muted">{t('newInstance:theServerSoftwareIsDownloaded')}</p>
        <Link
          to="/instances"
          className="inline-flex min-h-11 items-center rounded-lg px-4 text-sm font-medium hover:bg-surface-2"
        >
          {t('newInstance:cancel')}
        </Link>
        <Button type="submit" loading={create.isPending}>
          {t('newInstance:createServer')}
        </Button>
      </div>
    </form>
  )
}
