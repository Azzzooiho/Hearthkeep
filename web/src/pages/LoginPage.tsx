// SPDX-License-Identifier: AGPL-3.0-or-later
import { getRouteApi, useNavigate } from '@tanstack/react-router'
import { LogIn } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { useLogin } from '../api/hooks'
import { AuthLayout } from '../components/AuthLayout'
import { Alert, Button, Field } from '../components/ui'
import { safeRedirect } from '../router'

const route = getRouteApi('/login')

export function LoginPage() {
  const search = route.useSearch()
  const navigate = useNavigate()
  const login = useLogin()
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')

  const submit = (e: FormEvent) => {
    e.preventDefault()
    login.mutate(
      { username, password },
      { onSuccess: () => void navigate({ to: safeRedirect(search.redirect) }) },
    )
  }

  return (
    <AuthLayout title="Sign in">
      <form onSubmit={submit} className="flex flex-col gap-5">
        {login.error && <Alert tone="critical">{login.error.message}</Alert>}
        <Field
          label="Username"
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
          label="Password"
          name="password"
          type="password"
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          autoComplete="current-password"
          required
        />
        <Button type="submit" loading={login.isPending} icon={<LogIn className="size-4" />}>
          Sign in
        </Button>
      </form>
    </AuthLayout>
  )
}
