// SPDX-License-Identifier: AGPL-3.0-or-later
import { Link } from '@tanstack/react-router'

export function NotFoundPage() {
  return (
    <main className="flex min-h-full flex-col items-center justify-center gap-3 p-6 text-center">
      <h1 className="text-2xl font-semibold">Page not found</h1>
      <p className="text-muted">There is nothing at this address.</p>
      <Link to="/" className="font-medium text-accent underline-offset-4 hover:underline">
        Go to the dashboard
      </Link>
    </main>
  )
}
