// SPDX-License-Identifier: AGPL-3.0-or-later
import { useNavigate } from '@tanstack/react-router'
import { ArrowLeft, ArrowRight, Check, KeyRound, Terminal } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { ApiError } from '../api/client'
import { useSetup } from '../api/hooks'
import { AuthLayout } from '../components/AuthLayout'
import { Alert, Button, Field } from '../components/ui'

const USERNAME_RE = /^[A-Za-z0-9][A-Za-z0-9._-]{2,31}$/
const MIN_PASSWORD = 10

/** First-run wizard: step 1 proves shell access (setup token), step 2 creates the admin. */
export function SetupPage() {
  const [step, setStep] = useState<1 | 2>(1)
  const [token, setToken] = useState('')
  const [username, setUsername] = useState('admin')
  const [password, setPassword] = useState('')
  const [confirm, setConfirm] = useState('')
  const [touched, setTouched] = useState(false)
  const setup = useSetup()
  const navigate = useNavigate()

  const usernameError =
    touched && !USERNAME_RE.test(username)
      ? '3–32 characters: letters, digits, dot, dash or underscore. Start with a letter or digit.'
      : undefined
  const passwordError =
    touched && [...password].length < MIN_PASSWORD ? `At least ${MIN_PASSWORD} characters.` : undefined
  const confirmError = touched && confirm !== password ? 'The passwords do not match.' : undefined

  const submitToken = (e: FormEvent) => {
    e.preventDefault()
    if (token.trim()) setStep(2)
  }

  const submitAccount = (e: FormEvent) => {
    e.preventDefault()
    setTouched(true)
    if (!USERNAME_RE.test(username) || [...password].length < MIN_PASSWORD || confirm !== password) return
    setup.mutate(
      { token: token.trim(), username, password },
      {
        onSuccess: () => void navigate({ to: '/' }),
        onError: (err) => {
          if (err instanceof ApiError && err.status === 401) setStep(1)
        },
      },
    )
  }

  const tokenRejected = setup.error instanceof ApiError && setup.error.status === 401

  return (
    <AuthLayout
      title="Welcome to Hearthkeep"
      subtitle={
        <>
          Step {step} of 2 · {step === 1 ? 'Prove you control the server' : 'Create your admin account'}
        </>
      }
    >
      {step === 1 ? (
        <form onSubmit={submitToken} className="flex flex-col gap-5">
          {tokenRejected && (
            <Alert tone="critical">That setup token is not correct. Copy it again from the server.</Alert>
          )}
          <p className="text-sm text-muted">
            To make sure nobody else on your network can claim this panel, enter the one-time setup token. Run this on
            the server:
          </p>
          <div className="flex items-center gap-2 overflow-x-auto rounded-lg bg-surface-2 px-3 py-2.5 font-mono text-sm">
            <Terminal className="size-4 shrink-0 text-muted" aria-hidden />
            <code>sudo hearthkeep setup-token</code>
          </div>
          <Field
            label="Setup token"
            name="token"
            value={token}
            onChange={(e) => setToken(e.target.value)}
            placeholder="XXXXX-XXXXX-XXXXX-XXXXX"
            autoComplete="off"
            autoCapitalize="characters"
            spellCheck={false}
            className="font-mono tracking-wider"
            required
            autoFocus
          />
          <Button type="submit" icon={<KeyRound className="size-4" />} disabled={!token.trim()}>
            Continue <ArrowRight className="size-4" />
          </Button>
        </form>
      ) : (
        <form onSubmit={submitAccount} className="flex flex-col gap-5" noValidate>
          {setup.error && !tokenRejected && <Alert tone="critical">{setup.error.message}</Alert>}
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
          <div className="flex flex-col-reverse gap-2 sm:flex-row sm:justify-between">
            <Button variant="ghost" onClick={() => setStep(1)} icon={<ArrowLeft className="size-4" />}>
              Back
            </Button>
            <Button type="submit" loading={setup.isPending} icon={<Check className="size-4" />}>
              Create admin account
            </Button>
          </div>
        </form>
      )}
    </AuthLayout>
  )
}
