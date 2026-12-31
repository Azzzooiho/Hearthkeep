// SPDX-License-Identifier: AGPL-3.0-or-later
import clsx from 'clsx'
import type { Shelf, ShelfServer } from '../api/memory'
import { formatMemory } from '../lib/format'
import { bookColor, bookHeight } from '../lib/books'
import { useWidth } from '../lib/useWidth'
import { t } from '../lib/i18n'

/**
 * The machine's memory as a shelf. Everything is drawn to scale; what does
 * not fit slides off the end.
 */
export function MemoryShelf({ shelf, chosen, answer }: { shelf: Shelf; chosen: string[]; answer: string }) {
  const [box, full] = useWidth<HTMLDivElement>()
  const width = full - 24 // the wall beside the shelf
  const books = shelf.servers.filter((s) => chosen.includes(s.id))
  const squeezable = books.filter((b) => b.compress).reduce((n, b) => n + b.sizeBytes, 0)
  const squeezed = Math.min(squeezable, shelf.answer.squeezedBytes)
  const thick = (b: ShelfServer) => b.sizeBytes - (b.compress ? (squeezed * b.sizeBytes) / squeezable : 0)
  const stones = shelf.systemBytes + shelf.reserveBytes
  const needed = stones + books.reduce((n, b) => n + thick(b), 0)
  const scale = width / Math.max(shelf.totalBytes, needed * 1.03)
  const plank = shelf.totalBytes * scale
  const free = Math.max(0, shelf.totalBytes - needed) * scale
  const label = t('shelf:picture', {
    books: [
      `${t('shelf:system')} ${formatMemory(stones)}`,
      ...books.map((b) => t('shelf:bookSize', { name: b.name, size: formatMemory(b.sizeBytes) })),
    ].join(', '),
    answer,
  })
  // Where each book starts, and where the last one ends.
  const starts = books.reduce((at, b) => [...at, at.at(-1)! + thick(b) * scale], [stones * scale])
  const end = starts.at(-1)!
  return (
    <div ref={box} role="img" aria-label={label} className="timber overflow-hidden rounded-2xl px-3 pt-6 pb-4">
      <div className="relative h-[150px]" aria-hidden>
        <Stones width={stones * scale} />
        {books.map((b, n) => {
          const w = Math.max(5, thick(b) * scale - 2)
          const i = shelf.servers.indexOf(b)
          const at = starts[n]!
          const over = at + w / 2 > plank
          return (
            <div
              key={b.id}
              className="absolute bottom-0 origin-bottom-left rounded-t-[3px] transition-[left,width,transform] duration-300 motion-reduce:transition-none"
              style={{
                left: at,
                width: w,
                height: bookHeight(i),
                background: bookColor(shelf.servers, b.id),
                transform: over ? 'translate(3px, 12px) rotate(7deg)' : undefined,
                boxShadow: 'inset 3px 0 0 #ffffff2b, inset -4px 0 0 #00000033',
              }}
            >
              <span className="absolute inset-x-0 top-3 h-[3px] bg-[#f5d9a8] opacity-70" />
              <span className="absolute inset-x-0 bottom-3 h-[3px] bg-[#f5d9a8] opacity-70" />
              {b.compress && squeezed > 0 && <Strap />}
              {w >= 18 && (
                <span className="absolute inset-x-1.5 top-5 bottom-5 flex flex-col items-center justify-center overflow-hidden text-white [text-shadow:0_1px_2px_#0009]">
                  <span
                    className={clsx(
                      'max-h-full max-w-full overflow-hidden font-display leading-tight text-ellipsis',
                      w < 96 && 'whitespace-nowrap [writing-mode:vertical-rl]',
                      w >= 96 && 'line-clamp-2 text-center text-lg break-words',
                      w < 26 ? 'text-xs' : w < 96 && 'text-[15px]',
                    )}
                  >
                    {b.name}
                  </span>
                  {w >= 96 && !(b.compress && squeezed > 0) && (
                    <span className="text-sm tabular-nums">{formatMemory(b.sizeBytes)}</span>
                  )}
                </span>
              )}
            </div>
          )
        })}
        {free >= 150 && <Cat left={end + free / 2 - 44} />}
        {free >= 74 && (
          <span
            className="absolute text-center text-sm font-medium text-fg tabular-nums"
            style={{ left: end, width: free, bottom: free >= 150 ? 58 : 60 }}
          >
            {t('shelf:leftShort', { size: formatMemory(Math.max(0, shelf.answer.leftBytes)) })}
          </span>
        )}
      </div>
      {/* the plank, as long as the machine's memory */}
      <div className="relative" style={{ width: plank }} aria-hidden>
        <div className="h-3 rounded-[2px] bg-[#9a6238] shadow-[inset_0_2px_0_#c08552,0_3px_6px_#0006]" />
        <svg viewBox="0 0 24 20" className="absolute top-3 left-4 h-5 w-6 fill-[#6b4023]">
          <path d="M0 0h24v4C12 4 6 10 4 20H0z" />
        </svg>
        <svg viewBox="0 0 24 20" className="absolute top-3 right-4 h-5 w-6 -scale-x-100 fill-[#6b4023]">
          <path d="M0 0h24v4C12 4 6 10 4 20H0z" />
        </svg>
        <p className="pt-3 text-center text-xs text-muted tabular-nums">
          {t('shelf:end', { size: formatMemory(shelf.totalBytes) })}
        </p>
      </div>
    </div>
  )
}

/** What the machine itself needs: the hearth's own stones. */
function Stones({ width }: { width: number }) {
  const w = Math.max(4, width - 2)
  return (
    <svg className="absolute bottom-0 left-0" width={w} height={112} aria-hidden>
      <defs>
        <pattern id="hk-stones" width="34" height="28" patternUnits="userSpaceOnUse">
          <rect width="34" height="28" fill="#4f4038" />
          <rect x="1" y="1" width="20" height="12" rx="3" fill="#8a7769" />
          <rect x="23" y="1" width="10" height="12" rx="3" fill="#75645a" />
          <rect x="1" y="15" width="9" height="12" rx="3" fill="#75645a" />
          <rect x="12" y="15" width="21" height="12" rx="3" fill="#968273" />
        </pattern>
      </defs>
      <rect width={w} height={112} rx={3} fill="url(#hk-stones)" />
    </svg>
  )
}

/** Compressed memory: a belt that holds a book tight. */
function Strap() {
  return (
    <span className="absolute inset-x-[-1px] top-1/2 h-2.5 -translate-y-1/2 bg-[#3a2117]">
      <span className="absolute top-[-2px] left-1/2 h-3.5 w-3 -translate-x-1/2 rounded-[2px] border-2 border-[#f5d9a8]" />
    </span>
  )
}

/** There is room for a cat. */
function Cat({ left }: { left: number }) {
  return (
    <svg viewBox="0 0 88 44" width={88} height={44} className="absolute -bottom-px" style={{ left }} aria-hidden>
      <path
        d="M8 44C2 30 12 14 34 12c10-1 18 2 25 7 1-5 2-9 4-13l6 6c3-.6 6-.5 8 .2l6-5c1 5 1 9 0 13 4 7 1 16-7 20-3 2-6 3.800-10 3.800z"
        fill="#c98a4f"
      />
      <path d="M8 44c-4-3-6-9-2-13 2 6 8 9 18 9h28c4 0 6 4 2 4z" fill="#a96f3a" />
      <path
        d="M66 24c1.500 1.600 3.500 1.600 5 0M76 25c1.300 1.500 3 1.500 4.300 0M73 29l1.500 1.500L76 29"
        fill="none"
        stroke="#3a2117"
        strokeWidth="1.600"
        strokeLinecap="round"
      />
      <path
        d="M26 14c-2 4-2 8 0 11M36 12.500c-2 4-2 8 0 11M46 13.500c-2 4-2 7 0 10"
        fill="none"
        stroke="#a96f3a"
        strokeWidth="2.500"
        strokeLinecap="round"
      />
    </svg>
  )
}
