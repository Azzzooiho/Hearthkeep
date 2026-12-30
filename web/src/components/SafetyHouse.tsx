// SPDX-License-Identifier: AGPL-3.0-or-later
import clsx from 'clsx'
import type { SafetyStatus } from '../api/safety'

export interface House {
  /** The front door is the panel, the fence keeps game servers in, the number is the home's address. */
  door: SafetyStatus
  fence: SafetyStatus
  number: SafetyStatus
}

/** Boards of a fence that is down: where they lie, and how. */
const fallen = [
  [16, 182, -8],
  [40, 184, 38],
  [92, 183, 84],
  [116, 184, 12],
  [226, 184, -70],
  [262, 183, -14],
  [300, 184, 24],
]
const pickets = [18, 36, 54, 72, 90, 108, 126, 214, 232, 250, 268, 286, 304]

/** The house at night: the door, the fence and the number show what the check found. */
export function SafetyHouse({ door, fence, number, label }: House & { label: string }) {
  const shut = door === 'ok'
  const up = fence === 'ok' || fence === 'warn'
  const lit = number === 'warn' || number === 'bad'
  return (
    <svg viewBox="0 0 322 190" role="img" aria-label={label} className="block h-auto w-full max-w-md">
      <circle cx="272" cy="34" r="13" fill="#f5d9a8" />
      <circle cx="278" cy="30" r="12" fill="var(--hk-surface)" />
      <g fill="#c9a88c">
        <circle cx="38" cy="30" r="1.3" />
        <circle cx="84" cy="16" r="1" />
        <circle cx="228" cy="18" r="1.2" />
        <circle cx="304" cy="66" r="1" />
        <circle cx="22" cy="72" r="1" />
      </g>
      {/* walls, chimney, roof */}
      <path d="M208 40h16v36h-16z" fill="#4d2c1d" />
      <path d="M94 84h152v82H94z" fill="#5d3826" />
      <path d="M94 98h152M94 114h152M94 130h152M94 146h152" stroke="#4d2c1d" strokeWidth="1.5" />
      <path d="M170 28 78 88h184z" fill="#8a4423" />
      <path d="M170 28 78 88h12l80-52 80 52h12z" fill="#a9572e" />
      {/* the fire is on */}
      <g fill="#f5b67a">
        <rect x="108" y="102" width="30" height="28" rx="2" />
        <rect x="208" y="102" width="26" height="28" rx="2" />
      </g>
      <path d="M123 102v28M108 116h30M221 102v28M208 116h26" stroke="#3a2117" strokeWidth="2.5" />
      {/* the door */}
      <rect x="154" y="104" width="36" height="62" rx="2" fill={shut ? '#3a2117' : '#f5b67a'} />
      {shut ? (
        <>
          <rect x="156.5" y="106.5" width="31" height="59.5" rx="1.5" fill="#b84f17" />
          <path d="M166 107v59M178 107v59" stroke="#8f3a0f" strokeWidth="1.5" />
          <circle cx="183" cy="138" r="2.2" fill="#f5d9a8" />
        </>
      ) : door === 'bad' ? (
        <>
          <path d="M154 166h36l30 24h-92z" fill="#f5b67a" opacity=".3" />
          <path d="M154 104l-20 9v64l20-11z" fill="#b84f17" />
          <circle cx="139" cy="144" r="2" fill="#f5d9a8" />
        </>
      ) : (
        <>
          <path d="M181 166h9l22 24h-20z" fill="#f5b67a" opacity=".3" />
          <path d="M154 104l27 4v66l-27-8z" fill="#b84f17" />
          <circle cx="176" cy="141" r="2.2" fill="#f5d9a8" />
        </>
      )}
      {/* the house number */}
      {lit && <circle cx="199" cy="96" r="15" fill="#fbbf24" opacity=".22" />}
      <rect x="192" y="90" width="14" height="11" rx="1.5" fill={lit ? '#fbbf24' : '#3a2117'} />
      <path
        d="M196 98.5v-6l-1.5 1M200 93.5c0-1.5 3-1.5 3 .3 0 1.7-3 2.700-3 4.700h3.2"
        fill="none"
        stroke={lit ? '#3a2117' : '#5d3826'}
        strokeWidth="1.2"
      />
      <rect y="166" width="322" height="24" rx="6" fill="#3a2117" />
      <path d="M154 166h36l22 24h-80z" fill={shut ? '#4d2c1d' : '#7a4a2c'} />
      {/* the fence */}
      <g className={clsx(up ? 'text-[#e3c79f]' : 'text-[#a98a68]')} fill="currentColor">
        {up ? (
          <>
            <path d="M10 156h124v4H10zM10 170h124v4H10zM206 156h108v4H206zM206 170h108v4H206z" />
            {pickets
              .filter((x) => fence === 'ok' || (x !== 250 && x !== 268))
              .map((x) => (
                <path key={x} d={`M${x - 4} 182v-30l4-6 4 6v30z`} />
              ))}
          </>
        ) : (
          <>
            <path d="M8 178l60 5v3.5l-60-5zM252 184l62-4v3.5l-62 4z" />
            {fallen.map(([x, y, r]) => (
              <path key={x} d="M-3.5 0v-26l3.5-6 3.5 6V0z" transform={`translate(${x} ${y}) rotate(${r})`} />
            ))}
          </>
        )}
      </g>
    </svg>
  )
}
