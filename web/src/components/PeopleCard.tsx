// SPDX-License-Identifier: AGPL-3.0-or-later
import { Settings2 } from 'lucide-react'
import { useState } from 'react'
import { usePlayerAction, type PeopleView, type Person, type PlayerAction } from '../api/people'
import { timeAgo } from '../lib/format'
import { formatDuration } from '../lib/instances'
import { ConfirmDialog } from './Dialog'
import { Alert, Button, Card, CardTitle } from './ui'
import { t } from '../lib/i18n'

const FIRST = 25

const confirms: Partial<Record<PlayerAction, { title: string; text: string; label: string }>> = {
  ban: {
    title: t('people:banS'),
    text: t('people:theyAreThrownOutAnd'),
    label: t('people:ban'),
  },
  op: {
    title: t('people:makeSAnOperator'),
    text: t('people:operatorsCanUseCommandsIn'),
    label: t('people:makeOperator'),
  },
}

function Badge({ children, tone = 'text-muted' }: { children: string; tone?: string }) {
  return <span className={`rounded-full border border-border px-2 py-0.5 text-xs font-medium ${tone}`}>{children}</span>
}

/** Everyone who played on the server, with what can be done about them. */
export function PeopleCard({
  id,
  people,
  running,
  canAct,
  canAllow,
}: {
  id: string
  people: PeopleView
  running: boolean
  canAct: boolean
  canAllow: boolean
}) {
  const act = usePlayerAction(id)
  const [open, setOpen] = useState('')
  const [all, setAll] = useState(false)
  const [ask, setAsk] = useState<{ action: PlayerAction; who: Person }>()
  const list = [...(people.players ?? [])].sort((a, b) => Number(b.online) - Number(a.online))
  const has = (a: PlayerAction) => (people.actions ?? []).includes(a)
  const run = (action: PlayerAction, who: Person) => {
    setAsk(undefined)
    act.mutate({ action, name: who.name, accountId: who.accountId })
  }
  const buttons = (p: Person): [PlayerAction, string][] => {
    const out: [PlayerAction, string][] = []
    if (canAct && has('kick') && p.online) out.push(['kick', t('people:kick')])
    if (canAct && has('ban') && !p.banned) out.push(['ban', t('people:ban')])
    if (canAct && has('unban') && (p.banned || !people.knowsBans)) out.push(['unban', t('people:liftBan')])
    if (canAct && has('op') && !p.operator) out.push(['op', t('people:makeOperator')])
    if (canAct && has('deop') && p.operator) out.push(['deop', t('people:removeOperator')])
    if (canAllow && has('allow') && !p.allowed) out.push(['allow', t('people:addToWhitelist')])
    if (canAllow && has('disallow') && p.allowed) out.push(['disallow', t('people:removeFromWhitelist')])
    return out
  }
  const text = ask && confirms[ask.action]
  return (
    <Card>
      <CardTitle
        action={
          running ? (
            <span className="text-sm text-muted">
              {t('people:online', {
                online: people.online,
                value: people.max ? ' ' + t('people:of', { max: people.max }) : '',
              })}
            </span>
          ) : undefined
        }
      >
        {t('people:players')}
      </CardTitle>
      {!people.knowsNames ? (
        <p className="text-sm text-muted">{t('people:thisGameOnlyTellsThe')}</p>
      ) : list.length === 0 ? (
        <p className="text-sm text-muted">{t('people:nobodyHasPlayedHereYet')}</p>
      ) : (
        <ul className="divide-y divide-border rounded-lg border border-border">
          {(all ? list : list.slice(0, FIRST)).map((p) => {
            const b = buttons(p)
            return (
              <li key={p.name} className="px-3 py-2">
                <div className="flex items-center gap-3">
                  <span
                    aria-hidden
                    className={`size-2.5 shrink-0 rounded-full ${p.online ? 'bg-ok' : 'border border-border'}`}
                  />
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="min-w-0 font-medium break-words">{p.name}</span>
                      {p.operator && <Badge>{t('people:operator')}</Badge>}
                      {p.allowed && <Badge>{t('people:whitelist')}</Badge>}
                      {p.banned && <Badge tone="text-danger">{t('people:banned')}</Badge>}
                    </div>
                    <p className="text-sm text-muted">
                      {p.online
                        ? t('people:onlineNow')
                        : p.lastSeen
                          ? t('people:lastSeen', { lastSeen: timeAgo(p.lastSeen) })
                          : t('people:neverJoined')}
                      {p.playSeconds >= 60 &&
                        ' ' + t('people:played', { playSeconds: formatDuration(p.playSeconds * 1000) })}
                    </p>
                  </div>
                  {b.length > 0 && (
                    <Button
                      variant="ghost"
                      className="px-3"
                      aria-expanded={open === p.name}
                      aria-label={t('people:manage', { name: p.name })}
                      icon={<Settings2 className="size-4" />}
                      onClick={() => setOpen(open === p.name ? '' : p.name)}
                    />
                  )}
                </div>
                {open === p.name && b.length > 0 && (
                  <div className="flex flex-wrap gap-2 py-2">
                    {b.map(([action, label]) => (
                      <Button
                        key={action}
                        variant="secondary"
                        disabled={act.isPending}
                        onClick={() => (confirms[action] ? setAsk({ action, who: p }) : run(action, p))}
                      >
                        {label}
                      </Button>
                    ))}
                  </div>
                )}
              </li>
            )
          })}
        </ul>
      )}
      {!all && list.length > FIRST && (
        <div className="mt-3">
          <Button variant="secondary" onClick={() => setAll(true)}>
            {t('people:showAll', { number: list.length })}
          </Button>
        </div>
      )}
      <div aria-live="polite">
        {act.error && (
          <div className="mt-3">
            <Alert tone="critical">{act.error.message}</Alert>
          </div>
        )}
        {act.data?.reply && !act.error && (
          <div className="mt-3">
            <Alert title={t('people:theServerAnswered')}>{act.data.reply}</Alert>
          </div>
        )}
      </div>
      <ConfirmDialog
        open={!!text}
        onClose={() => setAsk(undefined)}
        onConfirm={() => ask && run(ask.action, ask.who)}
        title={ask && text ? text.title.replace('%s', () => ask.who.name) : ''}
        confirmLabel={text?.label ?? ''}
        danger={ask?.action === 'ban'}
      >
        {text?.text}
      </ConfirmDialog>
    </Card>
  )
}
