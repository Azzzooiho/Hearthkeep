// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Download, ShieldCheck } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { twoFactorQuery, useTwoFactorOps } from '../api/twoFactor'
import { Dialog } from './Dialog'
import { Alert, Button, Card, CardTitle, Field, Spinner } from './ui'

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
      ops.disable.mutate(password, { onSuccess: close })
    } else {
      ops.newCodes.mutate(password, { onSuccess: (codes) => setStep({ kind: 'codes', codes }) })
    }
    setPassword('')
  }
  const submitCode = (e: FormEvent) => {
    e.preventDefault()
    ops.enable.mutate(code.trim(), { onSuccess: (codes) => setStep({ kind: 'codes', codes }) })
  }
  const passwordError = ops.setup.error ?? ops.disable.error ?? ops.newCodes.error

  return (
    <Card>
      <CardTitle>Two-step login</CardTitle>
      {status.isPending ? (
        <Spinner label="Loading" />
      ) : status.error ? (
        <Alert tone="critical">{status.error.message}</Alert>
      ) : status.data.enabled ? (
        <div className="flex flex-col gap-3">
          <p className="flex items-center gap-2 text-sm">
            <ShieldCheck className="size-4 text-accent" aria-hidden /> On. Signing in (and SFTP) asks for a code from
            your authenticator app.
          </p>
          <p className="text-sm text-muted">
            {status.data.recoveryCodesLeft} of 10 recovery codes left.
            {status.data.recoveryCodesLeft <= 3 && ' Make new ones soon.'}
          </p>
          <div className="flex flex-wrap gap-2">
            <Button variant="secondary" onClick={() => setStep({ kind: 'password', action: 'codes' })}>
              New recovery codes
            </Button>
            {!status.data.required && (
              <Button variant="danger" onClick={() => setStep({ kind: 'password', action: 'disable' })}>
                Turn off
              </Button>
            )}
          </div>
          {status.data.required && (
            <p className="text-sm text-muted">The panel requires two-step login for your account.</p>
          )}
        </div>
      ) : (
        <div className="flex flex-col gap-3">
          {status.data.required && (
            <Alert tone="warning" title="Turn on two-step login to continue">
              An administrator requires it for your account. The rest of the panel opens once it is on.
            </Alert>
          )}
          <p className="text-sm">
            Off. With it on, signing in needs your password and a 6-digit code from an app on your phone (such as Google
            Authenticator, Microsoft Authenticator or Aegis), so a stolen password alone is not enough.
          </p>
          <div>
            <Button
              icon={<ShieldCheck className="size-4" />}
              onClick={() => setStep({ kind: 'password', action: 'setup' })}
            >
              Turn on
            </Button>
          </div>
        </div>
      )}

      <Dialog
        open={step.kind === 'password'}
        onClose={close}
        title={
          step.kind === 'password' && step.action === 'disable'
            ? 'Turn off two-step login'
            : step.kind === 'password' && step.action === 'codes'
              ? 'New recovery codes'
              : 'Turn on two-step login'
        }
      >
        <form onSubmit={submitPassword} className="flex flex-col gap-4">
          <p className="text-sm">Enter your password to continue.</p>
          {passwordError && <Alert tone="critical">{passwordError.message}</Alert>}
          <Field
            label="Password"
            type="password"
            autoComplete="current-password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            required
            autoFocus
          />
          <div>
            <Button
              type="submit"
              loading={ops.setup.isPending || ops.disable.isPending || ops.newCodes.isPending}
              disabled={!password}
            >
              Continue
            </Button>
          </div>
        </form>
      </Dialog>

      <Dialog open={step.kind === 'scan'} onClose={close} title="Scan with your authenticator app">
        {ops.setup.data && (
          <form onSubmit={submitCode} className="flex flex-col gap-4">
            <ol className="list-decimal space-y-1 pl-5 text-sm">
              <li>Open your authenticator app and add an account (often a + button).</li>
              <li>Scan this code with it.</li>
              <li>Type the 6-digit code the app shows.</li>
            </ol>
            <img
              src={ops.setup.data.qrCode}
              alt="QR code for your authenticator app"
              className="mx-auto size-48 rounded bg-white p-2 [image-rendering:pixelated]"
            />
            <details className="text-sm">
              <summary className="cursor-pointer text-muted">Can't scan? Type this key instead</summary>
              <p className="mt-2 font-mono text-base break-all select-all">{ops.setup.data.secret}</p>
            </details>
            {ops.enable.error && <Alert tone="critical">{ops.enable.error.message}</Alert>}
            <Field
              label="Code from the app"
              inputMode="numeric"
              autoComplete="one-time-code"
              value={code}
              onChange={(e) => setCode(e.target.value)}
              required
              autoFocus
            />
            <div>
              <Button type="submit" loading={ops.enable.isPending} disabled={code.trim().length < 6}>
                Turn on
              </Button>
            </div>
          </form>
        )}
      </Dialog>

      <Dialog open={step.kind === 'codes'} onClose={close} title="Save your recovery codes">
        {step.kind === 'codes' && <RecoveryCodes codes={step.codes} onDone={close} />}
      </Dialog>
    </Card>
  )
}

function RecoveryCodes({ codes, onDone }: { codes: string[]; onDone: () => void }) {
  const download = () => {
    const text = `Hearthkeep recovery codes (each works once)\n\n${codes.join('\n')}\n`
    const url = URL.createObjectURL(new Blob([text], { type: 'text/plain' }))
    const a = document.createElement('a')
    a.href = url
    a.download = 'hearthkeep-recovery-codes.txt'
    a.click()
    URL.revokeObjectURL(url)
  }
  return (
    <div className="flex flex-col gap-4">
      <Alert tone="warning">
        If you lose your phone, each of these codes lets you sign in once instead of a code from the app. Keep them
        somewhere safe, such as a password manager or on paper. They are not shown again.
      </Alert>
      <ul className="grid grid-cols-2 gap-2 font-mono text-base" aria-label="Recovery codes">
        {codes.map((c) => (
          <li key={c} className="rounded bg-surface-2 px-2 py-1 text-center select-all">
            {c}
          </li>
        ))}
      </ul>
      <div className="flex flex-wrap gap-2">
        <Button variant="secondary" icon={<Download className="size-4" />} onClick={download}>
          Download
        </Button>
        <Button onClick={onDone}>I saved them</Button>
      </div>
    </div>
  )
}
