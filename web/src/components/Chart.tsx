// SPDX-License-Identifier: AGPL-3.0-or-later
import { useEffect, useLayoutEffect, useRef } from 'react'
import uPlot from 'uplot'
import 'uplot/dist/uPlot.min.css'
import { useDark } from '../lib/theme'

export interface Series {
  label: string
  /** A CSS colour or a var(--…) token. */
  color: string
  values: (number | null)[]
  /** Draw as a faint band (e.g. the maximum behind the average). */
  faint?: boolean
}

function cssColor(c: string, el: HTMLElement): string {
  const m = /^var\((--[\w-]+)\)$/.exec(c)
  return m ? getComputedStyle(el).getPropertyValue(m[1]!).trim() || '#888' : c
}

/** A small time-series line chart that follows its container's width. */
export function Chart({
  times,
  series,
  format,
  height = 180,
  label,
}: {
  /** Unix seconds. */
  times: number[]
  series: Series[]
  format: (v: number) => string
  height?: number
  label: string
}) {
  const box = useRef<HTMLDivElement>(null)
  const plot = useRef<uPlot | null>(null)
  const fmt = useRef(format)
  // Colours are read when the chart is made.
  const dark = useDark()
  useLayoutEffect(() => {
    fmt.current = format
  })

  // Re-create the chart when the set of series changes; otherwise only
  // update its data.
  const shape = series.map((s) => `${s.label}:${s.color}:${s.faint ? 1 : 0}`).join('|')
  useEffect(() => {
    const el = box.current
    if (!el) return
    const muted = cssColor('var(--hk-muted)', el)
    const grid = cssColor('var(--hk-border)', el)
    const axis: uPlot.Axis = {
      stroke: muted,
      grid: { stroke: grid, width: 1 },
      ticks: { stroke: grid, width: 1 },
      font: '11px ui-sans-serif, system-ui, sans-serif',
    }
    const opts: uPlot.Options = {
      width: el.clientWidth || 300,
      height,
      legend: { show: true, live: true },
      cursor: { drag: { x: false, y: false }, points: { size: 6 } },
      scales: { x: { time: true }, y: { range: (_u, _min, max) => [0, max > 0 ? max * 1.1 : 1] } },
      axes: [axis, { ...axis, size: 60, values: (_u, vals) => vals.map((v) => fmt.current(v)) }],
      series: [
        {},
        ...series.map((s) => {
          const color = cssColor(s.color, el)
          return {
            label: s.label,
            stroke: color,
            width: s.faint ? 1 : 2,
            alpha: s.faint ? 0.5 : 1,
            fill: s.faint ? undefined : color + '22',
            points: { show: false },
            spanGaps: false,
            value: (_u: uPlot, v: number | null) => (v == null ? '–' : fmt.current(v)),
          } satisfies uPlot.Series
        }),
      ],
    }
    const u = new uPlot(opts, [[], ...series.map(() => [])] as uPlot.AlignedData, el)
    plot.current = u
    const ro = new ResizeObserver(() => u.setSize({ width: el.clientWidth, height }))
    ro.observe(el)
    return () => {
      ro.disconnect()
      u.destroy()
      plot.current = null
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps -- shape stands for series
  }, [shape, height, dark])

  useEffect(() => {
    plot.current?.setData([times, ...series.map((s) => s.values)] as uPlot.AlignedData)
  }, [times, series, shape, dark])

  return <div ref={box} role="img" aria-label={label} className="hk-chart w-full" />
}
