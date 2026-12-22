// SPDX-License-Identifier: AGPL-3.0-or-later
import { useRouteContext } from '@tanstack/react-router'
import { KeyRound } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { useChangePassword } from '../api/users'
import { InstallCard } from '../components/InstallCard'
import { TwoFactorCard } from '../components/TwoFactorCard'
import { Alert, Button, Card, CardTitle, Field } from '../components/ui'

const MIN_PASSWORD = 10

export function AccountPage() {
  const { session } = useRouteContext({ from: '/app' })
  const change = useChangePassword()
  const [current, setCurrent] = useState('')
  const [next, setNext] = useState('')
  const [confirm, setConfirm] = useState('')
  const [touched, setTouched] = useState(false)
  const tooShort = [...next].length < MIN_PASSWORD
  const mismatch = confirm !== next

  const submit = (e: FormEvent) => {
    e.preventDefault()
    setTouched(true)
    if (tooShort || mismatch || !current) return
    change.mutate(
      { currentPassword: current, newPassword: next },
      {
        onSuccess: () => {
          setCurrent('')
          setNext('')
          setConfirm('')
          setTouched(false)
        },
      },
    )
  }

  return (
    <div className="flex max-w-xl flex-col gap-5">
      <header>
        <h1 className="text-2xl font-semibold tracking-tight">Your account</h1>
        <p className="text-sm text-muted">
          Signed in as {session.user.username}
          {session.user.isAdmin && ', an administrator'}.
        </p>
      </header>
      <TwoFactorCard />
      <Card>
        <CardTitle>Change password</CardTitle>
        <form onSubmit={submit} className="flex flex-col gap-4" noValidate>
          {change.isSuccess && (
            <Alert>Your password is changed. Other devices where you were signed in are signed out.</Alert>
          )}
          {change.error && <Alert tone="critical">{change.error.message}</Alert>}
          <input type="text" name="username" autoComplete="username" value={session.user.username} readOnly hidden />
          <Field
            label="Current password"
            type="password"
            autoComplete="current-password"
            value={current}
            onChange={(e) => setCurrent(e.target.value)}
            required
          />
          <Field
            label="New password"
            type="password"
            autoComplete="new-password"
            value={next}
            onChange={(e) => setNext(e.target.value)}
            hint={`At least ${MIN_PASSWORD} characters.`}
            error={touched && tooShort ? `At least ${MIN_PASSWORD} characters.` : undefined}
            required
          />
          <Field
            label="Confirm new password"
            type="password"
            autoComplete="new-password"
            value={confirm}
            onChange={(e) => setConfirm(e.target.value)}
            error={touched && mismatch ? 'The passwords do not match.' : undefined}
            required
          />
          <div>
            <Button type="submit" icon={<KeyRound className="size-4" />} loading={change.isPending}>
              Change password
            </Button>
          </div>
        </form>
      </Card>
      <InstallCard />
    </div>
  )
}
