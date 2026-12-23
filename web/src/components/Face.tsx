// SPDX-License-Identifier: AGPL-3.0-or-later
import clsx from 'clsx'
import { useState } from 'react'

/** A player's face from their skin, or the first letter of their name. */
export function Face({ src, name, className = 'size-9' }: { src?: string; name: string; className?: string }) {
  const [broken, setBroken] = useState('')
  const box = clsx('shrink-0 rounded-lg', className)
  if (!src || broken === src)
    return (
      <span
        aria-hidden
        className={clsx(box, 'inline-flex items-center justify-center bg-accent/15 font-semibold text-accent')}
      >
        {[...name.replace(/^[.*]/, '')][0]?.toUpperCase()}
      </span>
    )
  return <img src={src} alt="" className={clsx(box, '[image-rendering:pixelated]')} onError={() => setBroken(src)} />
}
