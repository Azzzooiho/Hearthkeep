// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query'
import { Link, useParams } from '@tanstack/react-router'
import { Link2, Plus } from 'lucide-react'
import { useState } from 'react'
import { instanceGrantsQuery } from '../../api/users'
import { GrantChip, GrantDialog, InviteDialog } from '../../components/AccessBits'
import { Alert, Button, Card, CardTitle, Spinner } from '../../components/ui'
import { Trans } from '../../components/Trans'
import { t } from '../../lib/i18n'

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
              {t('access:giveAccess')}
            </Button>
            <Button variant="secondary" icon={<Link2 className="size-4" />} onClick={() => setInviting(true)}>
              {t('access:invite')}
            </Button>
          </div>
        }
      >
        {t('access:peopleWithAccess')}
      </CardTitle>
      {grants.isPending ? (
        <Spinner label={t('access:loadingAccess')} />
      ) : grants.error ? (
        <Alert tone="critical">{grants.error.message}</Alert>
      ) : grants.data.length === 0 ? (
        <p className="text-sm text-muted">{t('access:onlyAdministratorsAndPeopleWith')}</p>
      ) : (
        <div className="flex flex-wrap gap-2">
          {grants.data.map((g) => (
            <GrantChip key={g.id} grant={g} showUser />
          ))}
        </div>
      )}
      <p className="mt-4 text-sm text-muted">
        <Trans
          i18nKey="access:administratorsAndPeopleWithAccess"
          components={{ 1: <Link to="/users" className="text-accent underline" /> }}
        />
      </p>
      <GrantDialog open={granting} onClose={() => setGranting(false)} instanceId={id} />
      <InviteDialog open={inviting} onClose={() => setInviting(false)} instanceId={id} />
    </Card>
  )
}
