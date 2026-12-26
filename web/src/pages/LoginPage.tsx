// SPDX-License-Identifier: AGPL-3.0-or-later
import { getRouteApi, useNavigate } from '@tanstack/react-router'
import { LogIn } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { useLogin } from '../api/hooks'
import { needsCode } from '../api/twoFactor'
import { AuthLayout } from '../components/AuthLayout'
import { Alert, Button, Field } from '../components/ui'
import { Room } from '../hearth/Room'
import { safeRedirect } from '../router'
import { t } from '../lib/i18n'

const route = getRouteApi('/login')

export function LoginPage() {
  const search = route.useSearch()
  const navigate = useNavigate()
  const login = useLogin()
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [code, setCode] = useState('')
  const [askCode, setAskCode] = useState(false)

  const submit = (e: FormEvent) => {
    e.preventDefault()
    login.mutate(
      { username, password, code: askCode ? code : undefined },
      {
        onSuccess: () => void navigate({ to: safeRedirect(search.redirect) }),
        onError: (err) => {
          if (needsCode(err)) setAskCode(true)
        },
      },
    )
  }
  // The first answer asking for a code is not an error to show.
  const codeMissing = askCode && needsCode(login.error) && login.error?.message.includes('enter the code')

  return (
    <AuthLayout title={t('login:signIn')} scene={<Room fire={0.3} servers={[]} friends={[]} />}>
      <form onSubmit={submit} className="flex flex-col gap-5">
        {login.error && !codeMissing && <Alert tone="critical">{login.error.message}</Alert>}
        <Field
          label={t('login:username')}
          name="username"
          value={username}
          onChange={(e) => setUsername(e.target.value)}
          autoComplete="username"
          autoCapitalize="none"
          spellCheck={false}
          required
          autoFocus
        />
        <Field
          label={t('login:password')}
          name="password"
          type="password"
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          autoComplete="current-password"
          required
        />
        {askCode && (
          <Field
            label={t('login:twoStepCode')}
            name="code"
            value={code}
            onChange={(e) => setCode(e.target.value)}
            autoComplete="one-time-code"
            inputMode="text"
            autoCapitalize="none"
            spellCheck={false}
            hint={t('login:the6DigitCodeFrom')}
            required
            autoFocus
          />
        )}
        <Button type="submit" loading={login.isPending} icon={<LogIn className="size-4" />}>
          {t('login:signIn')}
        </Button>
      </form>
    </AuthLayout>
  )
}
