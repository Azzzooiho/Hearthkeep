// SPDX-License-Identifier: AGPL-3.0-or-later
import clsx from 'clsx'
import { useEffect, useLayoutEffect, useRef } from 'react'
import { lightFire, type Fire } from './fire'
import './hearth.css'
import { roomBack, roomFront } from './roomArt'

/** What a scene shows. Another scene can take the room's place with the same props. */
export interface SceneProps {
  /** How strongly the fire burns, 0 to 1. */
  fire: number
  servers: { id: string; state: 'awake' | 'waking' | 'resting' }[]
  /** First letters and colours of who is playing. */
  friends: { key: string; letter: string; color: string }[]
}

const W = 1200
const H = 640
// The canvas covers this part of the drawing: the inside of the fireplace.
const hole = { x: 490, y: 266, w: 220, h: 252 }

/** A cottage room: a lantern for each server, a mug for each friend. Decoration only. */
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

  // The drawing is cropped to fill the box; keep the fire in the fireplace.
  useLayoutEffect(() => {
    const el = box.current
    const c = canvas.current
    if (!el || !c || typeof ResizeObserver === 'undefined') return
    const place = () => {
      const k = Math.max(el.clientWidth / W, el.clientHeight / H)
      c.style.left = `${(el.clientWidth - W * k) / 2 + hole.x * k}px`
      c.style.top = `${el.clientHeight - H * k + hole.y * k}px`
      c.style.width = `${hole.w * k}px`
      c.style.height = `${hole.h * k}px`
    }
    const seen = new ResizeObserver(place)
    seen.observe(el)
    place()
    return () => seen.disconnect()
  }, [])
  useEffect(() => {
    const pause = () => box.current?.classList.toggle('paused', document.hidden)
    document.addEventListener('visibilitychange', pause)
    return () => document.removeEventListener('visibilitychange', pause)
  }, [])

  const gap = Math.min(120, 380 / Math.max(1, servers.length - 1))
  const mugs = Math.min(46, 280 / Math.max(1, friends.length - 1))
  const view = { viewBox: `0 0 ${W} ${H}`, preserveAspectRatio: 'xMidYMax slice' }
  return (
    <div ref={box} className="hearth" style={{ '--fire': fire } as React.CSSProperties} aria-hidden data-fire={fire}>
      <svg {...view}>
        {/* Our own drawing, without any outside text in it. */}
        <g dangerouslySetInnerHTML={{ __html: roomBack }} />
        {servers.map((s, i) => (
          <g
            key={s.id}
            className={clsx(s.state === 'awake' && 'lit', s.state === 'waking' && 'waking')}
            transform={`translate(${600 + (i - (servers.length - 1) / 2) * gap} 176)`}
          >
            <Lantern />
          </g>
        ))}
      </svg>
      <canvas ref={canvas} width={260} height={220} />
      <svg {...view}>
        <g dangerouslySetInnerHTML={{ __html: roomFront }} />
        {friends.map((f, i) => (
          <g key={f.key} transform={`translate(${600 + (i - (friends.length - 1) / 2) * mugs} 512)`}>
            <Mug letter={f.letter} color={f.color} />
          </g>
        ))}
      </svg>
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
      <path className="steam" d="M-5-6q-5-7 0-13t0-13M5-6q5-7 0-13t0-13" strokeWidth="2.5" strokeLinecap="round" />
      <text y="20" textAnchor="middle" fontSize="14" fontWeight="700" fill="#fff">
        {letter}
      </text>
    </>
  )
}
