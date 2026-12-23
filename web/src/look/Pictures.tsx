// SPDX-License-Identifier: AGPL-3.0-or-later
import { Flame } from 'lucide-react'
import { icons, type Look } from './look'
import { sceneUrl } from './scenes'

export function Banner({
  look,
  base,
  src,
  className = '',
}: {
  look: Pick<Look, 'banner' | 'version'>
  base: string
  src?: string
  className?: string
}) {
  const url = look.banner === 'own' ? (src ?? `${base}/banner?v=${look.version}`) : sceneUrl(look.banner)
  // Decoration: the name and tagline are next to it.
  return <img src={url} alt="" className={`block w-full bg-surface-2 object-cover ${className}`} />
}

export function ServerIcon({
  look,
  base,
  src,
  className = 'size-12 rounded-xl',
}: {
  look: Pick<Look, 'icon' | 'version'>
  base: string
  src?: string
  className?: string
}) {
  if (look.icon === 'own')
    return (
      <img
        src={src ?? `${base}/icon?v=${look.version}`}
        alt=""
        className={`shrink-0 bg-surface-2 object-cover ${className}`}
      />
    )
  const Icon = icons[look.icon] ?? Flame
  return (
    <span
      className={`inline-flex shrink-0 items-center justify-center bg-accent text-accent-fg ${className}`}
      aria-hidden
    >
      <Icon className="size-3/5" strokeWidth={1.8} />
    </span>
  )
}
