// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import clsx from 'clsx'
import { CheckCircle2, CircleAlert, XCircle } from 'lucide-react'
import { useState } from 'react'
import { shelfQuery, type Shelf } from '../api/memory'
import { MemoryShelf } from '../components/MemoryShelf'
import { Alert, Button, Card, CardTitle, Spinner } from '../components/ui'
import { bookColor } from '../lib/books'
import { formatMemory } from '../lib/format'
import { t } from '../lib/i18n'

function verdict(s: Shelf, count: number) {
  const { fit, leftBytes, squeezedBytes } = s.answer
  const size = formatMemory(Math.abs(leftBytes))
  const squeezed = squeezedBytes > 0 ? ' ' + t('shelf:squeezed', { size: formatMemory(squeezedBytes) }) : ''
  if (fit === 'no')
    return {
      icon: XCircle,
      tone: 'text-danger',
      title: count === 1 ? t('shelf:noOne') : t('shelf:no'),
      text: t('shelf:over', { size }) + squeezed,
    }
  if (fit === 'tight')
    return {
      icon: CircleAlert,
      tone: 'text-warn',
      title: t('shelf:tight'),
      text: t('shelf:leftTight', { size }) + squeezed,
    }
  const title = count === 0 ? t('shelf:fitsNone') : count === 1 ? t('shelf:fitsOne') : t('shelf:fits')
  return { icon: CheckCircle2, tone: 'text-ok', title, text: t('shelf:left', { size }) + squeezed }
}

/** Admin page: which servers can run at the same time. */
export function ShelfPage() {
  // null shows what runs now, until something is ticked.
  const [picked, setPicked] = useState<string[] | null>(null)
  const { data, error, isPlaceholderData } = useQuery(shelfQuery(picked))
  return (
    <div className="flex flex-col gap-5">
      <div>
        <h1 className="text-3xl leading-tight">{t('nav:whatFits')}</h1>
        <p className="mt-1 max-w-prose text-muted">{t('shelf:intro')}</p>
      </div>
      {!data ? (
        error ? (
          <Alert tone="critical">{error.message}</Alert>
        ) : (
          <Spinner />
        )
      ) : !data.known ? (
        <Alert tone="warning">{t('shelf:unknown')}</Alert>
      ) : (
        <Loaded
          shelf={data}
          chosen={picked ?? data.chosen}
          asking={isPlaceholderData}
          own={!!picked}
          pick={setPicked}
        />
      )}
    </div>
  )
}

function Loaded({
  shelf,
  chosen,
  asking,
  own,
  pick,
}: {
  shelf: Shelf
  chosen: string[]
  asking: boolean
  own: boolean
  pick: (ids: string[] | null) => void
}) {
  const v = verdict(shelf, chosen.length)
  const name = (id: string) => shelf.servers.find((s) => s.id === id)?.name ?? id
  const same = (a: string[]) => a.length === chosen.length && a.every((id) => chosen.includes(id))
  return (
    <>
      <div className="flex flex-col gap-3">
        <MemoryShelf shelf={shelf} chosen={chosen} answer={`${v.title}. ${v.text}`} />
        <div role="status" className={clsx('flex items-start gap-3', asking && 'opacity-60')}>
          <v.icon className={clsx('mt-1 size-6 shrink-0', v.tone)} aria-hidden />
          <div>
            <p className="font-display text-2xl leading-snug">{v.title}</p>
            <p className="text-muted">{v.text}</p>
          </div>
        </div>
      </div>

      <div className="grid items-start gap-4 lg:grid-cols-2">
        <Card>
          <CardTitle
            action={
              own && (
                <Button variant="secondary" onClick={() => pick(null)}>
                  {t('shelf:showRunning')}
                </Button>
              )
            }
          >
            {t('shelf:choose')}
          </CardTitle>
          {shelf.servers.length === 0 && <p className="text-muted">{t('shelf:none')}</p>}
          <ul className="rows flex flex-col">
            {shelf.servers.map((s) => (
              <li key={s.id} className="flex items-center gap-3 border-b border-border last:border-0">
                <label className="flex min-h-14 min-w-0 flex-1 cursor-pointer items-center gap-3">
                  <input
                    type="checkbox"
                    className="size-5 shrink-0 accent-accent"
                    checked={chosen.includes(s.id)}
                    onChange={(e) => pick(e.target.checked ? [...chosen, s.id] : chosen.filter((id) => id !== s.id))}
                  />
                  <span
                    className="h-7 w-2.5 shrink-0 rounded-[2px]"
                    style={{ background: bookColor(shelf.servers, s.id) }}
                    aria-hidden
                  />
                  <span className="min-w-0 flex-1">
                    <span className="block truncate font-medium">{s.name}</span>
                    {s.running && <span className="block text-sm text-muted">{t('shelf:runningNow')}</span>}
                  </span>
                  <span className="tabular-nums">{formatMemory(s.sizeBytes)}</span>
                </label>
                {!!s.smallerBytes && (
                  <Link
                    to="/instances/$id"
                    params={{ id: s.id }}
                    className="inline-flex min-h-11 items-center text-sm font-medium text-accent"
                  >
                    {t('shelf:smaller', { size: formatMemory(s.smallerBytes) })}
                  </Link>
                )}
              </li>
            ))}
            <li className="flex min-h-14 items-center gap-3">
              <span className="w-5 shrink-0" />
              <span className="h-7 w-2.5 shrink-0 rounded-[2px] bg-[#8a7769]" aria-hidden />
              <span className="min-w-0 flex-1">
                <span className="block font-medium">{t('shelf:system')}</span>
                <span className="block text-sm text-muted">{t('shelf:systemHint')}</span>
              </span>
              <span className="tabular-nums">{formatMemory(shelf.systemBytes + shelf.reserveBytes)}</span>
            </li>
          </ul>
        </Card>

        <div className="flex flex-col gap-4">
          {shelf.combinations.length > 0 && shelf.servers.length > 1 && (
            <Card>
              <CardTitle>{t('shelf:ideas')}</CardTitle>
              <p className="mb-3 text-sm text-muted">{t('shelf:ideasHint')}</p>
              <ul className="flex flex-col gap-2">
                {shelf.combinations.map((c) => (
                  <li key={c.join()}>
                    <button
                      type="button"
                      aria-pressed={same(c)}
                      onClick={() => pick(c)}
                      className={clsx(
                        'flex min-h-11 w-full items-center gap-3 rounded-lg border px-3 py-2 text-left',
                        same(c) ? 'border-accent bg-surface-2' : 'border-border hover:border-accent',
                      )}
                    >
                      <span className="flex shrink-0 items-end gap-0.5" aria-hidden>
                        {c.map((id) => (
                          <span
                            key={id}
                            className="h-6 w-2 rounded-[1px]"
                            style={{ background: bookColor(shelf.servers, id) }}
                          />
                        ))}
                      </span>
                      <span className="font-medium">{c.map(name).join(' + ')}</span>
                    </button>
                  </li>
                ))}
              </ul>
            </Card>
          )}
          <Card>
            <CardTitle>{t('shelf:whyTitle')}</CardTitle>
            <div className="flex max-w-prose flex-col gap-2 text-sm">
              <p>{t('shelf:why', { total: formatMemory(shelf.totalBytes) })}</p>
              <p>{t('shelf:why2')}</p>
              <p className="text-muted">{t('shelf:same')}</p>
            </div>
          </Card>
        </div>
      </div>
    </>
  )
}
