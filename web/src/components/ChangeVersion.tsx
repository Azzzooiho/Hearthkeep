// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Check, CircleHelp, Download, PowerOff } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import {
  type Instance,
  type ModCheck,
  type Template,
  useChangeVersion,
  type VersionCheck,
  versionCheckQuery,
} from '../api/instances'
import { summarize, versionName } from '../lib/versions'
import { Dialog } from './Dialog'
import { Alert, Button, Spinner } from './ui'
import { VersionFields } from './VersionPicker'

type Target = { flavor?: string; version: string }

/**
 * Changes an installed server's version: pick one, see what it does to the
 * plugins and worlds, then confirm. Without `pick` it starts at the check,
 * for the version the settings ask for.
 */
export function ChangeVersionDialog({
  inst,
  template,
  pick,
  onClose,
}: {
  inst: Instance
  template: Template
  pick?: Target
  onClose: () => void
}) {
  const [target, setTarget] = useState<Target | undefined>(pick)
  const [step, setStep] = useState<'pick' | 'check'>(pick ? 'pick' : 'check')
  if (step === 'pick' && target) {
    return (
      <Dialog
        open
        onClose={onClose}
        title="Change version"
        footer={
          <>
            <Button variant="secondary" onClick={onClose}>
              Cancel
            </Button>
            <Button onClick={() => setStep('check')}>Next: check it</Button>
          </>
        }
      >
        <VersionFields
          template={template}
          flavor={target.flavor ?? ''}
          version={target.version}
          // Another server type may not have the chosen version.
          onFlavor={(flavor) => setTarget({ flavor, version: 'latest' })}
          onVersion={(version) => setTarget((t) => ({ ...t, version }))}
        />
      </Dialog>
    )
  }
  return <CheckStep inst={inst} target={target} onClose={onClose} onBack={pick ? () => setStep('pick') : undefined} />
}

function CheckStep({
  inst,
  target,
  onClose,
  onBack,
}: {
  inst: Instance
  target?: Target
  onClose: () => void
  onBack?: () => void
}) {
  const check = useQuery(versionCheckQuery(inst.id, target))
  const change = useChangeVersion(inst.id)
  const [accepted, setAccepted] = useState(false)
  const c = check.data
  const live = inst.state === 'running' || inst.state === 'starting' || inst.state === 'stopping'
  const s = c && summarize(c)
  const stay = !!s && s.missing.length > 0

  const go = () =>
    c &&
    change.mutate(
      { check: c, acceptDowngrade: accepted },
      {
        onSuccess: onClose,
        // Most refusals mean the summary is out of date.
        onError: () => void check.refetch(),
      },
    )
  const label = !c
    ? 'Change version'
    : !c.changes
      ? 'Update'
      : stay || c.downgrade
        ? 'Change anyway'
        : s && s.updates.length > 0
          ? `Update Minecraft and all ${c.modsLabel?.toLowerCase()} together`
          : `Change to ${versionName(c.to)}`

  return (
    <Dialog
      open
      onClose={onClose}
      title={!c || c.changes ? 'Change version' : 'Update the server'}
      footer={
        <>
          {onBack && (
            <Button variant="ghost" onClick={onBack} className="mr-auto">
              Back
            </Button>
          )}
          <Button variant={stay ? 'primary' : 'secondary'} onClick={onClose}>
            {stay && c ? `Stay on ${c.from.version}` : 'Cancel'}
          </Button>
          <Button
            variant={c?.downgrade ? 'danger' : stay ? 'secondary' : 'primary'}
            onClick={go}
            loading={change.isPending}
            disabled={!c || check.isFetching || live || (c.downgrade && !accepted)}
          >
            {label}
          </Button>
        </>
      }
    >
      {check.isPending && <Spinner label="Checking your server" />}
      {check.error && <Alert tone="critical">{check.error.message}</Alert>}
      <div className="flex flex-col gap-3 text-sm">
        {c && s && <Summary c={c} />}
        {c?.downgrade && (
          <Alert tone="critical" title={`${c.to.version} is older than ${c.from.version}`}>
            <p>
              Worlds usually cannot go back to an older version. They may not open, or lose blocks, items and chests. To
              get an old world back, restore a backup from that time instead.
            </p>
            <label className="mt-2 flex min-h-11 items-center gap-3 font-medium">
              <input
                type="checkbox"
                checked={accepted}
                onChange={(e) => setAccepted(e.target.checked)}
                className="size-5 accent-[var(--hk-accent)]"
              />
              I understand that my world may break
            </label>
          </Alert>
        )}
        {c && live && <Alert tone="warning">Stop the server first, then come back here.</Alert>}
        {change.error && <Alert tone="critical">{change.error.message}</Alert>}
        {c && !live && (
          <p className="text-muted">
            A backup is made first. If anything goes wrong while installing, the old version comes back by itself.
          </p>
        )}
      </div>
    </Dialog>
  )
}

function Summary({ c }: { c: VersionCheck }) {
  const s = summarize(c)
  const word = (c.modsLabel ?? 'mods').toLowerCase()
  const one = word.replace(/s$/, '')
  const yet = c.downgrade ? '' : ' yet'
  const count = (n: number) => `${n} ${n === 1 ? one : word}`
  if (!c.changes)
    return (
      <>
        <p>
          The server stays on <b>{versionName(c.to)}</b> and gets its newest build
          {c.to.build && c.to.build !== c.from.build && ` (${c.to.build})`}. Worlds and settings are kept.
        </p>
        <Notes c={c} />
      </>
    )
  return (
    <>
      <p>
        From <b>{versionName(c.from)}</b> to <b>{versionName(c.to)}</b>
        {c.java && <span className="text-muted"> · Java {c.java}, picked automatically</span>}
      </p>
      {s.unused.length > 0 && (
        <Alert tone="warning">
          {c.to.flavorName} does not load your {count(s.unused.length)}. The files stay on the server, but they do
          nothing.
        </Alert>
      )}
      {s.total > 0 && s.unused.length === 0 && (
        <p className="text-base font-medium">
          {s.works} of {count(s.total)} work with {c.to.version} as they are.
        </p>
      )}
      <ModGroup
        icon={<Download className="size-4 text-ok" />}
        title={`${s.updates.length} ${s.updates.length === 1 ? 'needs another version, which is' : 'need another version, which is'} ready and installed together`}
        mods={s.updates}
        text={(m) => `${m.current} → ${m.latest}`}
      />
      <ModGroup
        icon={<Check className="size-4 text-ok" />}
        title={`${s.added.length} added because an update needs ${s.added.length === 1 ? 'it' : 'them'}`}
        mods={s.added}
        text={(m) => m.reason}
      />
      <ModGroup
        icon={<PowerOff className="size-4 text-danger" />}
        title={
          s.missing.length === 1
            ? `${s.missing[0]?.name} has no version for ${c.to.version}${yet}. Stay on ${c.from.version} for now?`
            : `${s.missing.length} ${word} do not work with ${c.to.version}${yet}. Stay on ${c.from.version} for now?`
        }
        mods={s.missing}
        text={(m) => m.reason}
        after="If you change anyway, they are turned off. You can turn them on again later in the list."
      />
      <ModGroup
        icon={<CircleHelp className="size-4 text-warn" />}
        title={`${s.unknown.length} could not be checked and ${s.unknown.length === 1 ? 'stays' : 'stay'} on`}
        mods={s.unknown}
        text={(m) => m.reason}
      />
      <Notes c={c} />
    </>
  )
}

function Notes({ c }: { c: VersionCheck }) {
  return c.notes.map((n) => (
    <Alert key={n} tone="warning">
      {n}
    </Alert>
  ))
}

function ModGroup({
  icon,
  title,
  mods,
  text,
  after,
}: {
  icon: ReactNode
  title: string
  mods: ModCheck[]
  text: (m: ModCheck) => string | undefined
  after?: string
}) {
  if (mods.length === 0) return null
  return (
    <div className="rounded-lg border border-border p-3">
      <p className="flex items-start gap-2 font-medium">
        <span className="mt-0.5 shrink-0" aria-hidden>
          {icon}
        </span>
        {title}
      </p>
      <ul className="mt-2 flex flex-col gap-1.5">
        {mods.map((m) => (
          <li key={m.file ?? m.name} className="min-w-0 break-words">
            {m.name}
            {!m.enabled && <span className="text-muted"> (turned off)</span>}
            {text(m) && <span className="block text-muted">{text(m)}</span>}
          </li>
        ))}
      </ul>
      {after && <p className="mt-2 text-muted">{after}</p>}
    </div>
  )
}
