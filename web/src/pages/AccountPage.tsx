// SPDX-License-Identifier: AGPL-3.0-or-later
import { useRouteContext } from '@tanstack/react-router'
import { KeyRound } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { useChangePassword } from '../api/users'
import { InstallCard } from '../components/InstallCard'
import { SoundCard } from '../components/SoundCard'
import { TourReplay } from '../components/TourReplay'
import { TwoFactorCard } from '../components/TwoFactorCard'
import { Alert, Button, Card, CardTitle, Field } from '../components/ui'
import { t } from '../lib/i18n'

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
        <h1 className="text-2xl font-semibold tracking-tight">{t('account:yourAccount')}</h1>
        <p className="text-sm text-muted">
          {t('account:signedInAs', {
            username: session.user.username,
            isAdmin: session.user.isAdmin && t('account:anAdministrator'),
          })}
        </p>
      </header>
      <TwoFactorCard />
      <Card>
        <CardTitle>{t('account:changePassword')}</CardTitle>
        <form onSubmit={submit} className="flex flex-col gap-4" noValidate>
          {change.isSuccess && <Alert>{t('account:yourPasswordIsChangedOther')}</Alert>}
          {change.error && <Alert tone="critical">{change.error.message}</Alert>}
          <input type="text" name="username" autoComplete="username" value={session.user.username} readOnly hidden />
          <Field
            label={t('account:currentPassword')}
            type="password"
            autoComplete="current-password"
            value={current}
            onChange={(e) => setCurrent(e.target.value)}
            required
          />
          <Field
            label={t('account:newPassword')}
            type="password"
            autoComplete="new-password"
            value={next}
            onChange={(e) => setNext(e.target.value)}
            hint={t('account:atLeastCharacters', { MIN_PASSWORD })}
            error={touched && tooShort ? t('account:atLeastCharacters', { MIN_PASSWORD }) : undefined}
            required
          />
          <Field
            label={t('account:confirmNewPassword')}
            type="password"
            autoComplete="new-password"
            value={confirm}
            onChange={(e) => setConfirm(e.target.value)}
            error={touched && mismatch ? t('account:thePasswordsDoNotMatch') : undefined}
            required
          />
          <div>
            <Button type="submit" icon={<KeyRound className="size-4" />} loading={change.isPending}>
              {t('account:changePassword')}
            </Button>
          </div>
        </form>
      </Card>
      <InstallCard />
      <SoundCard />
      <TourReplay />
    </div>
  )
}
