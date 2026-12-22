// SPDX-License-Identifier: AGPL-3.0-or-later
import { KeyRound } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import type { Instance } from '../api/instances'
import { useAnswerPrompt } from '../api/steam'
import { can } from '../lib/permissions'
import { Alert, Button, Field } from './ui'
import { t } from '../lib/i18n'

/** Asks for the Steam Guard code a Steam download is waiting on. */
export function SteamGuardPrompt({ inst }: { inst: Instance }) {
  const answer = useAnswerPrompt(inst.id)
  const [code, setCode] = useState('')
  if (!inst.prompt || inst.prompt.kind !== 'steamGuard') return null
  if (!can(inst, 'instance.manage')) {
    return (
      <Alert tone="warning" title={t('steamGuardPrompt:steamIsWaitingForA')}>
        {t('steamGuardPrompt:someoneWhoManagesThisServer')}
      </Alert>
    )
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (code.trim()) answer.mutate(code.trim(), { onSuccess: () => setCode('') })
  }
  return (
    <Alert tone="warning" title={t('steamGuardPrompt:steamWantsASteamGuard')}>
      <p>{t('steamGuardPrompt:steamSentACodeTo')}</p>
      {inst.prompt.message && (
        <p className="mt-1 text-sm text-muted">{t('steamGuardPrompt:steamSaid', { message: inst.prompt.message })}</p>
      )}
      <form onSubmit={submit} className="mt-3 flex flex-col gap-2 sm:flex-row sm:items-end">
        <div className="sm:w-48">
          <Field
            label={t('steamGuardPrompt:steamGuardCode')}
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
          {t('steamGuardPrompt:sendCode')}
        </Button>
      </form>
    </Alert>
  )
}
