// SPDX-License-Identifier: AGPL-3.0-or-later
import { Link } from '@tanstack/react-router'
import { ChevronRight } from 'lucide-react'
import { t } from '../lib/i18n'
import { settingsPages } from '../lib/nav'

/** Everything that is set up once, with a line about what it is for. */
export function PanelSettingsPage() {
  return (
    <div className="flex flex-col gap-5">
      <header>
        <h1 className="text-2xl font-semibold tracking-tight">{t('nav:panelSettings')}</h1>
        <p className="text-sm text-muted">{t('panelSettings:thingsYouSetUpOnce')}</p>
      </header>
      <div className="grid items-start gap-4 md:grid-cols-2">
        {settingsPages.map((g) => (
          <section key={g.title} className="rounded-xl border border-border bg-surface p-2">
            <h2 className="px-3 pt-2 pb-1 text-base font-semibold">{g.title}</h2>
            <ul>
              {g.pages.map(({ to, label, hint, icon: Icon }) => (
                <li key={to}>
                  <Link to={to} className="flex min-h-14 items-center gap-3 rounded-lg px-3 py-2 hover:bg-surface-2">
                    <Icon className="size-5 shrink-0 text-accent" aria-hidden />
                    <span className="min-w-0 flex-1">
                      <span className="block text-sm font-medium">{label}</span>
                      <span className="block text-sm text-muted">{hint}</span>
                    </span>
                    <ChevronRight className="size-4 shrink-0 text-muted" aria-hidden />
                  </Link>
                </li>
              ))}
            </ul>
          </section>
        ))}
      </div>
    </div>
  )
}
