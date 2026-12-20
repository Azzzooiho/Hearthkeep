// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Link, useParams } from '@tanstack/react-router'
import { Link2, Plus } from 'lucide-react'
import { useState } from 'react'
import { instanceGrantsQuery } from '../../api/users'
import { GrantChip, GrantDialog, InviteDialog } from '../../components/AccessBits'
import { Alert, Button, Card, CardTitle, Spinner } from '../../components/ui'

/** Who may do what on this server. Administrators only. */
export function AccessTab() {
  const { id } = useParams({ from: '/app/instances/$id' })
  const grants = useQuery(instanceGrantsQuery(id))
  const [granting, setGranting] = useState(false)
  const [inviting, setInviting] = useState(false)
  return (
    <Card>
      <CardTitle
        action={
          <div className="flex flex-wrap gap-2">
            <Button variant="secondary" icon={<Plus className="size-4" />} onClick={() => setGranting(true)}>
              Give access
            </Button>
            <Button variant="secondary" icon={<Link2 className="size-4" />} onClick={() => setInviting(true)}>
              Invite
            </Button>
          </div>
        }
      >
        People with access
      </CardTitle>
      {grants.isPending ? (
        <Spinner label="Loading access" />
      ) : grants.error ? (
        <Alert tone="critical">{grants.error.message}</Alert>
      ) : grants.data.length === 0 ? (
        <p className="text-sm text-muted">
          Only administrators, and people with access to all servers, can use this server.
        </p>
      ) : (
        <div className="flex flex-wrap gap-2">
          {grants.data.map((g) => (
            <GrantChip key={g.id} grant={g} showUser />
          ))}
        </div>
      )}
      <p className="mt-4 text-sm text-muted">
        Administrators and people with access to all servers are not listed here; see{' '}
        <Link to="/users" className="text-accent underline">
          Users
        </Link>
        .
      </p>
      <GrantDialog open={granting} onClose={() => setGranting(false)} instanceId={id} />
      <InviteDialog open={inviting} onClose={() => setInviting(false)} instanceId={id} />
    </Card>
  )
}
