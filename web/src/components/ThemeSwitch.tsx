// SPDX-License-Identifier: AGPL-3.0-or-later
import clsx from 'clsx'
import { Monitor, Moon, Sun } from 'lucide-react'
import { setTheme, useTheme } from '../lib/theme'
import { t } from '../lib/i18n'

const themes = [
  { value: 'system', label: t('themeSwitch:sameAsTheDevice'), icon: Monitor },
  { value: 'light', label: t('themeSwitch:light'), icon: Sun },
  { value: 'dark', label: t('themeSwitch:dark'), icon: Moon },
] as const

/** Light, dark, or whatever the device uses. Kept on this device. */
export function ThemeSwitch() {
  const theme = useTheme()
  return (
    <div role="group" aria-label={t('themeSwitch:colours')} className="flex rounded-lg border border-border p-0.5">
      {themes.map(({ value, label, icon: Icon }) => (
        <button
          key={value}
          type="button"
          aria-pressed={theme === value}
          aria-label={label}
          title={label}
          onClick={() => setTheme(value)}
          className={clsx(
            'flex min-h-10 flex-1 items-center justify-center rounded-md',
            theme === value ? 'bg-surface-2 text-fg' : 'text-muted hover:text-fg',
          )}
        >
          <Icon className="size-4" aria-hidden />
        </button>
      ))}
    </div>
  )
}
