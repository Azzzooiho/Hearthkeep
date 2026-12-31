// SPDX-License-Identifier: AGPL-3.0-or-later
import { useLayoutEffect, useRef, useState } from 'react'

/** The width of an element in pixels, for drawings that must keep their text readable. */
export function useWidth<T extends HTMLElement>(start = 320) {
  const ref = useRef<T>(null)
  const [width, setWidth] = useState(start)
  useLayoutEffect(() => {
    const el = ref.current
    if (!el) return
    const read = () => setWidth(el.clientWidth || start)
    read()
    const ro = new ResizeObserver(read)
    ro.observe(el)
    return () => ro.disconnect()
  }, [start])
  return [ref, width] as const
}
