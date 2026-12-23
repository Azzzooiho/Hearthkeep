// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate, useParams } from '@tanstack/react-router'
import { ArrowLeft, Gavel, Trash2, Undo2 } from 'lucide-react'
import { useState } from 'react'
import { sessionQuery } from '../../api/hooks'
import { instanceQuery } from '../../api/instances'
import {
  raceQuery,
  useCorrectRace,
  useDeleteRace,
  useLinkDriver,
  useUndoCorrection,
  type Race,
  type RaceRow,
} from '../../api/racing'
import { ConfirmDialog, Dialog } from '../../components/Dialog'
import { DriverName } from '../../components/DriverName'
import { SelectField } from '../../components/forms'
import { LapChart } from '../../components/LapChart'
import { Alert, Button, Card, CardTitle, Field, Spinner } from '../../components/ui'
import { t } from '../../lib/i18n'
import { can } from '../../lib/permissions'
import { gameWord, lapTime, sessionName, shortTime, trackLabel } from '../../lib/racing'

/** One session: who finished where, every lap, and corrections. */
export function RacePage() {
  const { id, race } = useParams({ from: '/app/instances/$id/results/$race' })
  const q = useQuery(raceQuery(id, Number(race)))
  const { data: inst } = useQuery(instanceQuery(id))
  if (q.isPending) return <Spinner />
  return (
    <div className="flex flex-col gap-4">
      <Link
        to="/instances/$id/results"
        params={{ id }}
        className="inline-flex min-h-11 items-center gap-2 self-start text-sm text-accent"
      >
        <ArrowLeft className="size-4" aria-hidden />
        {t('races:allResults')}
      </Link>
      {q.error ? (
        <Alert tone="critical">{q.error.message}</Alert>
      ) : (
        <Result id={id} race={q.data} editable={can(inst, 'racing')} />
      )}
    </div>
  )
}

const names = (race: Race, row?: RaceRow) => (row?.drivers ?? []).map((d) => race.people[d]?.name).join(', ')

function gap(race: Race, r: RaceRow, first: boolean): string {
  if (r.disqualified) return t('races:disqualified')
  if (!r.position) return t('races:noLap')
  if (r.out && race.kind === 'race') return t('races:didNotFinish')
  if (first) return race.kind === 'race' ? lapTime(r.total) : ''
  if (r.gapLaps) return t('races:lapsBehind', { count: r.gapLaps })
  return r.gap ? `+${shortTime(r.gap)}` : ''
}

function Result({ id, race, editable }: { id: string; race: Race; editable: boolean }) {
  const isRace = race.kind === 'race'
  const [correcting, setCorrecting] = useState(false)
  const [open, setOpen] = useState<number | null>(null)
  const undo = useUndoCorrection(id, race.id)
  return (
    <>
      <Card>
        <CardTitle
          action={
            editable && (
              <Button variant="secondary" icon={<Gavel className="size-4" />} onClick={() => setCorrecting(true)}>
                {t('races:correct')}
              </Button>
            )
          }
        >
          {sessionName(race.kind)} · {trackLabel(race.track, race.layout)}
        </CardTitle>
        <p className="mb-3 text-sm text-muted">
          {new Date(race.at).toLocaleString(undefined, { dateStyle: 'full', timeStyle: 'short' })}
          {race.uploaded && ' · ' + t('races:addedByHand')}
        </p>
        <div className="-mx-4 overflow-x-auto px-4 sm:-mx-5 sm:px-5">
          <table className="w-full text-left text-sm">
            <thead className="text-muted">
              <tr className="border-b border-border">
                <th className="w-8 py-2 pr-2 font-medium">
                  <abbr title={t('races:position')} className="no-underline">
                    {t('races:pos')}
                  </abbr>
                </th>
                <th className="py-2 pr-3 font-medium">{t('races:driver')}</th>
                <th className="hidden py-2 pr-3 text-right font-medium sm:table-cell">{t('races:laps')}</th>
                <th className="py-2 pr-3 text-right font-medium">{t('races:bestLap')}</th>
                <th className="py-2 text-right font-medium">{isRace ? t('races:timeOrGap') : t('races:gap')}</th>
              </tr>
            </thead>
            <tbody>
              {race.rows.map((r, i) => (
                <tr key={i} className="border-b border-border/60 align-top">
                  <td className="py-2 pr-2 font-medium tabular-nums">{r.position || '–'}</td>
                  <td className="py-2 pr-3 wrap-anywhere">
                    {r.drivers.map((d, n) => (
                      <span key={d}>
                        {n > 0 && ', '}
                        <DriverName person={race.people[d]!} />
                      </span>
                    ))}
                    <span className="block text-muted">
                      {[r.number ? `#${r.number}` : '', r.car, r.team].filter(Boolean).join(' · ')}
                    </span>
                    {r.correction !== 0 && (
                      <span className="block text-warn">
                        {t('races:timeByHand', {
                          time: (r.correction > 0 ? '+' : '−') + shortTime(Math.abs(r.correction)),
                        })}
                      </span>
                    )}
                  </td>
                  <td className="hidden py-2 pr-3 text-right tabular-nums sm:table-cell">{r.laps}</td>
                  <td className="py-2 pr-3 text-right tabular-nums">
                    {r.best ? lapTime(r.best) : '–'}
                    {r.fastest && <span className="block text-xs text-accent">{t('races:fastest')}</span>}
                  </td>
                  <td className="py-2 text-right tabular-nums">{gap(race, r, i === 0)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        <Me id={id} race={race} />
      </Card>

      {race.corrections.length > 0 && (
        <Card>
          <CardTitle>{t('races:corrections')}</CardTitle>
          {undo.error && <Alert tone="critical">{undo.error.message}</Alert>}
          <ul className="flex flex-col gap-2">
            {race.corrections.map((c) => (
              <li key={c.id} className="flex items-start justify-between gap-3 text-sm">
                <span className="min-w-0">
                  <span className="font-medium">
                    {c.kind === 'disqualify'
                      ? t('races:wasDisqualified', { name: c.name })
                      : c.seconds > 0
                        ? t('races:gotTime', { name: c.name, seconds: c.seconds })
                        : t('races:gotTimeBack', { name: c.name, seconds: -c.seconds })}
                  </span>
                  <span className="block break-words">{c.reason}</span>
                  <span className="block text-muted">
                    {t('races:decidedBy', { by: c.by, when: new Date(c.at).toLocaleDateString() })}
                  </span>
                </span>
                {editable && (
                  <Button
                    variant="ghost"
                    icon={<Undo2 className="size-4" />}
                    loading={undo.isPending}
                    onClick={() => undo.mutate(c.id)}
                  >
                    {t('races:takeBack')}
                  </Button>
                )}
              </li>
            ))}
          </ul>
        </Card>
      )}

      {isRace && race.rows.some((r) => r.places.length > 1) && (
        <Card>
          <CardTitle>{t('races:lapChart')}</CardTitle>
          <LapChart race={race} driver={(i) => names(race, race.rows[i])} />
        </Card>
      )}

      {race.penalties.length > 0 && (
        <Card>
          <CardTitle>{t('races:penalties')}</CardTitle>
          <p className="mb-3 text-sm text-muted">{t('races:penaltiesHint')}</p>
          <ul className="flex flex-col gap-1.5 text-sm">
            {race.penalties.map((p, i) => (
              <li key={i}>
                <span className="font-medium">{race.people[p.driver]?.name ?? names(race, race.rows[p.row])}</span>:{' '}
                {gameWord('penalty', p.kind, p.value)}
                {p.reason && ` (${gameWord('reason', p.reason)})`}
                <span className="text-muted">
                  {p.after ? ' · ' + t('races:afterTheRace') : p.lap ? ' · ' + t('races:inLap', { lap: p.lap }) : ''}
                </span>
              </li>
            ))}
          </ul>
        </Card>
      )}

      {race.laps.length > 0 && (
        <Card>
          <CardTitle>{t('races:everyLap')}</CardTitle>
          <div className="flex flex-col gap-2">
            {race.rows.map((r, i) => {
              const laps = race.laps.filter((l) => l.row === i)
              if (!laps.length) return null
              return (
                <details key={i} open={open === i} onToggle={(e) => e.currentTarget.open && setOpen(i)}>
                  <summary className="min-h-11 cursor-pointer rounded-lg border border-border px-3 py-2.5 text-sm font-medium">
                    {names(race, r)} <span className="text-muted">({laps.length})</span>
                  </summary>
                  {open === i && <Laps race={race} laps={laps} shared={r.drivers.length > 1} best={r.best} />}
                </details>
              )
            })}
          </div>
        </Card>
      )}

      {editable && <Remove id={id} race={race} />}
      {correcting && <CorrectDialog id={id} race={race} onClose={() => setCorrecting(false)} />}
    </>
  )
}

function Laps({ race, laps, shared, best }: { race: Race; laps: Race['laps']; shared: boolean; best: number }) {
  const sectors = Math.max(0, ...laps.map((l) => l.sectors.length))
  return (
    <div className="overflow-x-auto px-1 py-2">
      <table className="w-full text-right text-sm tabular-nums">
        <thead className="text-muted">
          <tr>
            <th className="pr-3 pb-1 text-left font-medium">{t('races:lap')}</th>
            {shared && <th className="pr-3 pb-1 text-left font-medium">{t('races:driver')}</th>}
            <th className="pr-3 pb-1 font-medium">{t('races:time')}</th>
            {Array.from({ length: sectors }, (_, n) => (
              <th key={n} className="pr-3 pb-1 font-medium">
                {t('races:sector', { n: n + 1 })}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {laps.map((l, n) => (
            <tr key={n} className={l.valid ? '' : 'text-muted'}>
              <td className="pr-3 text-left">{n + 1}</td>
              {shared && <td className="pr-3 text-left">{race.people[l.driver]?.name}</td>}
              <td className={l.time === best ? 'pr-3 font-semibold text-accent' : 'pr-3'}>
                {lapTime(l.time)}
                {!l.valid && <span className="ml-1">{t('races:invalid')}</span>}
              </td>
              {Array.from({ length: sectors }, (_, s) => (
                <td key={s} className="pr-3">
                  {l.sectors[s] ? shortTime(l.sectors[s]) : '–'}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

/** Lets people say which driver they are. */
function Me({ id, race }: { id: string; race: Race }) {
  const { data: session } = useQuery(sessionQuery)
  const link = useLinkDriver(id)
  const [choosing, setChoosing] = useState(false)
  const [driver, setDriver] = useState('')
  const [account, setAccount] = useState<string | null>(null)
  if (!session) return null
  const admin = session.user.isAdmin
  const me = race.people.find((p) => p.me)
  const free = race.people.filter((p) => admin || !p.account || p.me)
  const picked = free.find((p) => p.key === driver)
  if (!free.length) return null
  const name = account ?? (picked?.account || session.user.username)
  return (
    <div className="mt-3 text-sm">
      {me && !admin ? (
        <p className="text-muted">
          {t('races:youAre', { name: me.name })}{' '}
          <button
            type="button"
            className="text-accent underline"
            onClick={() => link.mutate({ driver: me.key, account: '' })}
          >
            {t('races:notMe')}
          </button>
        </p>
      ) : (
        <Button variant="ghost" onClick={() => setChoosing(true)}>
          {admin ? t('races:linkDrivers') : t('races:whichIsYou')}
        </Button>
      )}
      <Dialog
        open={choosing}
        onClose={() => setChoosing(false)}
        title={admin ? t('races:linkDrivers') : t('races:whichIsYou')}
        footer={
          <Button
            disabled={!picked}
            loading={link.isPending}
            onClick={() =>
              link.mutate(
                { driver, account: admin ? name.trim() : session.user.username },
                { onSuccess: () => setChoosing(false) },
              )
            }
          >
            {t('races:save')}
          </Button>
        }
      >
        <div className="flex flex-col gap-4">
          <p className="text-sm text-muted">{t('races:linkHint')}</p>
          <SelectField
            label={t('races:driver')}
            value={driver}
            onChange={(e) => {
              setDriver(e.target.value)
              setAccount(null)
            }}
            options={[
              { value: '', label: t('races:chooseADriver') },
              ...free.map((p) => ({ value: p.key, label: p.account ? `${p.name} (${p.account})` : p.name })),
            ]}
          />
          {admin && picked && (
            <Field
              label={t('races:account')}
              hint={t('races:accountHint')}
              value={name}
              onChange={(e) => setAccount(e.target.value)}
            />
          )}
          {link.error && <Alert tone="critical">{link.error.message}</Alert>}
        </div>
      </Dialog>
    </div>
  )
}

function CorrectDialog({ id, race, onClose }: { id: string; race: Race; onClose: () => void }) {
  const correct = useCorrectRace(id, race.id)
  const [driver, setDriver] = useState('')
  const [kind, setKind] = useState<'disqualify' | 'time'>(race.kind === 'race' ? 'time' : 'disqualify')
  const [seconds, setSeconds] = useState('5')
  const [reason, setReason] = useState('')
  const n = Number(seconds.replace(',', '.'))
  const ready = driver && reason.trim() && (kind === 'disqualify' || (Number.isFinite(n) && n !== 0))
  return (
    <Dialog
      open
      onClose={onClose}
      title={t('races:correct')}
      footer={
        <>
          <Button variant="secondary" onClick={onClose}>
            {t('dialog:cancel')}
          </Button>
          <Button
            disabled={!ready}
            loading={correct.isPending}
            onClick={() =>
              correct.mutate(
                { driver, kind, seconds: kind === 'time' ? n : 0, reason: reason.trim() },
                { onSuccess: onClose },
              )
            }
          >
            {t('races:saveCorrection')}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-4">
        <p className="text-sm text-muted">{t('races:correctHint')}</p>
        <SelectField
          label={t('races:driver')}
          value={driver}
          onChange={(e) => setDriver(e.target.value)}
          options={[
            { value: '', label: t('races:chooseADriver') },
            ...race.people.map((p) => ({ value: p.key, label: p.name })),
          ]}
        />
        <SelectField
          label={t('races:whatToDo')}
          value={kind}
          onChange={(e) => setKind(e.target.value as typeof kind)}
          options={[
            ...(race.kind === 'race' ? [{ value: 'time', label: t('races:changeTime') }] : []),
            { value: 'disqualify', label: t('races:disqualify') },
          ]}
        />
        {kind === 'time' && (
          <Field
            label={t('races:secondsToAdd')}
            hint={t('races:secondsHint')}
            type="number"
            step="any"
            min={-3600}
            max={3600}
            value={seconds}
            onChange={(e) => setSeconds(e.target.value)}
          />
        )}
        <Field
          label={t('races:reason')}
          hint={t('races:reasonHint')}
          value={reason}
          maxLength={500}
          onChange={(e) => setReason(e.target.value)}
        />
        {correct.error && <Alert tone="critical">{correct.error.message}</Alert>}
      </div>
    </Dialog>
  )
}

function Remove({ id, race }: { id: string; race: Race }) {
  const remove = useDeleteRace(id)
  const navigate = useNavigate()
  const [asking, setAsking] = useState(false)
  return (
    <div>
      <Button variant="ghost" icon={<Trash2 className="size-4" />} onClick={() => setAsking(true)}>
        {t('races:deleteResult')}
      </Button>
      <ConfirmDialog
        open={asking}
        onClose={() => setAsking(false)}
        onConfirm={() =>
          remove.mutate(race.id, {
            onSuccess: () => void navigate({ to: '/instances/$id/results', params: { id } }),
          })
        }
        title={t('races:deleteTitle')}
        confirmLabel={t('races:deleteResult')}
        danger
        pending={remove.isPending}
        error={remove.error?.message}
      >
        <p>{t('races:deleteBody')}</p>
      </ConfirmDialog>
    </div>
  )
}
