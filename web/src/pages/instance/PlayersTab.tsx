// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { useParams } from '@tanstack/react-router'
import { Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import {
  accessQuery,
  useInstanceTemplate,
  useSaveAllowlist,
  useSavePermissions,
  type AllowEntry,
  type PermissionEntry,
} from '../../api/games'
import { instanceQuery } from '../../api/instances'
import { peopleQuery, useCheckName } from '../../api/people'
import { PeopleCard } from '../../components/PeopleCard'
import { WhitelistCard } from '../../components/WhitelistCard'
import { SelectField, Toggle } from '../../components/forms'
import { Alert, Button, Card, CardTitle, Field, Spinner } from '../../components/ui'
import { can } from '../../lib/permissions'

const levelLabels: Record<string, string> = {
  visitor: 'Visitor (look only)',
  member: 'Member (play)',
  operator: 'Operator (commands)',
}

/** Who plays, and what they may do. */
export function PlayersTab() {
  const { id } = useParams({ from: '/app/instances/$id' })
  const { data: inst } = useQuery(instanceQuery(id))
  const template = useInstanceTemplate(inst)
  const people = useQuery(peopleQuery(id))
  if (people.isPending) return <Spinner label="Loading players" />
  if (people.error) return <Alert tone="critical">{people.error.message}</Alert>
  const canAct = can(inst, 'console.write')
  const canAllow = canAct || can(inst, 'settings')
  const bedrock = !!template?.features.playerAccess
  return (
    <div className="flex flex-col gap-4">
      <PeopleCard id={id} people={people.data} running={!!inst?.startedAt} canAct={canAct} canAllow={canAllow} />
      {people.data.hasAllowlist && !bedrock && <WhitelistCard id={id} people={people.data} editable={canAllow} />}
      {bedrock && <BedrockAccess id={id} />}
    </div>
  )
}

/** Bedrock's allow list and player permissions. */
function BedrockAccess({ id }: { id: string }) {
  const { data: inst } = useQuery(instanceQuery(id))
  const access = useQuery(accessQuery(id))
  if (access.isPending) return <Spinner label="Loading players" />
  if (access.error) return <Alert tone="critical">{access.error.message}</Alert>
  const editable = can(inst, 'settings')
  const names = new Map(access.data.seen.filter((p) => p.accountId).map((p) => [p.accountId, p.name]))
  return (
    <div className="flex flex-col gap-4">
      <AllowlistCard
        key={JSON.stringify(access.data.allowlist)}
        id={id}
        entries={access.data.allowlist}
        seen={access.data.seen}
        editable={editable}
      />
      <PermissionsCard
        key={JSON.stringify(access.data.permissions)}
        id={id}
        entries={access.data.permissions}
        levels={access.data.levels}
        seen={access.data.seen}
        names={names}
        editable={editable}
      />
    </div>
  )
}

type Seen = { name: string; accountId: string; lastSeen: string }

function AllowlistCard({
  id,
  entries,
  seen,
  editable,
}: {
  id: string
  entries: AllowEntry[]
  seen: Seen[]
  editable: boolean
}) {
  const save = useSaveAllowlist(id)
  const check = useCheckName(id)
  const [draft, setDraft] = useState(entries)
  const [name, setName] = useState('')
  const dirty = JSON.stringify(draft) !== JSON.stringify(entries)
  const add = (n: string, xuid?: string) => {
    const clean = n.trim()
    if (!clean || draft.some((e) => e.name.toLowerCase() === clean.toLowerCase())) return
    setDraft([...draft, { name: clean, xuid: xuid || undefined, ignoresPlayerLimit: false }])
    setName('')
  }
  const suggestions = seen.filter((p) => !draft.some((e) => e.name.toLowerCase() === p.name.toLowerCase()))
  return (
    <Card>
      <CardTitle>Allow list</CardTitle>
      <p className="mb-3 text-sm text-muted">
        When the allow list is turned on (Settings → Allow list), only these players can join. Changes apply right away,
        even while the server runs.
      </p>
      {draft.length === 0 ? (
        <p className="text-sm text-muted">Nobody is on the list yet.</p>
      ) : (
        <ul className="divide-y divide-border rounded-lg border border-border">
          {draft.map((e, i) => (
            <li key={e.name} className="flex flex-wrap items-center gap-3 px-3 py-2">
              <span className="min-w-0 flex-1 truncate font-medium">{e.name}</span>
              <Toggle
                label="Can join when full"
                checked={e.ignoresPlayerLimit}
                disabled={!editable}
                onChange={(v) => setDraft(draft.map((d, j) => (j === i ? { ...d, ignoresPlayerLimit: v } : d)))}
              />
              {editable && (
                <Button
                  variant="ghost"
                  aria-label={`Remove ${e.name}`}
                  icon={<Trash2 className="size-4" />}
                  onClick={() => setDraft(draft.filter((_, j) => j !== i))}
                />
              )}
            </li>
          ))}
        </ul>
      )}
      {editable && (
        <form
          className="mt-3 flex flex-wrap items-end gap-2"
          onSubmit={(ev) => {
            ev.preventDefault()
            // Only a hint: the lookup does not know everybody.
            if (name.trim()) check.mutate({ edition: 'bedrock', name: name.trim() })
            add(name)
          }}
        >
          <div className="min-w-48 flex-1">
            <Field label="Gamertag" value={name} onChange={(e) => setName(e.target.value)} maxLength={32} />
          </div>
          <Button type="submit" variant="secondary" icon={<Plus className="size-4" />} disabled={!name.trim()}>
            Add
          </Button>
        </form>
      )}
      {(check.data?.status === 'unknown' || check.data?.status === 'invalid') && (
        <div className="mt-3">
          <Alert tone="warning" title={`Is “${check.data.name}” spelled right?`}>
            No Xbox account with this name was found. The lookup does not know everybody, so it can still be correct.
          </Alert>
        </div>
      )}
      {editable && suggestions.length > 0 && (
        <div className="mt-3">
          <p className="mb-2 text-sm text-muted">Players who joined before:</p>
          <div className="flex flex-wrap gap-2">
            {suggestions.slice(0, 20).map((p) => (
              <Button key={p.name} variant="secondary" onClick={() => add(p.name, p.accountId)}>
                + {p.name}
              </Button>
            ))}
          </div>
        </div>
      )}
      {save.error && (
        <div className="mt-3">
          <Alert tone="critical">{save.error.message}</Alert>
        </div>
      )}
      {editable && (
        <div className="mt-4 flex gap-2">
          <Button disabled={!dirty} loading={save.isPending} onClick={() => save.mutate(draft)}>
            Save allow list
          </Button>
          {dirty && (
            <Button variant="ghost" onClick={() => setDraft(entries)}>
              Undo changes
            </Button>
          )}
        </div>
      )}
    </Card>
  )
}

function PermissionsCard({
  id,
  entries,
  levels,
  seen,
  names,
  editable,
}: {
  id: string
  entries: PermissionEntry[]
  levels: string[]
  seen: Seen[]
  names: Map<string, string>
  editable: boolean
}) {
  const save = useSavePermissions(id)
  const [draft, setDraft] = useState(entries)
  const dirty = JSON.stringify(draft) !== JSON.stringify(entries)
  const options = levels.map((l) => ({ value: l, label: levelLabels[l] ?? l }))
  const candidates = seen.filter((p) => p.accountId && !draft.some((e) => e.xuid === p.accountId))
  return (
    <Card>
      <CardTitle>Permissions</CardTitle>
      <p className="mb-3 text-sm text-muted">
        Give a player more (or less) than the default permission. Players appear here after they have joined once,
        because the game identifies them by their Xbox account number.
      </p>
      {draft.length === 0 ? (
        <p className="text-sm text-muted">Everyone has the default permission.</p>
      ) : (
        <ul className="divide-y divide-border rounded-lg border border-border">
          {draft.map((e, i) => (
            <li key={e.xuid} className="flex flex-wrap items-end gap-3 px-3 py-2">
              <div className="min-w-0 flex-1">
                <p className="truncate font-medium">{names.get(e.xuid) ?? 'Unknown player'}</p>
                <p className="text-xs text-muted">Account {e.xuid}</p>
              </div>
              <div className="w-56">
                <SelectField
                  label="Permission"
                  options={options}
                  value={e.permission}
                  disabled={!editable}
                  onChange={(ev) =>
                    setDraft(draft.map((d, j) => (j === i ? { ...d, permission: ev.target.value } : d)))
                  }
                />
              </div>
              {editable && (
                <Button
                  variant="ghost"
                  aria-label="Remove"
                  icon={<Trash2 className="size-4" />}
                  onClick={() => setDraft(draft.filter((_, j) => j !== i))}
                />
              )}
            </li>
          ))}
        </ul>
      )}
      {editable && candidates.length > 0 && (
        <div className="mt-3">
          <p className="mb-2 text-sm text-muted">Add a player:</p>
          <div className="flex flex-wrap gap-2">
            {candidates.slice(0, 20).map((p) => (
              <Button
                key={p.accountId}
                variant="secondary"
                title={`Last seen ${new Date(p.lastSeen).toLocaleString()}`}
                onClick={() =>
                  setDraft([
                    ...draft,
                    {
                      xuid: p.accountId,
                      permission: levels.includes('operator') ? 'operator' : (levels[0] ?? 'member'),
                    },
                  ])
                }
              >
                + {p.name}
              </Button>
            ))}
          </div>
        </div>
      )}
      {save.error && (
        <div className="mt-3">
          <Alert tone="critical">{save.error.message}</Alert>
        </div>
      )}
      {editable && (
        <div className="mt-4 flex gap-2">
          <Button disabled={!dirty} loading={save.isPending} onClick={() => save.mutate(draft)}>
            Save permissions
          </Button>
          {dirty && (
            <Button variant="ghost" onClick={() => setDraft(entries)}>
              Undo changes
            </Button>
          )}
        </div>
      )}
    </Card>
  )
}
