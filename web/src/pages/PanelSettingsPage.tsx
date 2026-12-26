// SPDX-License-Identifier: AGPL-3.0-or-later
import { Link } from '@tanstack/react-router'
import { t } from '../lib/i18n'
import { settingsPages } from '../lib/nav'

/** Everything that is set up once, with a line about what it is for. */
export function PanelSettingsPage() {
  return (
    <div className="flex flex-col gap-5">
      <header>
        <h1 className="text-3xl leading-tight">{t('nav:panelSettings')}</h1>
        <p className="text-sm text-muted">{t('panelSettings:thingsYouSetUpOnce')}</p>
      </header>
      <div className="flex flex-col">
        {settingsPages.map((g) => (
          <section key={g.title} className="grid gap-x-8 gap-y-2 border-t border-border py-5 lg:grid-cols-[12rem_1fr]">
            <h2 className="text-xl leading-snug lg:pt-3">{g.title}</h2>
            <ul className="grid gap-x-2 sm:grid-cols-2">
              {g.pages.map(({ to, label, hint, icon: Icon }) => (
                <li key={to}>
                  <Link
                    to={to}
                    className="-mx-3 flex min-h-14 items-start gap-3.5 rounded-lg p-3 hover:bg-surface sm:mx-0"
                  >
                    <span className="flex size-10 shrink-0 items-center justify-center rounded-lg bg-surface-2 text-accent">
                      <Icon className="size-5" aria-hidden />
                    </span>
                    <span className="min-w-0 flex-1">
                      <span className="block font-medium">{label}</span>
                      <span className="block text-sm text-muted">{hint}</span>
                    </span>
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
