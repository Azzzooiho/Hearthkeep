// SPDX-License-Identifier: AGPL-3.0-or-later
import type { CSSProperties, ReactNode } from 'react'
import { Logo } from './ui'
import { t } from '../lib/i18n'

export function AuthLayout({
  title,
  subtitle,
  children,
  banner,
  icon,
  style,
  scene,
}: {
  title: string
  subtitle?: ReactNode
  children: ReactNode
  /** A picture across the top of the card, and one next to the title. */
  banner?: ReactNode
  icon?: ReactNode
  style?: CSSProperties
  /** A picture that fills the space beside the form, or the top of a phone. */
  scene?: ReactNode
}) {
  if (scene)
    return (
      <main className="grid min-h-full grid-rows-[auto_1fr] lg:grid-cols-[1fr_30rem] lg:grid-rows-1">
        <div className="doorway">{scene}</div>
        <div className="flex flex-col justify-start px-5 py-8 sm:px-10 lg:justify-center">
          <div className="mx-auto w-full max-w-sm">
            <div className="flex items-center gap-3">
              <Logo className="size-10" />
              <span className="font-display text-2xl">{t('authLayout:hearthkeep')}</span>
            </div>
            <h1 className="mt-8 text-3xl leading-tight">{title}</h1>
            {subtitle && <div className="mt-1.5 text-muted">{subtitle}</div>}
            <div className="mt-6">{children}</div>
          </div>
        </div>
      </main>
    )
  return (
    <main className="flex min-h-full items-start justify-center px-4 py-10 sm:items-center sm:py-16">
      <div className="w-full max-w-md">
        <div className="mb-6 flex items-center gap-3">
          <Logo className="size-10" />
          <span className="font-display text-2xl">{t('authLayout:hearthkeep')}</span>
        </div>
        <div className="overflow-hidden rounded-2xl border border-border bg-surface shadow-sm" style={style}>
          {banner}
          <div className="p-5 sm:p-7">
            <div className="flex items-center gap-4">
              {icon}
              <div className="min-w-0">
                <h1 className="text-3xl leading-tight">{title}</h1>
                {subtitle && <div className="mt-1.5 text-sm text-muted">{subtitle}</div>}
              </div>
            </div>
            <div className="mt-6">{children}</div>
          </div>
        </div>
      </div>
    </main>
  )
}
