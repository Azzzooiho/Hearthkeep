// SPDX-License-Identifier: AGPL-3.0-or-later
import { Link } from '@tanstack/react-router'
import { Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { usePlayerAction, type Edition, type PeopleView } from '../api/people'
import { SelectField } from './forms'
import { Alert, Button, Card, CardTitle, Field } from './ui'
import { t } from '../lib/i18n'

/** Java's whitelist. Names are checked before they are added. */
export function WhitelistCard({ id, people, editable }: { id: string; people: PeopleView; editable: boolean }) {
  const act = usePlayerAction(id)
  const [name, setName] = useState('')
  const [edition, setEdition] = useState<Edition>('java')
  const listed = (people.players ?? []).filter((p) => p.allowed)
  const both = (people.editions ?? []).length > 1
  return (
    <Card>
      <CardTitle>{t('whitelist:whitelist')}</CardTitle>
      <p className="mb-3 text-sm text-muted">
        {people.allowlistOn ? t('whitelist:theWhitelistIsOnOnly') : t('whitelist:theWhitelistIsOffAnyone')}{' '}
        <Link to="/instances/$id/settings" params={{ id }} className="font-medium text-accent underline">
          {people.allowlistOn ? t('whitelist:turnItOffInSettings') : t('whitelist:turnItOnInSettings')}
        </Link>
      </p>
      {listed.length === 0 ? (
        <p className="text-sm text-muted">{t('whitelist:nobodyIsOnTheList')}</p>
      ) : (
        <ul className="divide-y divide-border rounded-lg border border-border">
          {listed.map((p) => (
            <li key={p.name} className="flex items-center gap-3 px-3 py-1">
              <span className="min-w-0 flex-1 truncate font-medium">{p.name}</span>
              {editable && (
                <Button
                  variant="ghost"
                  aria-label={t('whitelist:removeFromTheWhitelist', { name: p.name })}
                  icon={<Trash2 className="size-4" />}
                  disabled={act.isPending}
                  onClick={() => act.mutate({ action: 'disallow', name: p.name, accountId: p.accountId })}
                />
              )}
            </li>
          ))}
        </ul>
      )}
      {editable && (
        <form
          className="mt-3 flex flex-wrap items-end gap-2"
          onSubmit={(e) => {
            e.preventDefault()
            if (name.trim())
              act.mutate({ action: 'allow', name: name.trim(), edition }, { onSuccess: () => setName('') })
          }}
        >
          {both && (
            <SelectField
              label={t('whitelist:playsOn')}
              value={edition}
              options={[
                { value: 'java', label: t('whitelist:computerJava') },
                { value: 'bedrock', label: t('whitelist:phoneConsoleWindowsApp') },
              ]}
              onChange={(e) => setEdition(e.target.value as Edition)}
            />
          )}
          <div className="min-w-48 flex-1">
            <Field
              label={edition === 'bedrock' ? t('whitelist:xboxGamertag') : t('whitelist:minecraftName')}
              value={name}
              onChange={(e) => setName(e.target.value)}
              maxLength={32}
              autoComplete="off"
              spellCheck={false}
            />
          </div>
          <Button
            type="submit"
            variant="secondary"
            icon={<Plus className="size-4" />}
            loading={act.isPending}
            disabled={!name.trim()}
          >
            {t('whitelist:add')}
          </Button>
        </form>
      )}
      {act.error && (
        <div className="mt-3">
          <Alert tone="critical">{act.error.message}</Alert>
        </div>
      )}
    </Card>
  )
}
