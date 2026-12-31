// SPDX-License-Identifier: AGPL-3.0-or-later
import { useState } from 'react'
import type { MemoryAdvice } from '../api/memory'
import { formatMemory, formatMiB } from '../lib/format'
import { useWidth } from '../lib/useWidth'
import { t } from '../lib/i18n'

const shown = 60 // days
const MiB = 1024 ** 2

const day = (at: string) => new Date(at).toLocaleDateString('en', { day: 'numeric', month: 'short' })
const players = (n: number) => t('memoryAdvice:countPlayers', { count: n })

function sentence(p: MemoryAdvice['points'][number]) {
  const need = formatMemory(p.needBytes)
  return p.players
    ? t('memoryAdvice:pointPlayers', { day: day(p.day), need, players: players(p.players) })
    : t('memoryAdvice:point', { day: day(p.day), need })
}

/** Each day's highest real use, under the memory the server has and the suggested one. */
export function NeedChart({ advice }: { advice: MemoryAdvice }) {
  const [box, width] = useWidth<HTMLDivElement>()
  const [at, setAt] = useState<number | null>(null)
  const points = advice.points.slice(-shown)
  if (!points.length) return null
  const change = advice.toMiB !== advice.fromMiB
  const top = Math.max(advice.fromMiB, advice.toMiB, ...points.map((p) => p.needBytes / MiB)) * 1.06
  const height = 168
  const bottom = 20
  const y = (mib: number) => (height - bottom) * (1 - mib / top)
  const slot = Math.min(width / points.length, 44)
  const bar = Math.max(2, Math.min(22, slot - 2))
  const best = points.reduce((b, p, i) => (p.needBytes > points[b]!.needBytes ? i : b), 0)
  const line = (mib: number, text: string, own: boolean) => {
    // Two lines close together put their words on different sides.
    const above = !own || advice.toMiB > advice.fromMiB ? own === advice.toMiB > advice.fromMiB || !change : false
    const under = change && !above
    return (
      <g className={own ? 'text-muted' : 'text-accent'}>
        <line
          x1={0}
          x2={width}
          y1={y(mib)}
          y2={y(mib)}
          stroke="currentColor"
          strokeWidth={2}
          strokeDasharray={own ? '5 4' : undefined}
        />
        <text
          x={width}
          y={y(mib) + (under || y(mib) < 14 ? 14 : -5)}
          textAnchor="end"
          className="fill-fg text-xs font-medium"
          stroke="var(--hk-surface)"
          strokeWidth={4}
          paintOrder="stroke"
        >
          {text}
        </text>
      </g>
    )
  }
  const seen = at === null ? undefined : points[at]
  return (
    <figure className="flex flex-col gap-1">
      <figcaption className="flex flex-wrap justify-between gap-x-4 text-sm">
        <span className="font-medium">{t('memoryAdvice:graph')}</span>
        <span className="text-muted tabular-nums" aria-hidden>
          {seen ? sentence(seen) : t('memoryAdvice:highest', { size: formatMemory(points[best]!.needBytes) })}
        </span>
      </figcaption>
      <div ref={box} className="w-full" onPointerLeave={() => setAt(null)}>
        <svg
          width={width}
          height={height}
          role="img"
          aria-label={t('memoryAdvice:graphLabel', { from: formatMiB(advice.fromMiB) })}
          className="block overflow-visible"
        >
          {points.map((p, i) => {
            const h = Math.max(2, height - bottom - y(p.needBytes / MiB))
            const x = i * slot
            return (
              <g key={p.day} onPointerEnter={() => setAt(i)} onPointerDown={() => setAt(i)}>
                <rect x={x} y={0} width={slot} height={height} fill="transparent" />
                <path
                  d={`M${x} ${height - bottom}v${-h + 4}q0-4 4-4h${Math.max(0, bar - 8)}q4 0 4 4v${h - 4}z`}
                  fill="var(--color-ember-500)"
                  opacity={at === null || at === i ? 1 : 0.45}
                />
              </g>
            )
          })}
          <line x1={0} x2={width} y1={height - bottom} y2={height - bottom} stroke="var(--hk-border)" />
          <text x={0} y={height - 4} className="fill-muted text-xs">
            {day(points[0]!.day)}
          </text>
          {points.length > 3 && slot * points.length > 130 && (
            <text x={slot * points.length} y={height - 4} textAnchor="end" className="fill-muted text-xs">
              {day(points.at(-1)!.day)}
            </text>
          )}
          {line(advice.fromMiB, t('memoryAdvice:now', { size: formatMiB(advice.fromMiB) }), true)}
          {change && line(advice.toMiB, t('memoryAdvice:suggested', { size: formatMiB(advice.toMiB) }), false)}
        </svg>
      </div>
      <details className="text-sm">
        <summary className="flex min-h-11 w-fit cursor-pointer items-center font-medium text-accent">
          {t('memoryAdvice:table')}
        </summary>
        <div className="max-h-64 overflow-y-auto">
          <table className="w-full max-w-sm tabular-nums">
            <thead>
              <tr className="text-left text-muted">
                <th className="font-normal">{t('memoryAdvice:day')}</th>
                <th className="font-normal">{t('memoryAdvice:need')}</th>
                <th className="font-normal">{t('memoryAdvice:playersShort')}</th>
              </tr>
            </thead>
            <tbody>
              {[...points].reverse().map((p) => (
                <tr key={p.day} className="border-t border-border">
                  <td className="py-1">{day(p.day)}</td>
                  <td>{formatMemory(p.needBytes)}</td>
                  <td>{p.players ?? '–'}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </details>
    </figure>
  )
}
