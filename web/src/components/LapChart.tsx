// SPDX-License-Identifier: AGPL-3.0-or-later
import clsx from 'clsx'
import { useState } from 'react'
import type { Race } from '../api/racing'
import { t } from '../lib/i18n'

const rowHeight = 24
const top = 26

/**
 * Everyone's position after each lap. Up to dozens of lines cannot be told
 * apart by colour, so all are quiet and the chosen one stands out.
 */
export function LapChart({ race, driver }: { race: Race; driver: (row: number) => string }) {
  const rows = race.rows.map((r, i) => ({ i, places: r.places })).filter((r) => r.places.length > 0)
  const [chosen, setChosen] = useState(rows[0]?.i ?? 0)
  const [at, setAt] = useState<number | null>(null)
  const laps = Math.max(0, ...rows.map((r) => r.places.length))
  if (rows.length < 2 || laps < 2) return null
  const width = 600
  const left = 26
  const x = (lap: number) => left + ((lap - 1) / (laps - 1)) * (width - left - 12)
  const y = (place: number) => top + (place - 0.5) * rowHeight
  const height = top + rows.length * rowHeight + 4
  const every = Math.max(1, Math.ceil(laps / 12))
  const ticks = Array.from({ length: laps }, (_, i) => i + 1).filter((l) => l === 1 || l % every === 0)
  const mine = rows.find((r) => r.i === chosen)
  const lap = at === null ? null : Math.min(laps, Math.max(1, at))
  const line = (places: number[]) => places.map((p, i) => `${i ? 'L' : 'M'}${x(i + 1)} ${y(p)}`).join('')
  return (
    <div>
      <p className="mb-2 min-h-5 text-sm" role="status">
        <span className="font-medium">{driver(chosen)}</span>{' '}
        <span className="text-muted">
          {lap && mine?.places[lap - 1]
            ? t('races:placeAfterLap', { place: mine.places[lap - 1], lap })
            : t('races:fromTo', { from: mine?.places[0], to: mine?.places.at(-1) })}
        </span>
      </p>
      <div className="flex gap-2">
        <svg
          viewBox={`0 0 ${width} ${height}`}
          preserveAspectRatio="none"
          style={{ height }}
          className="min-w-0 grow"
          role="img"
          aria-label={t('races:chartLabel')}
          onPointerMove={(e) => {
            const box = e.currentTarget.getBoundingClientRect()
            const px = ((e.clientX - box.left) / box.width) * width
            setAt(Math.round(1 + ((px - left) / (width - left - 12)) * (laps - 1)))
          }}
          onPointerLeave={() => setAt(null)}
        >
          {ticks.map((l) => (
            <line
              key={l}
              x1={x(l)}
              x2={x(l)}
              y1={top - 4}
              y2={height}
              stroke="var(--hk-border)"
              vectorEffect="non-scaling-stroke"
            />
          ))}
          {lap && (
            <line
              x1={x(lap)}
              x2={x(lap)}
              y1={top - 4}
              y2={height}
              stroke="var(--hk-muted)"
              vectorEffect="non-scaling-stroke"
            />
          )}
          {rows.map((r) => (
            <g key={r.i} onPointerDown={() => setChosen(r.i)} className="cursor-pointer">
              <path
                d={line(r.places)}
                fill="none"
                stroke="transparent"
                strokeWidth={14}
                vectorEffect="non-scaling-stroke"
              />
              {r.i !== chosen && (
                <path
                  d={line(r.places)}
                  fill="none"
                  stroke="var(--hk-muted)"
                  strokeOpacity={0.45}
                  strokeWidth={1.5}
                  strokeLinejoin="round"
                  vectorEffect="non-scaling-stroke"
                />
              )}
            </g>
          ))}
          {mine && (
            <path
              d={line(mine.places)}
              fill="none"
              stroke="var(--hk-accent)"
              strokeWidth={3}
              strokeLinejoin="round"
              vectorEffect="non-scaling-stroke"
            />
          )}
        </svg>
        <ol className="w-28 shrink-0 text-xs sm:w-40" style={{ paddingTop: top }} aria-label={t('races:chooseADriver')}>
          {rows
            .toSorted((a, b) => b.places.length - a.places.length || a.places.at(-1)! - b.places.at(-1)!)
            .map((r) => (
              <li key={r.i} style={{ height: rowHeight }}>
                <button
                  type="button"
                  aria-pressed={r.i === chosen}
                  onClick={() => setChosen(r.i)}
                  className={clsx(
                    'h-full w-full truncate rounded px-1 text-left hover:bg-surface-2',
                    r.i === chosen ? 'font-semibold text-fg' : 'text-muted',
                  )}
                >
                  {driver(r.i)}
                </button>
              </li>
            ))}
        </ol>
      </div>
      <p className="mt-1 text-xs text-muted">{t('races:chartAxes', { count: laps })}</p>
    </div>
  )
}
