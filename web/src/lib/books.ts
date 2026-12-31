// SPDX-License-Identifier: AGPL-3.0-or-later
import type { ShelfServer } from '../api/memory'

/** Cloth of the books. Checked for colour blindness in this order; the name is always there too. */
const cloth = ['#c2571b', '#1f8f74', '#b8892a', '#5672b8', '#b04a74', '#6f8a2c']
const heights = [128, 116, 134, 122, 110, 130]

export const bookHeight = (i: number) => heights[i % heights.length]!

/** A server keeps its colour, whatever else is on the shelf. */
export const bookColor = (servers: ShelfServer[], id: string) =>
  cloth[
    Math.max(
      0,
      servers.findIndex((s) => s.id === id),
    ) % cloth.length
  ]!
