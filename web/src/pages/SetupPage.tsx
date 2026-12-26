// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { ArrowLeft, ArrowRight, Check, KeyRound, Terminal } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { ApiError } from '../api/client'
import { statusQuery, useSetup } from '../api/hooks'
import { AuthLayout } from '../components/AuthLayout'
import { Room } from '../hearth/Room'
import { Alert, Button, Field } from '../components/ui'
import { t } from '../lib/i18n'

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

  const usernameError = touched && !USERNAME_RE.test(username) ? t('setup:n332CharactersLettersDigits') : undefined
  const passwordError =
    touched && [...password].length < MIN_PASSWORD ? t('setup:atLeastCharacters', { MIN_PASSWORD }) : undefined
  const confirmError = touched && confirm !== password ? t('setup:thePasswordsDoNotMatch') : undefined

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
        onSuccess: () => void navigate({ to: '/welcome' }),
        onError: (err) => {
          if (err instanceof ApiError && err.status === 401) setStep(1)
        },
      },
    )
  }

  const container = useQuery(statusQuery).data?.container
  const tokenRejected = setup.error instanceof ApiError && setup.error.status === 401

  return (
    <AuthLayout
      scene={<Room fire={0.12} servers={[]} friends={[]} />}
      title={t('setup:welcomeToHearthkeep')}
      subtitle={<>{t('setup:stepOf2CreateYour', { step, count: step })}</>}
    >
      {step === 1 ? (
        <form onSubmit={submitToken} className="flex flex-col gap-5">
          {tokenRejected && <Alert tone="critical">{t('setup:thatSetupTokenIsNot')}</Alert>}
          <p className="text-sm text-muted">{t('setup:toMakeSureNobodyElse')}</p>
          <div className="flex items-center gap-2 overflow-x-auto rounded-lg bg-surface-2 px-3 py-2.5 font-mono text-sm">
            <Terminal className="size-4 shrink-0 text-muted" aria-hidden />
            <code>{t(container ? 'setup:dockerSetupToken' : 'setup:sudoHearthkeepSetupToken')}</code>
          </div>
          {container && <p className="-mt-3 text-sm text-muted">{t('setup:dockerFolder')}</p>}
          <Field
            label={t('setup:setupToken')}
            name="token"
            value={token}
            onChange={(e) => setToken(e.target.value)}
            placeholder={t('setup:tokenShape')}
            autoComplete="off"
            autoCapitalize="characters"
            spellCheck={false}
            className="font-mono tracking-wider"
            required
            autoFocus
          />
          <Button type="submit" icon={<KeyRound className="size-4" />} disabled={!token.trim()}>
            {t('setup:continue')} <ArrowRight className="size-4" />
          </Button>
        </form>
      ) : (
        <form onSubmit={submitAccount} className="flex flex-col gap-5" noValidate>
          {setup.error && !tokenRejected && <Alert tone="critical">{setup.error.message}</Alert>}
          <Field
            label={t('setup:username')}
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
            label={t('setup:password')}
            name="new-password"
            type="password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            autoComplete="new-password"
            hint={t('setup:atLeastCharactersALong', { MIN_PASSWORD })}
            error={passwordError}
            required
          />
          <Field
            label={t('setup:confirmPassword')}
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
              {t('setup:back')}
            </Button>
            <Button type="submit" loading={setup.isPending} icon={<Check className="size-4" />}>
              {t('setup:createAdminAccount')}
            </Button>
          </div>
        </form>
      )}
    </AuthLayout>
  )
}
