// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Clock, PartyPopper } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import {
  joinCode,
  publicJoinQuery,
  useAsk,
  useAskAgain,
  useCheckAsker,
  useHideMyself,
  type AskEdition,
  type PublicJoin,
} from '../api/friends'
import { AuthLayout } from '../components/AuthLayout'
import { Face } from '../components/Face'
import { JoinGuides } from '../components/JoinGuides'
import { JoinPack } from '../components/JoinPack'
import { FieldWrap, Toggle, controlClass } from '../components/forms'
import { Alert, Button, Field, Spinner } from '../components/ui'
import { taglineOf, useAccent } from '../look/look'
import { Banner, ServerIcon } from '../look/Pictures'
import { t } from '../lib/i18n'

/** What friends see when they open a server's link. No account needed. */
export function JoinPage({ token }: { token: string }) {
  if (!token) {
    return (
      <AuthLayout title={t('join:thisLinkIsNotComplete')}>
        <p>{t('join:theEndIsMissing')}</p>
      </AuthLayout>
    )
  }
  return <ServerPage token={token} />
}

function ServerPage({ token }: { token: string }) {
  const page = useQuery(publicJoinQuery(token))
  const accent = useAccent(page.data?.look)
  if (page.isPending) {
    return (
      <AuthLayout title={t('join:howToJoin2')}>
        <Spinner label={t('join:openingThePage')} />
      </AuthLayout>
    )
  }
  if (page.error) {
    return (
      <AuthLayout title={t('join:howToJoin2')}>
        <Alert tone="critical">{page.error.message}</Alert>
      </AuthLayout>
    )
  }
  const v = page.data
  const base = `/api/v1/join/${encodeURIComponent(token)}`
  return (
    <AuthLayout
      title={t('join:join', { name: v.name })}
      subtitle={
        <>
          <span className="block text-fg">{taglineOf(v.look)}</span>
          {v.game}
        </>
      }
      style={accent}
      banner={<Banner look={v.look} base={base} className="h-28" />}
      icon={<ServerIcon look={v.look} base={base} className="size-14 rounded-2xl" />}
    >
      <div className="flex flex-col gap-6">
        <Asking token={token} page={v} />
        {v.open && <HowTo token={token} page={v} base={base} />}
        {v.hidden !== undefined && <Hide token={token} hidden={v.hidden} />}
      </div>
    </AuthLayout>
  )
}

function HowTo({ token, page: v, base }: { token: string; page: PublicJoin; base: string }) {
  const code = joinCode(token)
  return (
    <>
      {v.modpack && (
        <JoinPack pack={v.modpack} file={`${base}/modpack${code ? `?code=${encodeURIComponent(code)}` : ''}`} />
      )}
      {v.available && v.guides?.length ? (
        <JoinGuides guides={v.guides} />
      ) : (
        <Alert tone="warning">{t('join:theAddressOfThisServer')}</Alert>
      )}
    </>
  )
}

/** The visitor's own request: the form, or how it is going. */
function Asking({ token, page: v }: { token: string; page: PublicJoin }) {
  const again = useAskAgain(token)
  if (v.state === 'approved')
    return (
      <div role="status" className="flex items-start gap-3 rounded-xl bg-ok/10 p-4">
        <PartyPopper className="mt-0.5 size-5 shrink-0 text-ok" aria-hidden />
        <div>
          <h2 className="text-lg">{t('join:youAreIn', { name: v.player })}</h2>
          <p className="text-sm text-muted">{t('join:keepThisPage')}</p>
        </div>
      </div>
    )
  if (v.state === 'waiting')
    return (
      <div role="status" className="flex items-start gap-3 rounded-xl bg-accent/10 p-4">
        <Clock className="mt-0.5 size-5 shrink-0 text-accent" aria-hidden />
        <div>
          <h2 className="text-lg">{t('join:requestSent', { name: v.player })}</h2>
          <p className="text-sm text-muted">{t('join:comeBackHere')}</p>
        </div>
      </div>
    )
  if (v.state === 'declined')
    return (
      <div className="flex flex-col items-start gap-3">
        <Alert title={t('join:notThisTime')}>{t('join:talkToTheOwner')}</Alert>
        {v.canAsk && (
          <Button variant="secondary" onClick={again}>
            {t('join:askAgain')}
          </Button>
        )}
      </div>
    )
  return v.canAsk ? <AskForm token={token} page={v} /> : null
}

function AskForm({ token, page: v }: { token: string; page: PublicJoin }) {
  const editions = (v.editions ?? []) as AskEdition[]
  const [edition, setEdition] = useState<AskEdition>(editions[0] ?? '')
  const [name, setName] = useState('')
  const [message, setMessage] = useState('')
  const check = useCheckAsker(token)
  const ask = useAsk(token)
  const found = check.data
  const clean = name.trim()
  const lookUp = () => {
    if (clean && edition && check.variables?.name !== clean) check.mutate({ edition, name: clean })
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (clean) ask.mutate({ edition, name: clean, message: message.trim() || undefined })
  }
  const hint =
    found?.status === 'found'
      ? undefined
      : found?.status === 'unknown' && edition === 'bedrock'
        ? t('join:gamertagNotFound')
        : found?.status === 'unchecked'
          ? t('join:couldNotCheck')
          : edition === 'bedrock'
            ? t('join:yourGamertagWithSpaces')
            : undefined
  const wrong =
    (found?.status === 'unknown' && edition === 'java') || found?.status === 'invalid'
      ? t('join:noAccountWithThisName')
      : undefined
  return (
    <form onSubmit={submit} className="flex flex-col gap-4">
      <p className="text-sm">{v.open ? t('join:askFirstOpen') : t('join:askFirst')}</p>
      {editions.length > 1 && (
        <fieldset>
          <legend className="mb-1.5 text-sm font-medium">{t('join:whereDoYouPlay')}</legend>
          <div className="flex flex-col gap-2">
            {editions.map((e) => (
              <label key={e} className="flex min-h-11 items-center gap-3 rounded-lg border border-border px-3 text-sm">
                <input
                  type="radio"
                  name="edition"
                  className="size-5 accent-accent"
                  checked={edition === e}
                  onChange={() => {
                    setEdition(e)
                    check.reset()
                  }}
                />
                {e === 'java' ? t('join:computerJava') : t('join:phoneOrConsole')}
              </label>
            ))}
          </div>
        </fieldset>
      )}
      <Field
        label={
          edition === 'java' ? t('join:yourMinecraftName') : edition ? t('join:yourGamertag') : t('join:yourPlayerName')
        }
        value={name}
        maxLength={32}
        required
        autoComplete="off"
        autoCapitalize="none"
        spellCheck={false}
        hint={hint}
        error={wrong}
        onChange={(e) => {
          setName(e.target.value)
          check.reset()
        }}
        onBlur={lookUp}
      />
      {check.isPending && <Spinner label={t('join:lookingYouUp')} />}
      {found?.status === 'found' && (
        <p role="status" className="flex items-center gap-3 text-sm">
          <Face src={found.face} name={found.name} className="size-12" />
          <span>
            <strong className="block text-base">{found.name}</strong>
            {t('join:isThatYou')}
          </span>
        </p>
      )}
      <FieldWrap id="message" label={t('join:message')} hint={t('join:tellTheOwnerWhoYouAre')}>
        <textarea
          id="message"
          aria-describedby="message-hint"
          rows={2}
          maxLength={300}
          value={message}
          onChange={(e) => setMessage(e.target.value)}
          className={`${controlClass} border-border py-2`}
        />
      </FieldWrap>
      {ask.error && <Alert tone="critical">{ask.error.message}</Alert>}
      <Button type="submit" loading={ask.isPending} disabled={!clean || !!wrong}>
        {t('join:askToJoin')}
      </Button>
    </form>
  )
}

function Hide({ token, hidden }: { token: string; hidden: boolean }) {
  const hide = useHideMyself(token)
  return (
    <div className="border-t border-border pt-4">
      <Toggle
        label={t('join:keepMeOffTheLeaderboards')}
        hint={t('join:theServerCountsThings')}
        checked={hidden}
        disabled={hide.isPending}
        onChange={(v) => hide.mutate(v)}
      />
      {hide.error && <Alert tone="critical">{hide.error.message}</Alert>}
    </div>
  )
}
