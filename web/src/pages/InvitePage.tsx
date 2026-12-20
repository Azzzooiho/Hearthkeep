// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate, useParams } from '@tanstack/react-router'
import { Check } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { inviteInfoQuery, useAcceptInvite } from '../api/users'
import { AuthLayout } from '../components/AuthLayout'
import { Alert, Button, Field, Spinner } from '../components/ui'

const USERNAME_RE = /^[A-Za-z0-9][A-Za-z0-9._-]{2,31}$/
const MIN_PASSWORD = 10

/** Create an account from an invitation link. No session needed. */
export function InvitePage() {
  const { token } = useParams({ from: '/invite/$token' })
  const info = useQuery(inviteInfoQuery(token))
  const accept = useAcceptInvite(token)
  const navigate = useNavigate()
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [confirm, setConfirm] = useState('')
  const [touched, setTouched] = useState(false)

  const usernameError =
    touched && !USERNAME_RE.test(username)
      ? '3–32 characters: letters, digits, dot, dash or underscore. Start with a letter or digit.'
      : undefined
  const passwordError =
    touched && [...password].length < MIN_PASSWORD ? `At least ${MIN_PASSWORD} characters.` : undefined
  const confirmError = touched && confirm !== password ? 'The passwords do not match.' : undefined

  const submit = (e: FormEvent) => {
    e.preventDefault()
    setTouched(true)
    if (!USERNAME_RE.test(username) || [...password].length < MIN_PASSWORD || confirm !== password) return
    accept.mutate({ username, password }, { onSuccess: () => void navigate({ to: '/' }) })
  }

  if (info.isPending) {
    return (
      <AuthLayout title="Invitation">
        <Spinner label="Checking the link" />
      </AuthLayout>
    )
  }
  if (info.error) {
    return (
      <AuthLayout title="Invitation">
        <div className="flex flex-col gap-4">
          <Alert tone="critical">{info.error.message}</Alert>
          <p className="text-sm text-muted">Ask whoever sent it for a new link.</p>
          <Link to="/login" search={{}} className="text-sm text-accent underline">
            Sign in with an existing account
          </Link>
        </div>
      </AuthLayout>
    )
  }
  const what = info.data.roleName
    ? `You get the ${info.data.roleName} role on ${info.data.allServers ? 'all servers' : info.data.instanceName || 'a server'}.`
    : 'An administrator gives you access to servers later.'
  return (
    <AuthLayout title="You are invited" subtitle={<>Create your account. {what}</>}>
      <form onSubmit={submit} className="flex flex-col gap-5" noValidate>
        {accept.error && <Alert tone="critical">{accept.error.message}</Alert>}
        <Field
          label="Username"
          name="username"
          value={username}
          onChange={(e) => setUsername(e.target.value)}
          autoComplete="username"
          autoCapitalize="none"
          spellCheck={false}
          error={usernameError}
          required
          autoFocus
        />
        <Field
          label="Password"
          name="new-password"
          type="password"
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          autoComplete="new-password"
          hint={`At least ${MIN_PASSWORD} characters. A long passphrase is best.`}
          error={passwordError}
          required
        />
        <Field
          label="Confirm password"
          name="confirm-password"
          type="password"
          value={confirm}
          onChange={(e) => setConfirm(e.target.value)}
          autoComplete="new-password"
          error={confirmError}
          required
        />
        <Button type="submit" loading={accept.isPending} icon={<Check className="size-4" />}>
          Create account
        </Button>
        <p className="text-xs text-muted">
          The link expires {new Date(info.data.expiresAt).toLocaleString()} and works once.
        </p>
      </form>
    </AuthLayout>
  )
}
