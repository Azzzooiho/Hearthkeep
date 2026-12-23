// SPDX-License-Identifier: AGPL-3.0-or-later
import clsx from 'clsx'
import { useEffect, useLayoutEffect, useRef } from 'react'
import { lightFire, type Fire } from './fire'
import './hearth.css'
import { art } from './roomArt'

/** What a scene shows. Another scene can take the room's place with the same props. */
export interface SceneProps {
  /** How strongly the fire burns, 0 to 1. */
  fire: number
  servers: { id: string; state: 'awake' | 'waking' | 'resting' }[]
  /** First letters and colours of who is playing. */
  friends: { key: string; letter: string; color: string }[]
}

// The drawing's size. It goes on a little further down.
const W = 1200
const H = 616

/** Our own drawing, without any outside text in it. */
const drawn = (art: string) => ({ dangerouslySetInnerHTML: { __html: art } })

/**
 * A cottage room: a lantern for each server, a mug for each friend. Decoration
 * only. Everything that moves is a layer of its own: the browser can move
 * layers without drawing the room again, which keeps phones cool.
 */
export function Room({ fire, servers, friends }: SceneProps) {
  const box = useRef<HTMLDivElement>(null)
  const canvas = useRef<HTMLCanvasElement>(null)
  const burning = useRef<Fire | null>(null)
  const first = useRef(fire)

  useEffect(() => {
    if (!canvas.current) return
    burning.current = lightFire(canvas.current, first.current)
    return () => burning.current?.stop()
  }, [])
  useEffect(() => burning.current?.set(fire), [fire])

  // Fill the box: what does not fit is cut off at the sides or the top.
  useLayoutEffect(() => {
    const el = box.current
    if (!el || typeof ResizeObserver === 'undefined') return
    const place = () => {
      const k = Math.max(el.clientWidth / W, el.clientHeight / H)
      const stage = el.firstElementChild as HTMLElement
      stage.style.transform = `translate(${(el.clientWidth - W * k) / 2}px, ${el.clientHeight - H * k}px) scale(${k})`
    }
    const seen = new ResizeObserver(place)
    seen.observe(el)
    place()
    return () => seen.disconnect()
  }, [])

  const gap = Math.min(120, 380 / Math.max(1, servers.length - 1))
  const lanternAt = (i: number) => 600 + (i - (servers.length - 1) / 2) * gap
  const mugs = Math.min(46, 280 / Math.max(1, friends.length - 1))
  const mugAt = (i: number) => 600 + (i - (friends.length - 1) / 2) * mugs
  const view = { viewBox: `0 0 ${W} ${H}`, className: 'full' }
  return (
    <div ref={box} className="hearth" style={{ '--fire': fire } as React.CSSProperties} aria-hidden data-fire={fire}>
      <div className="stage" style={{ width: W, height: H }}>
        <svg {...view} {...drawn(art.wall)} />
        <div className="window">
          {art.snow.map((s, i) => (
            <svg key={i} viewBox="0 0 200 436" fill="#fff" {...drawn(s)} />
          ))}
        </div>
        <svg {...view}>
          <g {...drawn(art.room)} />
          {servers.map((s, i) => (
            <g
              key={s.id}
              className={clsx(s.state !== 'resting' && s.state)}
              transform={`translate(${lanternAt(i)} 176)`}
            >
              <Lantern />
            </g>
          ))}
        </svg>
        {servers.map(
          (s, i) => s.state === 'waking' && <div key={s.id} className="waking-glow" style={{ left: lanternAt(i) }} />,
        )}
        <svg className="tail" viewBox="26 -16 40 34">
          <path d="M36 9q24 0 18-15" stroke="var(--cat)" strokeWidth="9" fill="none" strokeLinecap="round" />
        </svg>
        <svg className="breath" viewBox="-18 -38 52 40">
          <path d="M-14-22q22-10 44 8" stroke="var(--cat-hi)" strokeWidth="4" fill="none" strokeLinecap="round" />
        </svg>
        <div className="flicker" />
        {art.motes.map((m, i) => (
          <svg key={i} className="motes" viewBox="0 0 540 280" fill="#ffd9a0" {...drawn(m)} />
        ))}
        <canvas ref={canvas} width={260} height={220} />
        <svg {...view}>
          <g {...drawn(art.front)} />
          {friends.map((f, i) => (
            <g key={f.key} transform={`translate(${mugAt(i)} 512)`}>
              <Mug letter={f.letter} color={f.color} />
            </g>
          ))}
        </svg>
        {friends.length > 0 && (
          <svg className="steam" viewBox="0 0 1200 44">
            {friends.map((f, i) => (
              <path
                key={f.key}
                d="M-5 34q-5-7 0-13t0-13M5 34q5-7 0-13t0-13"
                transform={`translate(${mugAt(i)} 0)`}
                strokeWidth="2.5"
                strokeLinecap="round"
              />
            ))}
          </svg>
        )}
      </div>
    </div>
  )
}

function Lantern() {
  return (
    <>
      <circle className="halo" cy="-30" r="58" fill="url(#lg)" />
      <path d="M-9-60a9 9 0 0 1 18 0" fill="none" stroke="var(--iron)" strokeWidth="3" />
      <path d="M-17-50 0-61 17-50Z" fill="var(--iron)" />
      <rect x="-14" y="-50" width="28" height="42" rx="3" fill="var(--pane)" />
      <path className="wick" d="M0-14c-7 0-9-6-7-11s6-7 6-14c5 5 9 9 9 15s-3 10-8 10Z" fill="#ffc65c" />
      <path d="M-14-50v42M0-50v42M14-50v42" stroke="var(--iron)" strokeWidth="2.5" />
      <rect x="-18" y="-9" width="36" height="9" rx="2" fill="var(--iron)" />
    </>
  )
}

function Mug({ letter, color }: { letter: string; color: string }) {
  return (
    <>
      <ellipse cx="2" cy="31" rx="20" ry="4" opacity=".3" />
      <path d="M15 8q13 0 12 9t-13 8" fill="none" stroke={color} strokeWidth="5" />
      <path d="M-15 0h31v23q0 7-7 7H-8q-7 0-7-7Z" fill={color} />
      <path d="M8 0h8v23q0 7-7 7H4q4-3 4-9Z" opacity=".18" />
      <ellipse cx=".5" rx="15.5" ry="4" fill="#3a1d10" />
      <text y="20" textAnchor="middle" fontSize="14" fontWeight="700" fill="#fff">
        {letter}
      </text>
    </>
  )
}
