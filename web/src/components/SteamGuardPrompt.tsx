// SPDX-License-Identifier: AGPL-3.0-or-later
import { KeyRound } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import type { Instance } from '../api/instances'
import { useAnswerPrompt } from '../api/steam'
import { can } from '../lib/permissions'
import { Alert, Button, Field } from './ui'

/** Asks for the Steam Guard code a Steam download is waiting on. */
export function SteamGuardPrompt({ inst }: { inst: Instance }) {
  const answer = useAnswerPrompt(inst.id)
  const [code, setCode] = useState('')
  if (!inst.prompt || inst.prompt.kind !== 'steamGuard') return null
  if (!can(inst, 'instance.manage')) {
    return (
      <Alert tone="warning" title="Steam is waiting for a code">
        Someone who manages this server has to enter the Steam Guard code.
      </Alert>
    )
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (code.trim()) answer.mutate(code.trim(), { onSuccess: () => setCode('') })
  }
  return (
    <Alert tone="warning" title="Steam wants a Steam Guard code">
      <p>
        Steam sent a code to the account owner's email or Steam app. Enter it here to continue the download. Steam then
        remembers this server, so it rarely asks again.
      </p>
      {inst.prompt.message && <p className="mt-1 text-sm text-muted">Steam said: {inst.prompt.message}</p>}
      <form onSubmit={submit} className="mt-3 flex flex-col gap-2 sm:flex-row sm:items-end">
        <div className="sm:w-48">
          <Field
            label="Steam Guard code"
            value={code}
            onChange={(e) => setCode(e.target.value)}
            autoComplete="one-time-code"
            autoCapitalize="characters"
            spellCheck={false}
            maxLength={64}
            error={answer.error?.message}
          />
        </div>
        <Button type="submit" loading={answer.isPending} disabled={!code.trim()} icon={<KeyRound className="size-4" />}>
          Send code
        </Button>
      </form>
    </Alert>
  )
}
