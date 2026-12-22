// SPDX-License-Identifier: AGPL-3.0-or-later
import { Link } from '@tanstack/react-router'
import { Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { usePlayerAction, type Edition, type PeopleView } from '../api/people'
import { SelectField } from './forms'
import { Alert, Button, Card, CardTitle, Field } from './ui'

/** Java's whitelist. Names are checked before they are added. */
export function WhitelistCard({ id, people, editable }: { id: string; people: PeopleView; editable: boolean }) {
  const act = usePlayerAction(id)
  const [name, setName] = useState('')
  const [edition, setEdition] = useState<Edition>('java')
  const listed = (people.players ?? []).filter((p) => p.allowed)
  const both = (people.editions ?? []).length > 1
  return (
    <Card>
      <CardTitle>Whitelist</CardTitle>
      <p className="mb-3 text-sm text-muted">
        {people.allowlistOn
          ? 'The whitelist is on: only these players can join. Changes work right away.'
          : 'The whitelist is off: anyone who knows the address can join. You can already add names here.'}{' '}
        <Link to="/instances/$id/settings" params={{ id }} className="font-medium text-accent underline">
          {people.allowlistOn ? 'Turn it off in Settings' : 'Turn it on in Settings'}
        </Link>
      </p>
      {listed.length === 0 ? (
        <p className="text-sm text-muted">Nobody is on the list yet.</p>
      ) : (
        <ul className="divide-y divide-border rounded-lg border border-border">
          {listed.map((p) => (
            <li key={p.name} className="flex items-center gap-3 px-3 py-1">
              <span className="min-w-0 flex-1 truncate font-medium">{p.name}</span>
              {editable && (
                <Button
                  variant="ghost"
                  aria-label={`Remove ${p.name} from the whitelist`}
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
              label="Plays on"
              value={edition}
              options={[
                { value: 'java', label: 'Computer (Java)' },
                { value: 'bedrock', label: 'Phone, console, Windows app' },
              ]}
              onChange={(e) => setEdition(e.target.value as Edition)}
            />
          )}
          <div className="min-w-48 flex-1">
            <Field
              label={edition === 'bedrock' ? 'Xbox gamertag' : 'Minecraft name'}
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
            Add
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
