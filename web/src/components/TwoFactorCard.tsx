// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Download, ShieldCheck } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { twoFactorQuery, useTwoFactorOps } from '../api/twoFactor'
import { Dialog } from './Dialog'
import { Alert, Button, Card, CardTitle, Field, Spinner } from './ui'
import { t } from '../lib/i18n'

type Step =
  | { kind: 'idle' }
  | { kind: 'password'; action: 'setup' | 'disable' | 'codes' }
  | { kind: 'scan' }
  | { kind: 'codes'; codes: string[] }

/** Turn two-step login on and off, and manage recovery codes. */
export function TwoFactorCard() {
  const status = useQuery(twoFactorQuery)
  const ops = useTwoFactorOps()
  const [step, setStep] = useState<Step>({ kind: 'idle' })
  const [password, setPassword] = useState('')
  const [code, setCode] = useState('')
  const close = () => {
    setStep({ kind: 'idle' })
    setPassword('')
    setCode('')
    ops.setup.reset()
    ops.enable.reset()
    ops.disable.reset()
    ops.newCodes.reset()
  }

  const submitPassword = (e: FormEvent) => {
    e.preventDefault()
    if (step.kind !== 'password') return
    if (step.action === 'setup') {
      ops.setup.mutate(password, { onSuccess: () => setStep({ kind: 'scan' }) })
    } else if (step.action === 'disable') {
      ops.disable.mutate({ password, code: code.trim() }, { onSuccess: close })
    } else {
      ops.newCodes.mutate({ password, code: code.trim() }, { onSuccess: (codes) => setStep({ kind: 'codes', codes }) })
    }
    setPassword('')
    setCode('')
  }
  const submitCode = (e: FormEvent) => {
    e.preventDefault()
    ops.enable.mutate(code.trim(), { onSuccess: (codes) => setStep({ kind: 'codes', codes }) })
  }
  const passwordError = ops.setup.error ?? ops.disable.error ?? ops.newCodes.error

  return (
    <Card>
      <CardTitle>{t('twoFactor:twoStepLogin')}</CardTitle>
      {status.isPending ? (
        <Spinner label={t('twoFactor:loading')} />
      ) : status.error ? (
        <Alert tone="critical">{status.error.message}</Alert>
      ) : status.data.enabled ? (
        <div className="flex flex-col gap-3">
          <p className="flex items-center gap-2 text-sm">
            <ShieldCheck className="size-4 text-accent" aria-hidden /> {t('twoFactor:onSigningInAndSftp')}
          </p>
          <p className="text-sm text-muted">
            {t('twoFactor:of10RecoveryCodesLeft', {
              recoveryCodesLeft: status.data.recoveryCodesLeft,
              value: status.data.recoveryCodesLeft <= 3 && ' ' + t('twoFactor:makeNewOnesSoon'),
            })}
          </p>
          <div className="flex flex-wrap gap-2">
            <Button variant="secondary" onClick={() => setStep({ kind: 'password', action: 'codes' })}>
              {t('twoFactor:newRecoveryCodes')}
            </Button>
            {!status.data.required && (
              <Button variant="danger" onClick={() => setStep({ kind: 'password', action: 'disable' })}>
                {t('twoFactor:turnOff')}
              </Button>
            )}
          </div>
          {status.data.required && <p className="text-sm text-muted">{t('twoFactor:thePanelRequiresTwoStep')}</p>}
        </div>
      ) : (
        <div className="flex flex-col gap-3">
          {status.data.required && (
            <Alert tone="warning" title={t('twoFactor:turnOnTwoStepLogin')}>
              {t('twoFactor:anAdministratorRequiresItFor')}
            </Alert>
          )}
          <p className="text-sm">{t('twoFactor:offWithItOnSigning')}</p>
          <div>
            <Button
              icon={<ShieldCheck className="size-4" />}
              onClick={() => setStep({ kind: 'password', action: 'setup' })}
            >
              {t('twoFactor:turnOn')}
            </Button>
          </div>
        </div>
      )}

      <Dialog
        open={step.kind === 'password'}
        onClose={close}
        title={
          step.kind === 'password' && step.action === 'disable'
            ? t('twoFactor:turnOffTwoStepLogin')
            : step.kind === 'password' && step.action === 'codes'
              ? t('twoFactor:newRecoveryCodes')
              : t('twoFactor:turnOnTwoStepLogin2')
        }
      >
        <form onSubmit={submitPassword} className="flex flex-col gap-4">
          <p className="text-sm">{t('twoFactor:enterYourPasswordToContinue')}</p>
          {passwordError && <Alert tone="critical">{passwordError.message}</Alert>}
          <Field
            label={t('twoFactor:password')}
            type="password"
            autoComplete="current-password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            required
            autoFocus
          />
          {step.kind === 'password' && step.action !== 'setup' && (
            <Field
              label={t('twoFactor:codeFromYourApp')}
              autoComplete="one-time-code"
              value={code}
              onChange={(e) => setCode(e.target.value)}
              hint={t('twoFactor:orARecoveryCode')}
              required
            />
          )}
          <div>
            <Button
              type="submit"
              loading={ops.setup.isPending || ops.disable.isPending || ops.newCodes.isPending}
              disabled={!password || (step.kind === 'password' && step.action !== 'setup' && code.trim().length < 6)}
            >
              {t('twoFactor:continue')}
            </Button>
          </div>
        </form>
      </Dialog>

      <Dialog open={step.kind === 'scan'} onClose={close} title={t('twoFactor:scanWithYourAuthenticatorApp')}>
        {ops.setup.data && (
          <form onSubmit={submitCode} className="flex flex-col gap-4">
            <ol className="list-decimal space-y-1 pl-5 text-sm">
              <li>{t('twoFactor:openYourAuthenticatorAppAnd')}</li>
              <li>{t('twoFactor:scanThisCodeWithIt')}</li>
              <li>{t('twoFactor:typeThe6DigitCode')}</li>
            </ol>
            <img
              src={ops.setup.data.qrCode}
              alt={t('twoFactor:qrCodeForYourAuthenticator')}
              className="mx-auto size-48 rounded bg-white p-2 [image-rendering:pixelated]"
            />
            <details className="text-sm">
              <summary className="cursor-pointer text-muted">{t('twoFactor:cantScanTypeThisKey')}</summary>
              <p className="mt-2 font-mono text-base break-all select-all">{ops.setup.data.secret}</p>
            </details>
            {ops.enable.error && <Alert tone="critical">{ops.enable.error.message}</Alert>}
            <Field
              label={t('twoFactor:codeFromTheApp')}
              inputMode="numeric"
              autoComplete="one-time-code"
              value={code}
              onChange={(e) => setCode(e.target.value)}
              required
              autoFocus
            />
            <div>
              <Button type="submit" loading={ops.enable.isPending} disabled={code.trim().length < 6}>
                {t('twoFactor:turnOn')}
              </Button>
            </div>
          </form>
        )}
      </Dialog>

      <Dialog open={step.kind === 'codes'} onClose={close} title={t('twoFactor:saveYourRecoveryCodes')}>
        {step.kind === 'codes' && <RecoveryCodes codes={step.codes} onDone={close} />}
      </Dialog>
    </Card>
  )
}

function RecoveryCodes({ codes, onDone }: { codes: string[]; onDone: () => void }) {
  const download = () => {
    const text = t('twoFactor:hearthkeepRecoveryCodesEachWorks', { value: codes.join('\n') }) + ' '
    const url = URL.createObjectURL(new Blob([text], { type: 'text/plain' }))
    const a = document.createElement('a')
    a.href = url
    a.download = 'hearthkeep-recovery-codes.txt'
    a.click()
    URL.revokeObjectURL(url)
  }
  return (
    <div className="flex flex-col gap-4">
      <Alert tone="warning">{t('twoFactor:ifYouLoseYourPhone')}</Alert>
      <ul className="grid grid-cols-2 gap-2 font-mono text-base" aria-label={t('twoFactor:recoveryCodes')}>
        {codes.map((c) => (
          <li key={c} className="rounded bg-surface-2 px-2 py-1 text-center select-all">
            {c}
          </li>
        ))}
      </ul>
      <div className="flex flex-wrap gap-2">
        <Button variant="secondary" icon={<Download className="size-4" />} onClick={download}>
          {t('twoFactor:download')}
        </Button>
        <Button onClick={onDone}>{t('twoFactor:iSavedThem')}</Button>
      </div>
    </div>
  )
}
