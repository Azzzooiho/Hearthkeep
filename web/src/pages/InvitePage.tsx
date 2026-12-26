// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate, useParams } from '@tanstack/react-router'
import { Check } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { inviteInfoQuery, useAcceptInvite } from '../api/users'
import { AuthLayout } from '../components/AuthLayout'
import { Room } from '../hearth/Room'
import { Alert, Button, Field, Spinner } from '../components/ui'
import { t } from '../lib/i18n'

const USERNAME_RE = /^[A-Za-z0-9][A-Za-z0-9._-]{2,31}$/
const MIN_PASSWORD = 10
const door = <Room fire={0.3} servers={[]} friends={[]} />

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

  const usernameError = touched && !USERNAME_RE.test(username) ? t('invite:n332CharactersLettersDigits') : undefined
  const passwordError =
    touched && [...password].length < MIN_PASSWORD ? t('invite:atLeastCharacters', { MIN_PASSWORD }) : undefined
  const confirmError = touched && confirm !== password ? t('invite:thePasswordsDoNotMatch') : undefined

  const submit = (e: FormEvent) => {
    e.preventDefault()
    setTouched(true)
    if (!USERNAME_RE.test(username) || [...password].length < MIN_PASSWORD || confirm !== password) return
    accept.mutate({ username, password }, { onSuccess: () => void navigate({ to: '/welcome' }) })
  }

  if (info.isPending) {
    return (
      <AuthLayout scene={door} title={t('invite:invitation')}>
        <Spinner label={t('invite:checkingTheLink')} />
      </AuthLayout>
    )
  }
  if (info.error) {
    return (
      <AuthLayout scene={door} title={t('invite:invitation')}>
        <div className="flex flex-col gap-4">
          <Alert tone="critical">{info.error.message}</Alert>
          <p className="text-sm text-muted">{t('invite:askWhoeverSentItFor')}</p>
          <Link to="/login" search={{}} className="text-sm text-accent underline">
            {t('invite:signInWithAnExisting')}
          </Link>
        </div>
      </AuthLayout>
    )
  }
  const what = info.data.roleName
    ? t('invite:youGetTheRoleOn', {
        roleName: info.data.roleName,
        value: info.data.allServers ? t('invite:allServers') : info.data.instanceName || t('invite:aServer'),
      })
    : t('invite:anAdministratorGivesYouAccess')
  return (
    <AuthLayout
      scene={door}
      title={t('invite:youAreInvited')}
      subtitle={<>{t('invite:createYourAccount', { what })}</>}
    >
      <form onSubmit={submit} className="flex flex-col gap-5" noValidate>
        {accept.error && <Alert tone="critical">{accept.error.message}</Alert>}
        <Field
          label={t('invite:username')}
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
          label={t('invite:password')}
          name="new-password"
          type="password"
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          autoComplete="new-password"
          hint={t('invite:atLeastCharactersALong', { MIN_PASSWORD })}
          error={passwordError}
          required
        />
        <Field
          label={t('invite:confirmPassword')}
          name="confirm-password"
          type="password"
          value={confirm}
          onChange={(e) => setConfirm(e.target.value)}
          autoComplete="new-password"
          error={confirmError}
          required
        />
        <Button type="submit" loading={accept.isPending} icon={<Check className="size-4" />}>
          {t('invite:createAccount')}
        </Button>
        <p className="text-xs text-muted">
          {t('invite:theLinkExpiresAndWorks', { value: new Date(info.data.expiresAt).toLocaleString() })}
        </p>
      </form>
    </AuthLayout>
  )
}
