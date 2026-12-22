// SPDX-License-Identifier: AGPL-3.0-or-later
import { Link } from '@tanstack/react-router'
import { t } from '../lib/i18n'

export function NotFoundPage() {
  return (
    <main className="flex min-h-full flex-col items-center justify-center gap-3 p-6 text-center">
      <h1 className="text-2xl font-semibold">{t('notFound:pageNotFound')}</h1>
      <p className="text-muted">{t('notFound:thereIsNothingAtThis')}</p>
      <Link to="/" className="font-medium text-accent underline-offset-4 hover:underline">
        {t('notFound:goToTheDashboard')}
      </Link>
    </main>
  )
}
