// SPDX-License-Identifier: AGPL-3.0-or-later
import {
  Anchor,
  Car,
  Castle,
  Flag,
  Flame,
  Gem,
  House,
  PawPrint,
  Pickaxe,
  Star,
  Swords,
  Trees,
  type LucideIcon,
} from 'lucide-react'
import type { CSSProperties } from 'react'
import type { Schemas } from '../api/client'
import { known, t } from '../lib/i18n'
import { useDark } from '../lib/theme'
import { accentFor } from './accent'

export type Look = Schemas['LookView']

/** The drawn icons; the names are also in the server's templates/look.go. */
export const icons: Record<string, LucideIcon> = {
  pickaxe: Pickaxe,
  swords: Swords,
  castle: Castle,
  house: House,
  trees: Trees,
  paw: PawPrint,
  car: Car,
  flag: Flag,
  flame: Flame,
  anchor: Anchor,
  gem: Gem,
  star: Star,
}

/** What a server without a tagline of its own says. */
export const defaultTagline = (game: string) => (known(`look:tagline_${game}`) ? t(`look:tagline_${game}`) : '')
export const taglineOf = (look: Look) => look.tagline || defaultTagline(look.game)

/** CSS that gives everything inside a server's page its own accent. */
export function useAccent(look?: Look): CSSProperties | undefined {
  const dark = useDark()
  if (!look) return undefined
  const { accent, on } = accentFor(look.accent, dark)
  return {
    '--hk-accent': accent,
    '--hk-accent-fg': on,
    // Tailwind's own names were worked out on <html>, so set them too.
    '--color-accent': accent,
    '--color-accent-fg': on,
  } as CSSProperties
}

/** Where a look's own pictures are: a server's, or a join page's. */
export const pictureBase = (id: string) => `/api/v1/instances/${encodeURIComponent(id)}/look`
