// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useState } from 'react'
import { statsQuery } from '../api/friends'
import { mapSettingsQuery, useDeleteMap, useSetMap, type MapChange, type MapSettings } from '../api/performance'
import { formatBytes } from '../lib/format'
import { t } from '../lib/i18n'
import { CopyLine } from './CopyLine'
import { ConfirmDialog } from './Dialog'
import { Toggle } from './forms'
import { RestartNote, ToolGate } from './ToolGate'
import { Alert, Button, Card, CardTitle, Spinner } from './ui'

const asChange = (s: MapSettings): MapChange => ({
  enabled: s.enabled,
  idleOnly: s.idleOnly,
  showPlayers: s.showPlayers,
  hidden: s.hidden,
  public: !!s.publicPath,
})

/** The live map's switch and what it shows. */
export function MapSettingsCard({ id }: { id: string }) {
  const q = useQuery(mapSettingsQuery(id))
  const set = useSetMap(id)
  const remove = useDeleteMap(id)
  const [asking, setAsking] = useState<'on' | 'off' | 'delete' | null>(null)
  const [agreed, setAgreed] = useState(false)
  if (q.isPending || q.error)
    return (
      <Card>
        <CardTitle>{t('performance:map')}</CardTitle>
        {q.error ? <Alert tone="critical">{q.error.message}</Alert> : <Spinner />}
      </Card>
    )
  const s = q.data
  const change = (c: Partial<MapChange>) => set.mutate({ ...asChange(s), ...c }, { onSuccess: () => setAsking(null) })
  const close = () => {
    setAsking(null)
    set.reset()
    remove.reset()
  }
  return (
    <Card>
      <CardTitle>{t('performance:map')}</CardTitle>
      <div className="flex flex-col gap-4">
        <p className="text-sm text-muted">{t('performance:mapBody')}</p>
        {!s.tool.supported ? (
          <ToolGate id={id} tool={s.tool} why="" />
        ) : (
          <>
            <Toggle
              label={t('performance:mapOn')}
              hint={
                s.enabled
                  ? t('performance:mapTakes', { size: formatBytes(s.diskBytes) })
                  : t('performance:mapWouldTake', { size: formatBytes(s.expectBytes), free: formatBytes(s.freeBytes) })
              }
              checked={s.enabled}
              onChange={(on) => {
                setAgreed(false)
                setAsking(on ? 'on' : 'off')
              }}
            />
            {s.enabled && s.tool.restart && <RestartNote id={id} name={s.tool.name} />}
            {s.enabled && !s.tool.installed && (
              <Alert tone="warning" title={t('performance:mapPluginGone')}>
                {t('performance:mapPluginGoneBody')}
              </Alert>
            )}
            {s.enabled && (
              <>
                <Link to="/instances/$id/map" params={{ id }} className="text-sm font-medium text-accent underline">
                  {t('performance:openMap')}
                </Link>
                <Toggle
                  label={t('performance:idleOnly')}
                  hint={t('performance:idleOnlyHint')}
                  checked={s.idleOnly}
                  disabled={set.isPending}
                  onChange={(idleOnly) => change({ idleOnly })}
                />
                <Toggle
                  label={t('performance:showPlayers')}
                  hint={t('performance:showPlayersHint')}
                  checked={s.showPlayers}
                  disabled={set.isPending}
                  onChange={(showPlayers) => change({ showPlayers })}
                />
                {s.showPlayers && (
                  <HiddenPlayers
                    id={id}
                    hidden={s.hidden}
                    pending={set.isPending}
                    onChange={(hidden) => change({ hidden })}
                  />
                )}
                <Toggle
                  label={t('performance:publicMap')}
                  hint={t('performance:publicMapHint')}
                  checked={!!s.publicPath}
                  disabled={set.isPending}
                  onChange={(on) => change({ public: on })}
                />
                {s.publicPath && (
                  <div className="flex flex-col items-start gap-2">
                    <CopyLine text={window.location.origin + s.publicPath} label={t('performance:copyLink')} />
                    <Button variant="secondary" loading={set.isPending} onClick={() => change({ newLink: true })}>
                      {t('performance:newLink')}
                    </Button>
                    <p className="text-sm text-muted">{t('performance:newLinkHint')}</p>
                  </div>
                )}
              </>
            )}
            {!s.enabled && s.diskBytes > 0 && (
              <div className="flex flex-col items-start gap-2">
                <p className="text-sm">{t('performance:oldMap', { size: formatBytes(s.diskBytes) })}</p>
                <Button variant="secondary" onClick={() => setAsking('delete')}>
                  {t('performance:deleteMap')}
                </Button>
              </div>
            )}
            {!asking && set.error && <Alert tone="critical">{set.error.message}</Alert>}
          </>
        )}
      </div>
      <ConfirmDialog
        open={asking === 'on'}
        onClose={close}
        onConfirm={() => change({ enabled: true, accept: agreed })}
        title={t('performance:turnMapOn')}
        confirmLabel={t('performance:turnMapOn')}
        pending={set.isPending}
        error={set.error?.message}
      >
        <p>{t('performance:turnMapOnBody')}</p>
        <ul className="list-disc pl-5">
          <li>{t('performance:costCpu')}</li>
          <li>{t('performance:costDisk', { size: formatBytes(s.expectBytes), free: formatBytes(s.freeBytes) })}</li>
          <li>{t('performance:costRestart')}</li>
        </ul>
        <label className="flex min-h-11 items-start gap-2 py-2">
          <input type="checkbox" className="mt-1" checked={agreed} onChange={(e) => setAgreed(e.target.checked)} />
          <span>{t('performance:textures')}</span>
        </label>
      </ConfirmDialog>
      <ConfirmDialog
        open={asking === 'off'}
        onClose={close}
        onConfirm={() => change({ enabled: false })}
        title={t('performance:turnMapOff')}
        confirmLabel={t('performance:turnMapOff')}
        pending={set.isPending}
        error={set.error?.message}
      >
        <p>{t('performance:turnMapOffBody')}</p>
      </ConfirmDialog>
      <ConfirmDialog
        open={asking === 'delete'}
        onClose={close}
        onConfirm={() => remove.mutate(undefined, { onSuccess: close })}
        title={t('performance:deleteMapTitle')}
        confirmLabel={t('performance:deleteMap')}
        danger
        pending={remove.isPending}
        error={remove.error?.message}
      >
        <p>{t('performance:deleteMapBody')}</p>
      </ConfirmDialog>
    </Card>
  )
}

function HiddenPlayers({
  id,
  hidden,
  pending,
  onChange,
}: {
  id: string
  hidden: string[]
  pending: boolean
  onChange: (v: string[]) => void
}) {
  const stats = useQuery(statsQuery(id, undefined))
  const players = stats.data?.players ?? []
  if (!players.length) return <p className="text-sm text-muted">{t('performance:noPlayersYet')}</p>
  return (
    <fieldset>
      <legend className="text-sm font-medium">{t('performance:whoIsShown')}</legend>
      <div className="mt-1 grid gap-x-4 sm:grid-cols-2">
        {players.map((p) => (
          <label key={p.accountId} className="flex min-h-11 items-center gap-2 text-sm">
            <input
              type="checkbox"
              checked={!hidden.includes(p.accountId)}
              disabled={pending}
              onChange={(e) =>
                onChange(e.target.checked ? hidden.filter((h) => h !== p.accountId) : [...hidden, p.accountId])
              }
            />
            {p.name}
          </label>
        ))}
      </div>
    </fieldset>
  )
}
